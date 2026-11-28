// Package sqlserver es el motor de Microsoft SQL Server: lee el esquema real desde
// los catálogos sys.* (tablas, columnas, llaves, índices, CHECK, DEFAULT,
// funciones, procedimientos, vistas y triggers), lo escribe como T-SQL y genera el
// SQL para pasar de un esquema a otro.
//
// Pensado para SQL Server 2017 o posterior (y Azure SQL): usa DROP … IF EXISTS
// (2016) y STRING_AGG (2017). A diferencia de MySQL, SQL Server sí deshace CREATE,
// ALTER y DROP con ROLLBACK, así que cada migración va completa o no va
// (DDLEnTransaccion() = true).
//
// Dos cosas propias de SQL Server que el resto de Marga no ve:
//   - CREATE VIEW, FUNCTION, PROCEDURE y TRIGGER tienen que ir solos en su lote;
//     los scripts los separan con líneas GO, como en SSMS y sqlcmd (script.go).
//   - Las restricciones sin nombre (PRIMARY KEY, UNIQUE, CHECK, FOREIGN KEY y
//     todos los DEFAULT) reciben un nombre al azar distinto en cada base
//     (PK__clientes__3213E83F…). Marga no guarda esos nombres y, para quitarlas,
//     las busca en el catálogo por su tabla y sus columnas (generar.go).
package sqlserver

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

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

// Motor es SQL Server para el resto de Marga (implementa motor.Motor).
type Motor struct{ Dialecto }

func (Motor) Nombre() string { return "sqlserver" }

// Driver: github.com/microsoft/go-mssqldb se registra como "sqlserver" (usa
// parámetros @p1, @p2…).
func (Motor) Driver() string { return "sqlserver" }

func (Motor) Leer(ctx context.Context, q Querier) (esquema.Esquema, error) { return Leer(ctx, q) }

func (Motor) Generar(antes, despues esquema.Esquema) esquema.Cambios { return Generar(antes, despues) }

// DDLEnTransaccion: en SQL Server un ROLLBACK deshace también CREATE, ALTER y DROP.
// (Las pocas excepciones, como CREATE DATABASE o un índice FULLTEXT, necesitan
// -- marga:sin-transaccion.)
func (Motor) DDLEnTransaccion() bool { return true }

// El candado es de la base (sp_getapplock con dueño "Session"): dos `marga up`
// sobre la misma base se esperan; sobre bases distintas, no. Se suelta solo si la
// conexión se cae.
const recursoCandado = `N'marga:' + DB_NAME() + N':' + CAST(@p1 AS nvarchar(20))`

// Bloquear toma el candado sin esperar; ok=false si otro proceso lo tiene.
func (Motor) Bloquear(ctx context.Context, conn *sql.Conn, clave int64) (bool, error) {
	var r int
	err := conn.QueryRowContext(ctx, `SET NOCOUNT ON;
DECLARE @recurso nvarchar(255) = `+recursoCandado+`;
DECLARE @r int;
EXEC @r = sp_getapplock @Resource = @recurso, @LockMode = 'Exclusive', @LockOwner = 'Session', @LockTimeout = 0;
SELECT @r;`, clave).Scan(&r)
	if err != nil {
		return false, err
	}
	return r >= 0, nil // 0 y 1: concedido; -1: ocupado; -2, -3, -999: error
}

func (Motor) Desbloquear(ctx context.Context, conn *sql.Conn, clave int64) {
	conn.ExecContext(ctx, `DECLARE @recurso nvarchar(255) = `+recursoCandado+`;
EXEC sp_releaseapplock @Resource = @recurso, @LockOwner = 'Session';`, clave)
}

// ---------------------------------------------------------------- Tablas de Marga

// SQL Server no tiene CREATE TABLE IF NOT EXISTS. Las fechas se guardan en UTC
// (SYSUTCDATETIME) para no depender de la zona horaria del servidor.
const ddlHistorial = `
IF OBJECT_ID(N'marga_history', N'U') IS NULL
CREATE TABLE marga_history (
    version      VARCHAR(32)   NOT NULL PRIMARY KEY,
    nombre       NVARCHAR(MAX) NOT NULL,
    checksum     CHAR(64)      NOT NULL,
    aplicada_en  DATETIME2(6)  NOT NULL DEFAULT SYSUTCDATETIME(),
    duracion_ms  INT           NOT NULL,
    aplicada_por NVARCHAR(MAX) NOT NULL
)`

const ddlEsquema = `
IF OBJECT_ID(N'marga_esquema', N'U') IS NULL
CREATE TABLE marga_esquema (
    id             INT           NOT NULL PRIMARY KEY CHECK (id = 1),
    esquema        NVARCHAR(MAX) NOT NULL,
    actualizado_en DATETIME2(6)  NOT NULL DEFAULT SYSUTCDATETIME()
)`

const ddlScripts = `
IF OBJECT_ID(N'marga_scripts', N'U') IS NULL
CREATE TABLE marga_scripts (
    tipo         VARCHAR(16)   NOT NULL,
    archivo      NVARCHAR(255) NOT NULL,
    checksum     CHAR(64)      NOT NULL,
    aplicado_en  DATETIME2(6)  NOT NULL DEFAULT SYSUTCDATETIME(),
    aplicado_por NVARCHAR(MAX) NOT NULL,
    PRIMARY KEY (tipo, archivo)
)`

func (Motor) Internas() []string { return []string{ddlHistorial, ddlEsquema, ddlScripts} }

func (Motor) ExisteTabla(ctx context.Context, q Querier, nombre string) (bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT CASE WHEN OBJECT_ID(@p1, N'U') IS NULL THEN 0 ELSE 1 END`, nombre)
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
	return n == 1, rows.Err()
}

var reMarcador = regexp.MustCompile(`\$([0-9]+)`)

// SQL pasa una consulta del migrador al dialecto de SQL Server: $1, $2… → @p1,
// @p2… y CURRENT_TIMESTAMP → la hora UTC.
func (Motor) SQL(consulta string) string {
	consulta = reMarcador.ReplaceAllString(consulta, "@p$1")
	return strings.ReplaceAll(consulta, "CURRENT_TIMESTAMP", "SYSUTCDATETIME()")
}

// ---------------------------------------------------------------- Errores

// errorSQL: lo que da un error de go-mssqldb (mssql.Error). Se usa la interfaz para
// no atar este paquete al driver.
type errorSQL interface {
	error
	SQLErrorNumber() int32
	SQLErrorMessage() string
	SQLErrorLineNo() int32
	SQLErrorProcName() string
}

// Explicar convierte un error de SQL Server en algo legible: con la línea del
// script (SQL Server cuenta desde el inicio del lote, no del archivo) y una
// sugerencia para los errores más comunes.
func (Motor) Explicar(err error, script string) error {
	var se errorSQL
	if !errors.As(err, &se) {
		if strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "TLS Handshake") {
			return fmt.Errorf("%w. Sugerencia: en un servidor de desarrollo con certificado propio agrega encrypt=disable o TrustServerCertificate=true a la cadena de conexión", err)
		}
		return err
	}
	msg := se.SQLErrorMessage()
	inicio := 1
	var el *errorLote
	if errors.As(err, &el) {
		inicio = el.linea
	}
	if n := int(se.SQLErrorLineNo()); n > 0 && (se.SQLErrorProcName() == "" || el != nil && strings.Contains(el.texto, se.SQLErrorProcName())) {
		msg = fmt.Sprintf("línea %d: %s", inicio+n-1, msg)
	}
	switch se.SQLErrorNumber() {
	case 111:
		msg += ". Sugerencia: separa CREATE VIEW, FUNCTION, PROCEDURE y TRIGGER del resto con una línea GO (cada uno va solo en su lote)"
	case 2714:
		msg += ". Sugerencia: el objeto ya existe; si la migración se aplicó a medias en otro lado, revisa con marga drift"
	case 1750, 1776, 1778:
		msg += ". Sugerencia: la llave foránea debe apuntar a columnas con PRIMARY KEY o UNIQUE y del mismo tipo"
	case 4922, 5074:
		msg += ". Sugerencia: quita antes el índice, la llave o el DEFAULT que usa la columna y vuelve a crearlos después del cambio"
	case 4901:
		msg += ". Sugerencia: una columna NOT NULL nueva necesita un DEFAULT (o agrégala aceptando NULL, llénala y luego pon NOT NULL)"
	case 3726:
		msg += ". Sugerencia: otra tabla tiene una llave foránea hacia esta; quítala primero"
	case 229, 262, 297, 1088, 2760, 15247:
		msg += ". Sugerencia: al usuario de la conexión le falta un permiso para esta operación (GRANT)"
	}
	return fmt.Errorf("%s (SQL Server %d)", msg, se.SQLErrorNumber())
}
