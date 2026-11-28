package migrador_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func TestMySQLSubirBajarYScripts(t *testing.T) {
	url := pruebabd.NuevaMySQL(t)
	ctx := context.Background()
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: "mysql"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.DDLSeDeshace() {
		t.Fatal("MySQL no deshace DDL")
	}

	antes := time.Now().UTC()
	migs := []proyecto.Migracion{
		migDown("0001", "clientes", "CREATE TABLE clientes (id INT AUTO_INCREMENT PRIMARY KEY, nombre VARCHAR(50) NOT NULL);", "DROP TABLE clientes;"),
		migDown("0002", "email", "ALTER TABLE clientes ADD COLUMN email VARCHAR(100);", "ALTER TABLE clientes DROP COLUMN email;"),
	}
	if err := m.Subir(ctx, migs, "prueba", nil); err != nil {
		t.Fatal(err)
	}
	hist, err := m.Historial(ctx)
	if err != nil || len(hist) != 2 || hist[1].AplicadaPor != "prueba" {
		t.Fatalf("historial = %+v, %v", hist, err)
	}
	// La hora se guarda en UTC y se lee como UTC, sin importar la zona del servidor.
	if d := hist[0].AplicadaEn.Sub(antes); d < -2*time.Second || d > time.Minute {
		t.Errorf("aplicada_en = %v (ahora %v)", hist[0].AplicadaEn, antes)
	}
	if cambios, _, nueva, err := m.Drift(ctx); err != nil || nueva || len(cambios) != 0 {
		t.Fatalf("drift = %v %v %v", cambios, nueva, err)
	}

	// Repetibles: aplicar, cambiar el archivo y volver a aplicar (actualiza el registro).
	v1 := proyecto.Script{Archivo: "vistas/v.sql", SQL: "CREATE OR REPLACE VIEW v AS SELECT id FROM clientes;", Checksum: "a"}
	v2 := proyecto.Script{Archivo: "vistas/v.sql", SQL: "CREATE OR REPLACE VIEW v AS SELECT id, nombre FROM clientes;", Checksum: "b"}
	for _, s := range []proyecto.Script{v1, v2} {
		if err := m.AplicarScripts(ctx, migrador.TipoRepetible, []proyecto.Script{s}, "prueba", true, nil); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := m.Scripts(ctx, migrador.TipoRepetible)
	if err != nil || len(reg) != 1 || reg["vistas/v.sql"].Checksum != "b" {
		t.Fatalf("scripts = %+v, %v", reg, err)
	}
	if cambios, _, _, _ := m.Drift(ctx); len(cambios) != 0 {
		t.Fatalf("un repetible lo aplicó Marga: no es drift: %v", cambios)
	}

	if err := m.Bajar(ctx, []proyecto.Migracion{migs[1]}, nil); err != nil {
		t.Fatal(err)
	}
	if hist, _ := m.Historial(ctx); len(hist) != 1 {
		t.Fatalf("tras bajar: %+v", hist)
	}
}

// Dos procesos no migran la misma base a la vez (GET_LOCK), pero sí bases distintas
// del mismo servidor.
func TestMySQLCandado(t *testing.T) {
	ctx := context.Background()
	url, otra := pruebabd.NuevaMySQL(t), pruebabd.NuevaMySQL(t)
	dueno := abrirConn(t, url)
	if ok, err := (mysql.Motor{}).Bloquear(ctx, dueno, 727_4270); err != nil || !ok {
		t.Fatalf("no tomó el candado: %v", err)
	}
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: "mysql"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	err = m.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id INT);")}, "prueba", nil)
	if err == nil || !strings.Contains(err.Error(), "otra sesión") {
		t.Fatalf("debía esperar al otro proceso: %v", err)
	}
	m2, err := migrador.Abrir(ctx, proyecto.Entorno{URL: otra, Motor: "mysql"})
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	if err := m2.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id INT);")}, "prueba", nil); err != nil {
		t.Fatalf("otra base no comparte el candado: %v", err)
	}
	(mysql.Motor{}).Desbloquear(ctx, dueno, 727_4270)
	if err := m.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id INT);")}, "prueba", nil); err != nil {
		t.Fatalf("ya liberado: %v", err)
	}
}

func abrirConn(t *testing.T, url string) *sql.Conn {
	t.Helper()
	dsn, err := mysql.Motor{}.Conexion(url)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
