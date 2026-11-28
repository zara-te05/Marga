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

	_ "github.com/go-sql-driver/mysql"
	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
)

// NuevaMySQL crea una base MySQL vacía, devuelve su cadena de conexión (en la misma
// forma que MARGA_TEST_MYSQL_URL) y la borra al terminar la prueba.
//
// Se salta si no existe MARGA_TEST_MYSQL_URL, por ejemplo:
//
//	MARGA_TEST_MYSQL_URL="mysql://root:clave@localhost:3306/mysql" go test ./...
//
// El usuario necesita permiso para crear y borrar bases.
func NuevaMySQL(t testing.TB) string {
	t.Helper()
	base := os.Getenv("MARGA_TEST_MYSQL_URL")
	if base == "" {
		t.Skip("define MARGA_TEST_MYSQL_URL para correr las pruebas contra MySQL")
	}
	dsn, err := mysql.Motor{}.Conexion(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	nombre := "marga_prueba_" + hex.EncodeToString(b)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+nombre); err != nil {
		admin.Close()
		t.Fatalf("no se pudo crear la base de prueba (¿el usuario puede crear bases?): %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _ = admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+nombre)
		admin.Close()
	})
	u, err := mysql.ConBase(base, nombre)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// AbrirMySQL crea una base MySQL nueva y devuelve la conexión (se cierra sola),
// con las mismas opciones que usa Marga (varias sentencias por llamada, fechas UTC).
func AbrirMySQL(t testing.TB) (*sql.DB, string) {
	t.Helper()
	u := NuevaMySQL(t)
	dsn, err := mysql.Motor{}.Conexion(u)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, u
}

// ExecMySQL corre un script como lo hace Marga (entiende DELIMITER).
func ExecMySQL(t testing.TB, db *sql.DB, script string) {
	t.Helper()
	if err := (mysql.Motor{}).Ejecutar(context.Background(), db, script); err != nil {
		t.Fatalf("%v\n%s", err, strings.TrimSpace(script))
	}
}
