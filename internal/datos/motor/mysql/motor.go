// Package mysql es el motor de MySQL: lee el esquema real desde information_schema
// (tablas, columnas, llaves, índices, CHECK, funciones, procedimientos, vistas y
// triggers), lo escribe como DDL de MySQL y genera el SQL para pasar de un esquema a otro.
//
// Probado con MySQL 8.0 (los CHECK se respetan desde la 8.0.16 y los DEFAULT con
// expresión desde la 8.0.13). La gran diferencia con PostgreSQL: MySQL no deshace
// CREATE, ALTER ni DROP con ROLLBACK, así que una migración que falla a la mitad
// deja aplicado lo que alcanzó a correr (DDLEnTransaccion() = false).
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	driver "github.com/go-sql-driver/mysql"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Querier: una base o una transacción abierta.
type Querier = interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Ejecutor: una base, una conexión o una transacción.
type Ejecutor = interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Motor es MySQL para el resto de Marga (implementa motor.Motor).
type Motor struct{ Dialecto }

func (Motor) Nombre() string { return "mysql" }
func (Motor) Driver() string { return "mysql" }

func (Motor) Leer(ctx context.Context, q Querier) (esquema.Esquema, error) { return Leer(ctx, q) }

func (Motor) Generar(antes, despues esquema.Esquema) esquema.Cambios { return Generar(antes, despues) }

// DDLEnTransaccion: en MySQL cada CREATE, ALTER o DROP confirma la transacción
// en curso (commit implícito); un ROLLBACK ya no lo deshace.
func (Motor) DDLEnTransaccion() bool { return false }

// El candado es del servidor completo (GET_LOCK), así que su nombre lleva la base:
// dos `marga up` sobre la misma base se esperan; sobre bases distintas, no.
const nombreCandado = `CONCAT('marga:', LEFT(SHA1(CONCAT(DATABASE(), ':', ?)), 40))`

// Bloquear toma el candado sin esperar; ok=false si otro proceso lo tiene.
func (Motor) Bloquear(ctx context.Context, conn *sql.Conn, clave int64) (bool, error) {
	var ok sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(`+nombreCandado+`, 0)`, clave).Scan(&ok); err != nil {
		return false, err
	}
	return ok.Valid && ok.Int64 == 1, nil
}

func (Motor) Desbloquear(ctx context.Context, conn *sql.Conn, clave int64) {
	conn.ExecContext(ctx, `DO RELEASE_LOCK(`+nombreCandado+`)`, clave)
}

// ---------------------------------------------------------------- Tablas de Marga

// Las fechas se guardan en UTC (UTC_TIMESTAMP) y el driver las lee como UTC: así no
// dependen de la zona horaria del servidor ni de la de quien ejecuta la CLI.
const ddlHistorial = `
CREATE TABLE IF NOT EXISTS marga_history (
    version      VARCHAR(32)  NOT NULL PRIMARY KEY,
    nombre       TEXT         NOT NULL,
    checksum     CHAR(64)     NOT NULL,
    aplicada_en  DATETIME(6)  NOT NULL DEFAULT (UTC_TIMESTAMP(6)),
    duracion_ms  INT          NOT NULL,
    aplicada_por TEXT         NOT NULL
)`

const ddlEsquema = `
CREATE TABLE IF NOT EXISTS marga_esquema (
    id             INT         NOT NULL PRIMARY KEY CHECK (id = 1),
    esquema        LONGTEXT    NOT NULL,
    actualizado_en DATETIME(6) NOT NULL DEFAULT (UTC_TIMESTAMP(6))
)`

const ddlScripts = `
CREATE TABLE IF NOT EXISTS marga_scripts (
    tipo         VARCHAR(16)  NOT NULL,
    archivo      VARCHAR(255) NOT NULL,
    checksum     CHAR(64)     NOT NULL,
    aplicado_en  DATETIME(6)  NOT NULL DEFAULT (UTC_TIMESTAMP(6)),
    aplicado_por TEXT         NOT NULL,
    PRIMARY KEY (tipo, archivo)
)`

func (Motor) Internas() []string { return []string{ddlHistorial, ddlEsquema, ddlScripts} }

func (Motor) ExisteTabla(ctx context.Context, q Querier, nombre string) (bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT COUNT(*) FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`, nombre)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var n int
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
	}
	return n > 0, rows.Err()
}

var reMarcador = regexp.MustCompile(`\$[0-9]+`)

// SQL pasa una consulta del migrador al dialecto de MySQL: $1, $2… → ? (las
// consultas los usan en orden y una sola vez) y CURRENT_TIMESTAMP → la hora UTC.
func (Motor) SQL(consulta string) string {
	consulta = reMarcador.ReplaceAllString(consulta, "?")
	return strings.ReplaceAll(consulta, "CURRENT_TIMESTAMP", "UTC_TIMESTAMP(6)")
}

// ---------------------------------------------------------------- Errores

var reCerca = regexp.MustCompile(`near '((?s).*?)' at line ([0-9]+)`)

// Explicar convierte un error de MySQL en algo legible: con la línea del script
// donde está el problema y una sugerencia para los errores más comunes.
func (Motor) Explicar(err error, script string) error {
	var me *driver.MySQLError
	if !errors.As(err, &me) {
		return err
	}
	msg := me.Message
	if m := reCerca.FindStringSubmatch(msg); m != nil && m[1] != "" {
		// MySQL dice "near '<texto>' at line N" (N cuenta desde la sentencia, no
		// desde el archivo): buscamos el texto en el script para dar la línea real.
		frag := m[1]
		if i := strings.IndexByte(frag, '\n'); i > 0 {
			frag = frag[:i]
		}
		if i := strings.Index(script, frag); i >= 0 {
			msg = fmt.Sprintf("línea %d: %s", strings.Count(script[:i], "\n")+1, msg)
		}
	}
	switch me.Number {
	case 1418:
		msg += ". Sugerencia: declara la función DETERMINISTIC, NO SQL o READS SQL DATA, o activa log_bin_trust_function_creators en el servidor"
	case 1215, 1822, 3780:
		msg += ". Sugerencia: la columna de la llave foránea y la que referencia deben tener el mismo tipo (y signo), y la referenciada necesita un índice"
	case 1067:
		msg += ". Sugerencia: para un DEFAULT calculado usa paréntesis: DEFAULT (expresión)"
	case 1044, 1142, 1227:
		msg += ". Sugerencia: al usuario de la conexión le falta un permiso (GRANT) para esta operación"
	}
	return fmt.Errorf("%s (MySQL %d)", msg, me.Number)
}
