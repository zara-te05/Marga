// Package migrador aplica y revierte migraciones en la base de datos del
// usuario y lleva el registro en la tabla marga_history (dentro de esa BD).
package migrador

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

const tabla = "marga_history"

// Clave del bloqueo: evita que dos personas apliquen migraciones a la vez.
const claveBloqueo = 727_4270

type Aplicada struct {
	Version     string
	Nombre      string
	Checksum    string
	AplicadaEn  time.Time
	DuracionMs  int
	AplicadaPor string
}

type Migrador struct {
	db  *sql.DB
	mot motor.Motor
	// Incorporados: los objetos (funciones, vistas, triggers, ENUM, CHECK) que se
	// agregaron a una línea base guardada con un formato anterior la última vez que
	// se leyó. Se toman como ya existentes: entran a la línea base sin contar como drift.
	Incorporados []string
}

// Abrir conecta con el entorno usando su motor (internal/datos/motor).
func Abrir(ctx context.Context, e proyecto.Entorno) (*Migrador, error) {
	mot, err := motor.De(e.Motor)
	if err != nil {
		return nil, err
	}
	url, err := e.URLReal()
	if err != nil {
		return nil, err
	}
	if url, err = mot.Conexion(url); err != nil {
		return nil, fmt.Errorf("cadena de conexión inválida: %w", err)
	}
	db, err := sql.Open(mot.Driver(), url)
	if err != nil {
		return nil, fmt.Errorf("cadena de conexión inválida: %w", err)
	}
	db.SetMaxOpenConns(2)
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("no se pudo conectar: %w", err)
	}
	return &Migrador{db: db, mot: mot}, nil
}

func (m *Migrador) Close() error { return m.db.Close() }

// Historial lee marga_history; si la tabla no existe, la BD no tiene migraciones aplicadas.
func (m *Migrador) Historial(ctx context.Context) ([]Aplicada, error) {
	existe, err := m.mot.ExisteTabla(ctx, m.db, tabla)
	if err != nil {
		return nil, err
	}
	if !existe {
		return nil, nil
	}
	rows, err := m.db.QueryContext(ctx, `
		SELECT version, nombre, checksum, aplicada_en, duracion_ms, aplicada_por
		FROM marga_history`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Aplicada
	for rows.Next() {
		var a Aplicada
		if err := rows.Scan(&a.Version, &a.Nombre, &a.Checksum, &a.AplicadaEn, &a.DuracionMs, &a.AplicadaPor); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return num(out[i].Version) < num(out[j].Version) })
	return out, rows.Err()
}

func num(v string) int { n, _ := strconv.Atoi(v); return n }

// ---------------------------------------------------------------- Comparación

type Situacion string

const (
	Aplicada_  Situacion = "aplicada"
	Pendiente  Situacion = "pendiente"
	Modificada Situacion = "modificada" // el archivo cambió después de aplicarse
	Huerfana   Situacion = "huerfana"   // aplicada en la BD pero sin archivo local
	// Renumerada: el mismo SQL ya está aplicado con otro número (pasa al fusionar
	// ramas: la migración cambia de versión). No se vuelve a ejecutar.
	Renumerada Situacion = "renumerada"
)

type Fila struct {
	Version      string
	Nombre       string
	Situacion    Situacion
	Local        *proyecto.Migracion
	Registro     *Aplicada
	FueraDeOrden bool // pendiente con versión menor que la última aplicada
}

func (f Fila) ID() string { return f.Version + "_" + f.Nombre }

// Comparar cruza los archivos locales con lo aplicado en la BD.
// La identidad de una migración es su SQL (checksum), no su número: al fusionar
// ramas una migración ya aplicada puede cambiar de número.
func Comparar(locales []proyecto.Migracion, aplicadas []Aplicada) []Fila {
	porVersion := map[string]*Aplicada{}
	porChecksum := map[string]*Aplicada{}
	ultima := 0
	for i := range aplicadas {
		a := &aplicadas[i]
		porVersion[a.Version] = a
		if _, ya := porChecksum[a.Checksum]; !ya {
			porChecksum[a.Checksum] = a
		}
		ultima = max(ultima, num(a.Version))
	}
	usadas := map[string]bool{} // versiones aplicadas ya emparejadas
	filas := make([]Fila, len(locales))
	listo := make([]bool, len(locales))
	for i := range locales {
		filas[i] = Fila{Version: locales[i].Version, Nombre: locales[i].Nombre, Local: &locales[i]}
	}
	// 1) mismo número y mismo SQL
	for i, l := range locales {
		if a, ok := porVersion[l.Version]; ok && a.Checksum == l.Checksum {
			filas[i].Situacion, filas[i].Registro = Aplicada_, a
			usadas[a.Version], listo[i] = true, true
		}
	}
	// 2) mismo SQL con otro número: renumerada
	for i, l := range locales {
		if listo[i] {
			continue
		}
		if a, ok := porChecksum[l.Checksum]; ok && !usadas[a.Version] {
			filas[i].Situacion, filas[i].Registro = Renumerada, a
			usadas[a.Version], listo[i] = true, true
		}
	}
	// 3) mismo número con otro SQL (y ese SQL no está en otra parte): el archivo se editó
	for i, l := range locales {
		if listo[i] {
			continue
		}
		if a, ok := porVersion[l.Version]; ok && !usadas[a.Version] {
			filas[i].Situacion, filas[i].Registro = Modificada, a
			usadas[a.Version], listo[i] = true, true
		}
	}
	// 4) el resto está pendiente
	for i, l := range locales {
		if !listo[i] {
			filas[i].Situacion = Pendiente
			filas[i].FueraDeOrden = num(l.Version) < ultima
		}
	}
	for i := range aplicadas {
		if a := &aplicadas[i]; !usadas[a.Version] {
			filas = append(filas, Fila{Version: a.Version, Nombre: a.Nombre, Situacion: Huerfana, Registro: a})
		}
	}
	sort.SliceStable(filas, func(i, j int) bool { return num(filas[i].Version) < num(filas[j].Version) })
	return filas
}

// Renumerar actualiza marga_history cuando migraciones ya aplicadas cambiaron de número.
// Se hace en dos pasos (a un nombre temporal y luego al definitivo) para que
// intercambios como 0011↔0012 no choquen con la llave primaria.
func (m *Migrador) Renumerar(ctx context.Context, filas []Fila) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ren []Fila
	for _, f := range filas {
		if f.Situacion == Renumerada {
			ren = append(ren, f)
		}
	}
	for _, f := range ren {
		if _, err := tx.ExecContext(ctx, m.mot.SQL(`UPDATE marga_history SET version = $1 WHERE version = $2`),
			"tmp_"+f.Registro.Version, f.Registro.Version); err != nil {
			return err
		}
	}
	for _, f := range ren {
		if _, err := tx.ExecContext(ctx, m.mot.SQL(`UPDATE marga_history SET version = $1, nombre = $2 WHERE version = $3`),
			f.Version, f.Nombre, "tmp_"+f.Registro.Version); err != nil {
			return fmt.Errorf("renumerar %s: %w", f.ID(), err)
		}
	}
	return tx.Commit()
}

// Registrar anota una migración como aplicada SIN ejecutarla (la usa `marga commit`,
// porque los cambios ya están hechos en la base) y actualiza la línea base.
func (m *Migrador) Registrar(ctx context.Context, mig proyecto.Migracion, autor string) (*esquema.Esquema, error) {
	conn, err := m.bloquear(ctx)
	if err != nil {
		return nil, err
	}
	defer m.liberar(conn)
	if err := m.asegurarTablas(ctx, conn); err != nil {
		return nil, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, m.mot.SQL(`
		INSERT INTO marga_history (version, nombre, checksum, duracion_ms, aplicada_por) VALUES ($1, $2, $3, 0, $4)`),
		mig.Version, mig.Nombre, mig.Checksum, autor); err != nil {
		return nil, err
	}
	snap, err := m.guardarLineaBase(ctx, tx)
	if err != nil {
		return nil, err
	}
	return snap, tx.Commit()
}

// ---------------------------------------------------------------- Aplicar / revertir

// Evento informa el resultado de cada migración mientras se aplica.
// esquema es el esquema justo después de esa migración (nil si falló).
type Evento func(mig proyecto.Migracion, dur time.Duration, esquema *esquema.Esquema, err error)

func (m *Migrador) bloquear(ctx context.Context) (*sql.Conn, error) {
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := m.mot.Bloquear(ctx, conn, claveBloqueo)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !ok {
		conn.Close()
		return nil, errors.New("otra sesión está aplicando migraciones en esta base; intenta en un momento")
	}
	return conn, nil
}

func (m *Migrador) liberar(conn *sql.Conn) {
	m.mot.Desbloquear(context.Background(), conn, claveBloqueo)
	conn.Close()
}

// Subir aplica las migraciones en orden. Cada una va en su propia transacción
// (salvo las marcadas con "-- marga:sin-transaccion"); si una falla, se detiene.
func (m *Migrador) Subir(ctx context.Context, migs []proyecto.Migracion, autor string, ev Evento) error {
	conn, err := m.bloquear(ctx)
	if err != nil {
		return err
	}
	defer m.liberar(conn)
	if err := m.asegurarTablas(ctx, conn); err != nil {
		return err
	}
	for _, mig := range migs {
		inicio := time.Now()
		var snap *esquema.Esquema
		err := m.ejecutar(ctx, conn, mig.SinTransaccion, mig.Up, func(q execer) error {
			if _, err := q.ExecContext(ctx, m.mot.SQL(`
				INSERT INTO marga_history (version, nombre, checksum, duracion_ms, aplicada_por)
				VALUES ($1, $2, $3, $4, $5)`),
				mig.Version, mig.Nombre, mig.Checksum, int(time.Since(inicio).Milliseconds()), autor); err != nil {
				return err
			}
			var err error
			snap, err = m.guardarLineaBase(ctx, q)
			return err
		})
		if err != nil {
			err = m.explicar(err, mig.Up)
			snap = nil
		}
		if ev != nil {
			ev(mig, time.Since(inicio), snap, err)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", mig.ID(), err)
		}
	}
	return nil
}

// Bajar ejecuta el DOWN de cada migración (en el orden recibido) y la borra del historial.
func (m *Migrador) Bajar(ctx context.Context, migs []proyecto.Migracion, ev Evento) error {
	conn, err := m.bloquear(ctx)
	if err != nil {
		return err
	}
	defer m.liberar(conn)
	if err := m.asegurarTablas(ctx, conn); err != nil {
		return err
	}
	for _, mig := range migs {
		inicio := time.Now()
		var err error
		var snap *esquema.Esquema
		if mig.Down == "" {
			err = errors.New("no tiene script DOWN (archivo .down.sql vacío)")
		} else {
			err = m.ejecutar(ctx, conn, mig.SinTransaccion, mig.Down, func(q execer) error {
				if _, err := q.ExecContext(ctx, m.mot.SQL(`DELETE FROM marga_history WHERE version = $1`), mig.Version); err != nil {
					return err
				}
				var err error
				snap, err = m.guardarLineaBase(ctx, q)
				return err
			})
			if err != nil {
				err = m.explicar(err, mig.Down)
				snap = nil
			}
		}
		if ev != nil {
			ev(mig, time.Since(inicio), snap, err)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", mig.ID(), err)
		}
	}
	return nil
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// asegurarTablas crea, si faltan, las tablas con las que Marga lleva su registro. Si otro proceso las
// está creando a la vez (la app y la terminal), "IF NOT EXISTS" puede fallar: se vuelve a intentar y
// para entonces ya existen. No se debe llamar dentro de una transacción.
func (m *Migrador) asegurarTablas(ctx context.Context, q execer) error {
	for _, ddl := range m.mot.Internas() {
		_, err := q.ExecContext(ctx, ddl)
		for i := 0; err != nil && i < 3 && ctx.Err() == nil; i++ {
			time.Sleep(50 * time.Millisecond)
			_, err = q.ExecContext(ctx, ddl)
		}
		if err != nil {
			return fmt.Errorf("no se pudieron crear las tablas de Marga (%s): %w", nombreInterna(ddl), err)
		}
	}
	return nil
}

// nombreInterna: "CREATE TABLE IF NOT EXISTS marga_history (…" → "marga_history"
// (también "IF OBJECT_ID(…) IS NULL CREATE TABLE marga_history (…", de SQL Server).
func nombreInterna(ddl string) string {
	campos := strings.Fields(ddl)
	for i, c := range campos {
		if !strings.EqualFold(c, "TABLE") || i+1 >= len(campos) {
			continue
		}
		j := i + 1
		if j+2 < len(campos) && strings.EqualFold(campos[j], "IF") && strings.EqualFold(campos[j+1], "NOT") && strings.EqualFold(campos[j+2], "EXISTS") {
			j += 3
		}
		if j < len(campos) {
			return strings.Trim(campos[j], "`\"([]")
		}
	}
	return "marga_history"
}

// guardar actualiza la fila con `update` y, si no existía, la crea con `insert`
// (sirve igual en todos los motores, a diferencia de ON CONFLICT). Los $1, $2… de
// cada consulta van en orden y cada uno se usa una vez: así funcionan también con
// los "?" de MySQL (y con los @p1, @p2… de SQL Server).
func (m *Migrador) guardar(ctx context.Context, q execer, update string, argsUpdate []any, insert string, argsInsert []any) error {
	r, err := q.ExecContext(ctx, m.mot.SQL(update), argsUpdate...)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err == nil && n > 0 {
		return nil
	}
	_, err = q.ExecContext(ctx, m.mot.SQL(insert), argsInsert...)
	return err
}

// guardarLineaBase lee el esquema actual y lo guarda como "lo que dejó Marga".
func (m *Migrador) guardarLineaBase(ctx context.Context, q execer) (*esquema.Esquema, error) {
	e, err := m.mot.Leer(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el esquema: %w", err)
	}
	b, _ := json.Marshal(e)
	if err := m.guardar(ctx, q,
		`UPDATE marga_esquema SET esquema = $1, actualizado_en = CURRENT_TIMESTAMP WHERE id = 1`, []any{string(b)},
		`INSERT INTO marga_esquema (id, esquema) VALUES (1, $1)`, []any{string(b)}); err != nil {
		return nil, err
	}
	return &e, nil
}

// ---------------------------------------------------------------- Esquema y drift

// EsquemaReal lee el esquema tal como está ahora en la base.
func (m *Migrador) EsquemaReal(ctx context.Context) (esquema.Esquema, error) {
	return m.mot.Leer(ctx, m.db)
}

// DB es la conexión a la base (para leer lo que el motor necesite).
func (m *Migrador) DB() *sql.DB { return m.db }

// Motor es el motor de esta base (para generar SQL o mostrar DDL en su dialecto).
func (m *Migrador) Motor() motor.Motor { return m.mot }

// LineaBase devuelve el esquema que dejó la última operación de Marga (nil si no hay).
// Si se guardó con un formato anterior (sin funciones, vistas, triggers, ENUM ni
// CHECK), la completa con lo que hay ahora en la base y la vuelve a guardar: la
// primera vez que esta versión de Marga ve la base, esos objetos no son drift.
func (m *Migrador) LineaBase(ctx context.Context) (*esquema.Esquema, error) {
	if existe, err := m.mot.ExisteTabla(ctx, m.db, "marga_esquema"); err != nil || !existe {
		return nil, err
	}
	var raw []byte
	err := m.db.QueryRowContext(ctx, `SELECT esquema FROM marga_esquema WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e esquema.Esquema
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	if e.Version >= esquema.VersionActual {
		return &e, nil
	}
	real, err := m.EsquemaReal(ctx)
	if err != nil {
		return nil, err
	}
	e, m.Incorporados = esquema.Completar(e, real)
	b, _ := json.Marshal(e)
	if _, err := m.db.ExecContext(ctx, m.mot.SQL(`UPDATE marga_esquema SET esquema = $1 WHERE id = 1`), string(b)); err != nil {
		return nil, fmt.Errorf("no se pudo actualizar el formato de la línea base: %w", err)
	}
	return &e, nil
}

// AceptarEsquema toma el esquema actual como nueva línea base (acepta el drift).
func (m *Migrador) AceptarEsquema(ctx context.Context) (*esquema.Esquema, error) {
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := m.asegurarTablas(ctx, conn); err != nil {
		return nil, err
	}
	return m.guardarLineaBase(ctx, conn)
}

// Drift compara la línea base con el esquema real.
// nuevaBase=true si no había línea base y se acaba de crear con el estado actual.
func (m *Migrador) Drift(ctx context.Context) (cambios []string, real esquema.Esquema, nuevaBase bool, err error) {
	if real, err = m.EsquemaReal(ctx); err != nil {
		return
	}
	base, err := m.LineaBase(ctx)
	if err != nil {
		return
	}
	if base == nil {
		// Primera vez (o base creada antes de la fase 2): se adopta el estado actual.
		_, err = m.AceptarEsquema(ctx)
		return nil, real, true, err
	}
	return esquema.Comparar(*base, real), real, false, nil
}

// ejecutar corre el SQL y el registro en el historial juntos: o pasan los dos o ninguno.
// (En un motor sin DDL transaccional, como MySQL, el CREATE/ALTER/DROP que ya corrió
// no se deshace: ver explicar.)
func (m *Migrador) ejecutar(ctx context.Context, conn *sql.Conn, sinTx bool, sqlText string, registrar func(execer) error) error {
	if sinTx {
		if err := m.mot.Ejecutar(ctx, conn, sqlText); err != nil {
			return err
		}
		return registrar(conn)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := m.mot.Ejecutar(ctx, tx, sqlText); err != nil {
		tx.Rollback()
		return err
	}
	if err := registrar(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// explicar convierte el error del motor en algo legible. Si el motor no deshace el
// DDL con ROLLBACK (MySQL), avisa que lo que alcanzó a correr se quedó aplicado.
func (m *Migrador) explicar(err error, sqlText string) error {
	err = m.mot.Explicar(err, sqlText)
	if !m.mot.DDLEnTransaccion() && cambiaEsquema(sqlText) {
		err = fmt.Errorf("%w\n  ojo: %s no deshace CREATE, ALTER ni DROP; lo que se ejecutó antes del error quedó aplicado. Revisa con marga drift y corrige a mano antes de reintentar", err, m.NombreMotor())
	}
	return err
}

var reDDL = regexp.MustCompile(`(?i)(^|;)\s*(CREATE|ALTER|DROP|RENAME|TRUNCATE)\b`)

// cambiaEsquema: el script tiene alguna sentencia DDL (CREATE, ALTER, DROP, RENAME,
// TRUNCATE) al inicio de una línea o después de un ";".
func cambiaEsquema(sqlText string) bool {
	for _, l := range strings.Split(sqlText, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "--") || strings.HasPrefix(l, "#") {
			continue
		}
		if reDDL.MatchString(l) {
			return true
		}
	}
	return false
}

// NombreMotor: el motor como se escribe para una persona ("MySQL", "PostgreSQL").
func (m *Migrador) NombreMotor() string {
	switch n := m.mot.Nombre(); n {
	case "mysql":
		return "MySQL"
	case "postgresql":
		return "PostgreSQL"
	case "sqlserver":
		return "SQL Server"
	default:
		return n
	}
}

// DDLSeDeshace: si un CREATE, ALTER o DROP que falla se deshace con la transacción
// (PostgreSQL sí, MySQL no). La CLI lo usa para no prometer lo que no pasa.
func (m *Migrador) DDLSeDeshace() bool { return m.mot.DDLEnTransaccion() }
