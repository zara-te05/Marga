package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/zara-te05/Marga/internal/modelos/checksum"
	"github.com/zara-te05/Marga/internal/modelos/diff"
	"github.com/zara-te05/Marga/internal/modelos/riesgo"
)

// Repetible es una versión de un archivo de sql/ (una vista, una función…).
type Repetible struct {
	ID             int64             `json:"id"`
	Archivo        string            `json:"archivo"`
	Checksum       string            `json:"checksum"`
	AutorID        *int64            `json:"autor_id"`
	Autor          *string           `json:"autor"`
	Fecha          time.Time         `json:"fecha"`
	Aprobaciones   int               `json:"aprobaciones"` // de personas distintas al autor
	CambiosPedidos int               `json:"cambios_pedidos"`
	NivelRiesgo    string            `json:"nivel_riesgo"`
	SQL            string            `json:"sql,omitempty"`
	Riesgo         []riesgo.Hallazgo `json:"riesgo,omitempty"`
	Revisiones     []Revision        `json:"revisiones,omitempty"`
	// Anterior: la última versión aprobada de este archivo, y Lineas, qué cambia desde ella.
	// Sin versión aprobada, todo el archivo es nuevo.
	Anterior *VersionRepetible `json:"anterior,omitempty"`
	Lineas   []diff.Linea      `json:"lineas,omitempty"`
}

type VersionRepetible struct {
	ID       int64     `json:"id"`
	Checksum string    `json:"checksum"`
	Fecha    time.Time `json:"fecha"`
	sql      string
}

type NuevoRepetible struct {
	Archivo string `json:"archivo"`
	SQL     string `json:"sql"`
}

// CambiosRepetibles es lo que cambió en una rama al recibir los archivos de alguien.
type CambiosRepetibles struct {
	Nuevos    []string `json:"nuevos"`
	Cambiados []string `json:"cambiados"`
	Quitados  []string `json:"quitados"`
	Total     int      `json:"total"`
}

const columnasRepetible = `
	r.repetible_id, r.archivo, r.checksum, r.contenido, r.autor_id, u.nombre, r.creado_en,
	(SELECT count(*) FROM revision_repetible v WHERE v.repetible_id = r.repetible_id AND v.estado = 'aprobado'
	   AND v.usuario_id IS DISTINCT FROM r.autor_id),
	(SELECT count(*) FROM revision_repetible v WHERE v.repetible_id = r.repetible_id AND v.estado = 'cambios')`

func leerRepetibles(rows *sql.Rows, err error) ([]Repetible, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Repetible{}
	for rows.Next() {
		var r Repetible
		if err := rows.Scan(&r.ID, &r.Archivo, &r.Checksum, &r.SQL, &r.AutorID, &r.Autor, &r.Fecha, &r.Aprobaciones, &r.CambiosPedidos); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// analizarRepetible: un repetible no lleva DOWN, así que esa regla no cuenta.
func analizarRepetible(motor, contenido string) []riesgo.Hallazgo {
	out := []riesgo.Hallazgo{}
	for _, h := range riesgo.AnalizarMotor(motor, contenido, "") {
		if h.Regla != "sin-down" {
			out = append(out, h)
		}
	}
	return out
}

func (s *Store) ramaID(ctx context.Context, q Querier, repoID int64, rama string) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT branch_id FROM branch WHERE repositorio_id = $1 AND nombre = $2`, repoID, rama).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errf(ErrNoEncontrado, "rama no encontrada")
	}
	return id, err
}

// GuardarRepetibles deja la rama con exactamente estos archivos. Las versiones anteriores
// (y sus aprobaciones) se conservan.
func (s *Store) GuardarRepetibles(ctx context.Context, u Usuario, repoID int64, rama string, archivos []NuevoRepetible) (CambiosRepetibles, error) {
	res := CambiosRepetibles{Nuevos: []string{}, Cambiados: []string{}, Quitados: []string{}, Total: len(archivos)}
	vistos := map[string]bool{}
	for _, a := range archivos {
		switch {
		case a.Archivo == "" || len(a.Archivo) > 500 || strings.HasPrefix(a.Archivo, "/") || strings.Contains(a.Archivo, "\\") || strings.Contains("/"+a.Archivo+"/", "/../"):
			return res, errf(ErrInvalido, "ruta de archivo inválida: "+a.Archivo)
		case vistos[a.Archivo]:
			return res, errf(ErrInvalido, "archivo repetido: "+a.Archivo)
		case strings.TrimSpace(a.SQL) == "":
			return res, errf(ErrInvalido, a.Archivo+" está vacío")
		}
		vistos[a.Archivo] = true
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		branch, err := s.ramaID(ctx, tx, repoID, rama)
		if err != nil {
			return err
		}
		// Dos push a la vez sobre la misma rama van uno después del otro.
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM branch WHERE branch_id = $1 FOR UPDATE`, branch); err != nil {
			return err
		}
		antes := map[string]int64{}
		rows, err := tx.QueryContext(ctx, `SELECT archivo, repetible_id FROM repetible_rama WHERE branch_id = $1`, branch)
		if err != nil {
			return err
		}
		for rows.Next() {
			var a string
			var id int64
			if err := rows.Scan(&a, &id); err != nil {
				rows.Close()
				return err
			}
			antes[a] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range archivos {
			contenido := checksum.Normalizar(a.SQL)
			// Una versión que ya existía conserva a quien la envió primero: volver a enviarla
			// no debe cambiar quién la puede aprobar.
			var id int64
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO repetible (repositorio_id, archivo, checksum, contenido, autor_id) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (repositorio_id, archivo, checksum) DO UPDATE SET archivo = EXCLUDED.archivo
				RETURNING repetible_id`, repoID, a.Archivo, checksum.SQL(contenido), contenido, u.ID).Scan(&id); err != nil {
				return err
			}
			anterior, habia := antes[a.Archivo]
			delete(antes, a.Archivo)
			if habia && anterior == id {
				continue
			}
			if habia {
				res.Cambiados = append(res.Cambiados, a.Archivo)
			} else {
				res.Nuevos = append(res.Nuevos, a.Archivo)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO repetible_rama (branch_id, archivo, repetible_id) VALUES ($1, $2, $3)
				ON CONFLICT (branch_id, archivo) DO UPDATE SET repetible_id = EXCLUDED.repetible_id, actualizado_en = now()`,
				branch, a.Archivo, id); err != nil {
				return err
			}
		}
		for a := range antes {
			res.Quitados = append(res.Quitados, a)
			if _, err := tx.ExecContext(ctx, `DELETE FROM repetible_rama WHERE branch_id = $1 AND archivo = $2`, branch, a); err != nil {
				return err
			}
		}
		if len(res.Nuevos)+len(res.Cambiados)+len(res.Quitados) == 0 {
			return nil
		}
		return Auditar(ctx, tx, u.ID, &repoID, "repetibles.enviar", map[string]any{"rama": rama,
			"nuevos": res.Nuevos, "cambiados": res.Cambiados, "quitados": res.Quitados})
	})
	return res, err
}

// ListarRepetibles: la versión actual de cada archivo en una rama (sin su SQL).
func (s *Store) ListarRepetibles(ctx context.Context, repoID int64, rama string) ([]Repetible, error) {
	branch, err := s.ramaID(ctx, s.DB, repoID, rama)
	if err != nil {
		return nil, err
	}
	rs, err := leerRepetibles(s.DB.QueryContext(ctx, `
		SELECT `+columnasRepetible+`
		FROM repetible_rama b JOIN repetible r ON r.repetible_id = b.repetible_id
		LEFT JOIN usuario u ON u.usuario_id = r.autor_id
		WHERE b.branch_id = $1 ORDER BY r.archivo`, branch))
	if err != nil {
		return nil, err
	}
	motor := s.motorDe(ctx, repoID)
	for i := range rs {
		rs[i].NivelRiesgo = riesgo.Nivel(analizarRepetible(motor, rs[i].SQL))
		rs[i].SQL = ""
	}
	return rs, nil
}

// EstadoRepetibles busca versiones por su checksum en todo el proyecto, sin importar la rama:
// es lo que `marga up` pregunta antes de aplicar en un entorno protegido.
func (s *Store) EstadoRepetibles(ctx context.Context, repoID int64, checksums []string) ([]Repetible, error) {
	rs, err := leerRepetibles(s.DB.QueryContext(ctx, `
		SELECT `+columnasRepetible+`
		FROM repetible r LEFT JOIN usuario u ON u.usuario_id = r.autor_id
		WHERE r.repositorio_id = $1 AND r.checksum = ANY($2) ORDER BY r.archivo`, repoID, pq.Array(checksums)))
	for i := range rs {
		rs[i].SQL = ""
	}
	return rs, err
}

// ObtenerRepetible: una versión con su SQL, su riesgo, sus revisiones y qué cambia desde la
// última versión aprobada.
func (s *Store) ObtenerRepetible(ctx context.Context, repoID, id int64) (Repetible, error) {
	rs, err := leerRepetibles(s.DB.QueryContext(ctx, `
		SELECT `+columnasRepetible+`
		FROM repetible r LEFT JOIN usuario u ON u.usuario_id = r.autor_id
		WHERE r.repositorio_id = $1 AND r.repetible_id = $2`, repoID, id))
	if err != nil {
		return Repetible{}, err
	}
	if len(rs) == 0 {
		return Repetible{}, errf(ErrNoEncontrado, "objeto repetible no encontrado")
	}
	r := rs[0]
	r.Riesgo = analizarRepetible(s.motorDe(ctx, repoID), r.SQL)
	r.NivelRiesgo = riesgo.Nivel(r.Riesgo)
	rows, err := s.DB.QueryContext(ctx, `
		SELECT v.usuario_id, u.nombre, v.estado, v.comentario, v.fecha
		FROM revision_repetible v JOIN usuario u ON u.usuario_id = v.usuario_id
		WHERE v.repetible_id = $1 ORDER BY v.fecha`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.Revisiones = []Revision{}
	for rows.Next() {
		var v Revision
		if err := rows.Scan(&v.UsuarioID, &v.Usuario, &v.Estado, &v.Comentario, &v.Fecha); err != nil {
			return r, err
		}
		r.Revisiones = append(r.Revisiones, v)
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	var ant VersionRepetible
	err = s.DB.QueryRowContext(ctx, `
		SELECT r.repetible_id, r.checksum, r.creado_en, r.contenido
		FROM repetible r JOIN revision_repetible v ON v.repetible_id = r.repetible_id
		WHERE r.repositorio_id = $1 AND r.archivo = $2 AND r.repetible_id <> $3
		  AND v.estado = 'aprobado' AND v.usuario_id IS DISTINCT FROM r.autor_id
		ORDER BY v.fecha DESC LIMIT 1`, repoID, r.Archivo, id).Scan(&ant.ID, &ant.Checksum, &ant.Fecha, &ant.sql)
	switch {
	case err == nil:
		r.Anterior = &ant
	case !errors.Is(err, sql.ErrNoRows):
		return r, err
	}
	r.Lineas = diff.Lineas(ant.sql, r.SQL)
	return r, nil
}

// RevisarRepetible aprueba una versión o pide cambios, con las mismas reglas que una migración.
func (s *Store) RevisarRepetible(ctx context.Context, u Usuario, repoID, id int64, estado, comentario string) error {
	estado, comentario, err := validarRevision(estado, comentario)
	if err != nil {
		return err
	}
	var autor sql.NullInt64
	var archivo string
	err = s.DB.QueryRowContext(ctx, `SELECT autor_id, archivo FROM repetible WHERE repositorio_id = $1 AND repetible_id = $2`, repoID, id).Scan(&autor, &archivo)
	if errors.Is(err, sql.ErrNoRows) {
		return errf(ErrNoEncontrado, "objeto repetible no encontrado")
	}
	if err != nil {
		return err
	}
	if estado == "aprobado" && autor.Valid && autor.Int64 == u.ID {
		return errf(ErrProhibido, "no puedes aprobar tu propio cambio: pídele a otra persona que lo revise")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO revision_repetible (repetible_id, usuario_id, estado, comentario) VALUES ($1, $2, $3, $4)
			ON CONFLICT (repetible_id, usuario_id)
			DO UPDATE SET estado = EXCLUDED.estado, comentario = EXCLUDED.comentario, fecha = now()`,
			id, u.ID, estado, comentario); err != nil {
			return err
		}
		return Auditar(ctx, tx, u.ID, &repoID, "repetible.revisar", map[string]any{"archivo": archivo, "id": id, "estado": estado})
	})
}

func (s *Store) QuitarRevisionRepetible(ctx context.Context, u Usuario, repoID, id int64) error {
	r, err := s.DB.ExecContext(ctx, `
		DELETE FROM revision_repetible v USING repetible r
		WHERE r.repetible_id = v.repetible_id AND r.repositorio_id = $1 AND r.repetible_id = $2 AND v.usuario_id = $3`, repoID, id, u.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return errf(ErrNoEncontrado, "no tienes una revisión en ese objeto")
	}
	return nil
}
