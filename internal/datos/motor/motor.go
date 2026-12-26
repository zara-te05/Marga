// Package motor es lo que Marga necesita de cada base de datos. El resto del
// código (migrador, drift, commit, verificar, el panel, la web) habla con esta
// interfaz; cada motor la implementa en su carpeta (postgres/, mysql/,
// sqlserver/, y luego sqlite/…).
package motor

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/datos/motor/postgres"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/datos/ramabd"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Querier: una base o una transacción abierta.
type Querier = interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Ejecutor: una base, una conexión o una transacción en la que se puede ejecutar SQL.
type Ejecutor = interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Motor es una base de datos que Marga sabe leer y migrar.
type Motor interface {
	// Nombre como se guarda en el proyecto: "postgresql".
	Nombre() string
	// Driver de database/sql: "postgres".
	Driver() string
	// Conexion convierte la cadena de conexión del proyecto en la que espera el
	// driver (y le agrega lo que Marga necesita, como varias sentencias por llamada).
	Conexion(cadena string) (string, error)
	// Leer obtiene el esquema real (introspección). Funciona dentro de una transacción.
	Leer(ctx context.Context, q Querier) (esquema.Esquema, error)
	// Generar escribe el SQL que lleva de un esquema a otro, en el dialecto del motor.
	Generar(antes, despues esquema.Esquema) esquema.Cambios
	// El DDL de cada objeto, para mostrarlo y para los snapshots.
	esquema.Dialecto
	// DDLEnTransaccion: si un CREATE o ALTER se puede deshacer con ROLLBACK.
	// Sin eso, una migración que falla a la mitad deja la base a medias.
	DDLEnTransaccion() bool
	// Bloquear y Desbloquear evitan que dos procesos migren la misma base a la vez.
	Bloquear(ctx context.Context, conn *sql.Conn, clave int64) (bool, error)
	Desbloquear(ctx context.Context, conn *sql.Conn, clave int64)

	// Ejecutar corre un script con una o varias sentencias (una migración, un seed…).
	Ejecutar(ctx context.Context, q Ejecutor, script string) error
	// Explicar convierte un error del motor en algo legible, con la línea del script si se sabe.
	Explicar(err error, script string) error
	// Internas: el CREATE TABLE IF NOT EXISTS de las tablas con las que Marga lleva
	// su registro dentro de la base del usuario (marga_history, marga_esquema, marga_scripts).
	Internas() []string
	// ExisteTabla indica si la tabla existe en la base actual.
	ExisteTabla(ctx context.Context, q Querier, nombre string) (bool, error)
	// SQL adapta una consulta escrita con $1, $2… a los marcadores del motor.
	SQL(consulta string) string
}

// ConTemporales: el motor sabe crear una base vacía y desechable en el mismo
// servidor (la usan marga verificar y marga adoptar). Opcional.
type ConTemporales interface {
	// BaseTemporal crea la base y devuelve su nombre, su cadena de conexión y
	// cómo terminar: fin(true) la borra, fin(false) solo cierra la conexión de mantenimiento.
	BaseTemporal(ctx context.Context, cadena, prefijo string) (nombre, conexion string, fin func(borrar bool) error, err error)
}

// ConPreparacion: el motor sabe qué necesita una base vacía antes de recibir un
// esquema adoptado (esquemas, extensiones…). Opcional.
type ConPreparacion interface {
	Preparacion(ctx context.Context, q Querier) (crear, quitar []string, err error)
}

// ConRamas: el motor sabe darle una base a cada rama de git. Opcional.
type ConRamas interface {
	// BaseDeCadena y ConBase leen y cambian la base de una cadena de conexión.
	BaseDeCadena(cadena string) (string, error)
	ConBase(cadena, base string) (string, error)
	// Servidor abre la conexión de mantenimiento con la que se crean, copian y borran bases.
	Servidor(ctx context.Context, cadena string) (ramabd.Servidor, error)
}

var motores = map[string]Motor{
	"postgresql": postgres.Motor{},
	"mysql":      mysql.Motor{},
	"sqlserver":  sqlserver.Motor{},
}

// De devuelve el motor por su nombre ("" es PostgreSQL, el de siempre).
func De(nombre string) (Motor, error) {
	if nombre == "" {
		nombre = "postgresql"
	}
	if m, ok := motores[nombre]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("aplicar migraciones en %s todavía no está soportado (por ahora: %s)", nombre, strings.Join(Soportados(), ", "))
}

// Soportados lista los motores con los que Marga ya puede migrar.
func Soportados() []string {
	var out []string
	for n := range motores {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// PorDefecto es PostgreSQL.
func PorDefecto() Motor { return motores["postgresql"] }
