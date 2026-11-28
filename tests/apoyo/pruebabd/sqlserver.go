package pruebabd

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/microsoft/go-mssqldb"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
)

// NuevaSQLServer crea una base de SQL Server vacía, devuelve su cadena de conexión
// (en la misma forma que MARGA_TEST_SQLSERVER_URL) y la borra al terminar la prueba.
//
// Se salta si no existe MARGA_TEST_SQLSERVER_URL, por ejemplo:
//
//	MARGA_TEST_SQLSERVER_URL="sqlserver://sa:Marga_Clave123@localhost:1433?database=master" go test ./...
//
// El usuario necesita permiso para crear y borrar bases (dbcreator).
func NuevaSQLServer(t testing.TB) string {
	t.Helper()
	base := os.Getenv("MARGA_TEST_SQLSERVER_URL")
	if base == "" {
		t.Skip("define MARGA_TEST_SQLSERVER_URL para correr las pruebas contra SQL Server")
	}
	cadena, err := sqlserver.Motor{}.Conexion(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("sqlserver", cadena)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	nombre := "marga_prueba_" + hex.EncodeToString(b)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+nombre); err != nil {
		admin.Close()
		t.Fatalf("no se pudo crear la base de prueba (¿el usuario puede crear bases?): %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, _ = admin.ExecContext(ctx, `ALTER DATABASE `+nombre+` SET SINGLE_USER WITH ROLLBACK IMMEDIATE`)
		_, _ = admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+nombre)
		admin.Close()
	})
	u, err := sqlserver.ConBase(base, nombre)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// AbrirSQLServer crea una base de SQL Server nueva y devuelve la conexión (se cierra sola).
func AbrirSQLServer(t testing.TB) (*sql.DB, string) {
	t.Helper()
	u := NuevaSQLServer(t)
	cadena, err := sqlserver.Motor{}.Conexion(u)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlserver", cadena)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, u
}

// ExecSQLServer corre un script como lo hace Marga (entiende GO).
func ExecSQLServer(t testing.TB, db *sql.DB, script string) {
	t.Helper()
	if err := (sqlserver.Motor{}).Ejecutar(context.Background(), db, script); err != nil {
		t.Fatalf("%v\n%s", (sqlserver.Motor{}).Explicar(err, script), strings.TrimSpace(script))
	}
}
