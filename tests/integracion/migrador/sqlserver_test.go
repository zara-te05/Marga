package migrador_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func TestSQLServerSubirBajarYScripts(t *testing.T) {
	url := pruebabd.NuevaSQLServer(t)
	ctx := context.Background()
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: "sqlserver"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.DDLSeDeshace() || m.NombreMotor() != "SQL Server" {
		t.Fatal("SQL Server deshace DDL")
	}

	antes := time.Now().UTC()
	migs := []proyecto.Migracion{
		migDown("0001", "clientes", "CREATE TABLE clientes (id int IDENTITY PRIMARY KEY, nombre nvarchar(50) NOT NULL);\nGO\nCREATE VIEW v_clientes AS SELECT id FROM clientes;\n", "DROP VIEW v_clientes;\nDROP TABLE clientes;"),
		migDown("0002", "email", "ALTER TABLE clientes ADD email nvarchar(100) NULL;", "ALTER TABLE clientes DROP COLUMN email;"),
	}
	if err := m.Subir(ctx, migs, "prueba", nil); err != nil {
		t.Fatal(err)
	}
	hist, err := m.Historial(ctx)
	if err != nil || len(hist) != 2 || hist[1].AplicadaPor != "prueba" {
		t.Fatalf("historial = %+v, %v", hist, err)
	}
	// La hora se guarda en UTC (SYSUTCDATETIME), sin importar la zona del servidor.
	if d := hist[0].AplicadaEn.Sub(antes); d < -2*time.Second || d > time.Minute {
		t.Errorf("aplicada_en = %v (ahora %v)", hist[0].AplicadaEn, antes)
	}
	if cambios, _, nueva, err := m.Drift(ctx); err != nil || nueva || len(cambios) != 0 {
		t.Fatalf("drift = %v %v %v", cambios, nueva, err)
	}

	// Una migración que falla a la mitad se deshace completa (también el CREATE TABLE).
	mala := mig("0003", "mala", "CREATE TABLE notas (id int);\nALTER TABLE no_existe ADD x int;\n")
	err = m.Subir(ctx, []proyecto.Migracion{mala}, "prueba", nil)
	if err == nil || !strings.Contains(err.Error(), "SQL Server 4902") && !strings.Contains(err.Error(), "SQL Server 208") {
		t.Fatalf("debía fallar con el número de error de SQL Server: %v", err)
	}
	if strings.Contains(err.Error(), "quedó aplicado") {
		t.Errorf("SQL Server sí deshace el DDL: %v", err)
	}
	if real, _ := m.EsquemaReal(ctx); real.Buscar("notas") != nil {
		t.Fatal("la tabla de la migración fallida debía deshacerse")
	}

	// Repetibles: aplicar, cambiar el archivo y volver a aplicar (actualiza el registro).
	v1 := proyecto.Script{Archivo: "vistas/v.sql", SQL: "CREATE OR ALTER VIEW v AS SELECT id FROM clientes;", Checksum: "a"}
	v2 := proyecto.Script{Archivo: "vistas/v.sql", SQL: "CREATE OR ALTER VIEW v AS SELECT id, nombre FROM clientes;", Checksum: "b"}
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

	// marga sql: SQL Server sí puede probar un ALTER y deshacerlo.
	if _, err := m.Consultar(ctx, "ALTER TABLE clientes ADD prueba int; SELECT COUNT(*) AS n FROM clientes;", false, 10); err != nil {
		t.Fatal(err)
	}
	if real, _ := m.EsquemaReal(ctx); len(real.Buscar("clientes").Columnas) != 3 {
		t.Fatal("el ALTER de prueba debía deshacerse")
	}
	// Con GO: cada lote va por separado (CREATE VIEW tiene que ir solo) y los
	// errores dicen la línea del texto completo.
	res, err := m.Consultar(ctx, "SELECT 1 AS a;\nGO\nCREATE VIEW v_prueba AS SELECT id FROM clientes;\nGO\nSELECT COUNT(*) AS n FROM v_prueba;", false, 10)
	if err != nil || len(res) != 2 || res[1].Columnas[0] != "n" {
		t.Fatalf("lotes con GO: %+v %v", res, err)
	}
	if real, _ := m.EsquemaReal(ctx); real.BuscarVista("v_prueba") != nil {
		t.Fatal("la vista de prueba debía deshacerse")
	}
	if _, err := m.Consultar(ctx, "SELECT 1;\nGO\nSELECT 2;\nSELECT * FROM no_existe;", false, 10); err == nil || !strings.Contains(err.Error(), "línea 4") {
		t.Fatalf("el error debía decir la línea 4: %v", err)
	}

	if err := m.Bajar(ctx, []proyecto.Migracion{migs[1], migs[0]}, nil); err != nil {
		t.Fatal(err)
	}
	if hist, _ := m.Historial(ctx); len(hist) != 0 {
		t.Fatalf("tras bajar: %+v", hist)
	}
}

// Dos procesos no migran la misma base a la vez (sp_getapplock), pero sí bases
// distintas del mismo servidor.
func TestSQLServerCandado(t *testing.T) {
	ctx := context.Background()
	url, otra := pruebabd.NuevaSQLServer(t), pruebabd.NuevaSQLServer(t)
	dueno := abrirConnSQLServer(t, url)
	if ok, err := (sqlserver.Motor{}).Bloquear(ctx, dueno, 727_4270); err != nil || !ok {
		t.Fatalf("no tomó el candado: %v", err)
	}
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: "sqlserver"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	err = m.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id int);")}, "prueba", nil)
	if err == nil || !strings.Contains(err.Error(), "otra sesión") {
		t.Fatalf("debía esperar al otro proceso: %v", err)
	}
	m2, err := migrador.Abrir(ctx, proyecto.Entorno{URL: otra, Motor: "sqlserver"})
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	if err := m2.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id int);")}, "prueba", nil); err != nil {
		t.Fatalf("otra base no comparte el candado: %v", err)
	}
	(sqlserver.Motor{}).Desbloquear(ctx, dueno, 727_4270)
	if err := m.Subir(ctx, []proyecto.Migracion{mig("0001", "a", "CREATE TABLE a (id int);")}, "prueba", nil); err != nil {
		t.Fatalf("ya liberado: %v", err)
	}
}

func abrirConnSQLServer(t *testing.T, url string) *sql.Conn {
	t.Helper()
	cadena, err := sqlserver.Motor{}.Conexion(url)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlserver", cadena)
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
