package migrador

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/riesgo"
	"github.com/zara-te05/Marga/internal/modelos/sugerencia"
)

// Tipos de script que se registran en marga_scripts.
const (
	TipoRepetible = "repetible"
	TipoSeed      = "seed"
)

type ScriptAplicado struct {
	Archivo     string
	Checksum    string
	AplicadoEn  time.Time
	AplicadoPor string
}

// Scripts devuelve lo aplicado de un tipo, por archivo.
func (m *Migrador) Scripts(ctx context.Context, tipo string) (map[string]ScriptAplicado, error) {
	out := map[string]ScriptAplicado{}
	if existe, err := m.mot.ExisteTabla(ctx, m.db, "marga_scripts"); err != nil || !existe {
		return out, err
	}
	rows, err := m.db.QueryContext(ctx, m.mot.SQL(`SELECT archivo, checksum, aplicado_en, aplicado_por FROM marga_scripts WHERE tipo = $1`), tipo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s ScriptAplicado
		if err := rows.Scan(&s.Archivo, &s.Checksum, &s.AplicadoEn, &s.AplicadoPor); err != nil {
			return nil, err
		}
		out[s.Archivo] = s
	}
	return out, rows.Err()
}

type EstadoScript string

const (
	ScriptNuevo    EstadoScript = "nuevo"    // nunca se aplicó en esta base
	ScriptCambiado EstadoScript = "cambiado" // el archivo cambió desde que se aplicó
	ScriptAlDia    EstadoScript = "al_dia"
)

type FilaScript struct {
	Script   proyecto.Script
	Estado   EstadoScript
	Registro *ScriptAplicado
}

// CompararScripts cruza los archivos con lo aplicado. borrados: aplicados cuyo archivo ya no existe.
func CompararScripts(locales []proyecto.Script, aplicados map[string]ScriptAplicado) (filas []FilaScript, borrados []string) {
	vistos := map[string]bool{}
	for _, s := range locales {
		vistos[s.Archivo] = true
		f := FilaScript{Script: s, Estado: ScriptNuevo}
		if a, ok := aplicados[s.Archivo]; ok {
			f.Registro = &a
			f.Estado = ScriptAlDia
			if a.Checksum != s.Checksum {
				f.Estado = ScriptCambiado
			}
		}
		filas = append(filas, f)
	}
	for a := range aplicados {
		if !vistos[a] {
			borrados = append(borrados, a)
		}
	}
	return filas, borrados
}

// EventoScript informa el resultado de cada script mientras se aplica.
type EventoScript func(s proyecto.Script, dur time.Duration, err error)

// AplicarScripts ejecuta cada script en su propia transacción junto con su registro.
// Con lineaBase=true (repetibles) también actualiza la línea base del drift, porque
// el cambio lo hizo Marga. Los seeds solo cambian datos: no la tocan.
func (m *Migrador) AplicarScripts(ctx context.Context, tipo string, scripts []proyecto.Script, autor string, lineaBase bool, ev EventoScript) error {
	conn, err := m.bloquear(ctx)
	if err != nil {
		return err
	}
	defer m.liberar(conn)
	if err := m.asegurarTablas(ctx, conn); err != nil {
		return err
	}
	for _, s := range scripts {
		inicio := time.Now()
		sinTx := strings.Contains(s.SQL, "marga:sin-transaccion")
		err := m.ejecutar(ctx, conn, sinTx, s.SQL, func(q execer) error {
			if err := m.guardar(ctx, q,
				`UPDATE marga_scripts SET checksum = $1, aplicado_en = CURRENT_TIMESTAMP, aplicado_por = $2 WHERE tipo = $3 AND archivo = $4`,
				[]any{s.Checksum, autor, tipo, s.Archivo},
				`INSERT INTO marga_scripts (tipo, archivo, checksum, aplicado_por) VALUES ($1, $2, $3, $4)`,
				[]any{tipo, s.Archivo, s.Checksum, autor}); err != nil {
				return err
			}
			if lineaBase {
				_, err := m.guardarLineaBase(ctx, q)
				return err
			}
			return nil
		})
		if err != nil {
			err = m.explicar(err, s.SQL)
		}
		if ev != nil {
			ev(s, time.Since(inicio), err)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", s.Archivo, err)
		}
	}
	return nil
}

// OlvidarScripts quita del registro scripts cuyo archivo ya no existe.
func (m *Migrador) OlvidarScripts(ctx context.Context, tipo string, archivos []string) error {
	for _, a := range archivos {
		if _, err := m.db.ExecContext(ctx, m.mot.SQL(`DELETE FROM marga_scripts WHERE tipo = $1 AND archivo = $2`), tipo, a); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- SQL suelto

// Resultado es una tabla devuelta por una consulta (las primeras `limite` filas).
type Resultado struct {
	Columnas []string
	Filas    [][]string // NULL llega como nil en Nulos
	Nulos    [][]bool
	Total    int
}

// conLotes: un motor cuyo SQL suelto se manda por lotes (SQL Server, con GO).
type conLotes interface {
	LotesConsulta(script string) (textos []string, lineas []int)
	ErrorEnLote(err error, texto string, linea int) error
}

// Consultar ejecuta SQL suelto (una o varias sentencias) en una transacción.
// Con guardar=false la deshace al final: ves el resultado sin cambiar la base.
// En SQL Server, las líneas GO separan lotes que se mandan uno por uno (dentro de
// la misma transacción).
func (m *Migrador) Consultar(ctx context.Context, sqlText string, guardar bool, limite int) ([]Resultado, error) {
	return m.consultar(ctx, sqlText, guardar, nil, limite)
}

// ConsultarSoloLectura es para las bases compartidas (staging, prod): corre el SQL en una
// transacción de solo lectura, así que la base rechaza cualquier cambio. SQL Server no tiene
// transacciones de solo lectura: ahí lo que cambie se deshace al final.
func (m *Migrador) ConsultarSoloLectura(ctx context.Context, sqlText string, limite int) ([]Resultado, error) {
	var op *sql.TxOptions
	if m.mot.Nombre() != "sqlserver" {
		op = &sql.TxOptions{ReadOnly: true}
	}
	return m.consultar(ctx, sqlText, false, op, limite)
}

func (m *Migrador) consultar(ctx context.Context, sqlText string, guardar bool, op *sql.TxOptions, limite int) ([]Resultado, error) {
	if !guardar && riesgo.TerminaTransaccion(m.mot.Nombre(), sqlText) {
		return nil, sugerencia.Nuevo("el SQL trae su propio COMMIT o ROLLBACK: cerraría la transacción de prueba y los cambios se quedarían en la base",
			"quita esas sentencias (Marga ya abre la transacción y la deshace al terminar)")
	}
	if !guardar && !m.mot.DDLEnTransaccion() && cambiaEsquema(sqlText) {
		// En MySQL un CREATE, ALTER o DROP confirma la transacción: "probarlo y
		// deshacerlo" lo dejaría aplicado de verdad.
		return nil, fmt.Errorf("%s no puede deshacer CREATE, ALTER ni DROP, así que no se pueden probar sin guardarlos: usa --guardar (y luego marga commit), o pruébalos en una base desechable", m.NombreMotor())
	}
	tx, err := m.db.BeginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Sin parámetros, los drivers aceptan varias sentencias (lib/pq con el
	// protocolo simple; MySQL con multiStatements; SQL Server, un lote) y
	// devuelven un conjunto de resultados por cada una.
	textos, lineas := []string{sqlText}, []int{1}
	cl, porLotes := m.mot.(conLotes)
	if porLotes {
		textos, lineas = cl.LotesConsulta(sqlText)
	}
	var out []Resultado
	for i, texto := range textos {
		res, err := leerResultados(ctx, tx, texto, limite)
		if err != nil {
			if porLotes {
				err = cl.ErrorEnLote(err, texto, lineas[i])
			}
			return nil, m.explicar(err, sqlText)
		}
		out = append(out, res...)
	}
	if guardar {
		if err := tx.Commit(); err != nil {
			return nil, m.explicar(err, sqlText)
		}
	}
	return out, nil
}

// leerResultados ejecuta un texto y junta todos los conjuntos de resultados que devuelva.
func leerResultados(ctx context.Context, tx *sql.Tx, sqlText string, limite int) ([]Resultado, error) {
	rows, err := tx.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, err
	}
	var out []Resultado
	for {
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, err
		}
		if len(cols) > 0 {
			r := Resultado{Columnas: cols}
			for rows.Next() {
				r.Total++
				if r.Total > limite {
					continue
				}
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return nil, err
				}
				fila, nulos := make([]string, len(cols)), make([]bool, len(cols))
				for i, v := range vals {
					fila[i], nulos[i] = textoDe(v)
				}
				r.Filas, r.Nulos = append(r.Filas, fila), append(r.Nulos, nulos)
			}
			out = append(out, r)
		}
		if !rows.NextResultSet() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return out, nil
}

func textoDe(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case []byte:
		return string(x), false
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02"), false
		}
		return x.Format("2006-01-02 15:04:05"), false
	case sql.RawBytes:
		return string(x), false
	}
	return fmt.Sprint(v), false
}
