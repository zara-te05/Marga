package cli_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Una base de SQL Server que ya existía antes de Marga, escrita como se escribe en
// SSMS: con GO, restricciones sin nombre, una función, una vista y un trigger.
const legadoSQLServer = `
CREATE TABLE clientes (
  id int IDENTITY(1,1) PRIMARY KEY,
  nombre nvarchar(120) NOT NULL,
  correo nvarchar(200) NULL UNIQUE,
  alta datetime2 NOT NULL DEFAULT SYSUTCDATETIME()
);
CREATE TABLE pedidos (
  id int IDENTITY(1,1) PRIMARY KEY,
  cliente_id int NOT NULL,
  total decimal(10,2) NOT NULL CHECK (total >= 0),
  CONSTRAINT fk_pedidos_cliente FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE
);
GO
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
GO
CREATE FUNCTION fn_total(@cliente int) RETURNS decimal(10,2)
AS
BEGIN
  RETURN (SELECT COALESCE(SUM(total), 0) FROM pedidos WHERE cliente_id = @cliente);
END
GO
CREATE TRIGGER trg_clientes_ins ON clientes AFTER INSERT
AS
BEGIN
  SET NOCOUNT ON;
  UPDATE c SET correo = LOWER(c.correo) FROM clientes c JOIN inserted i ON i.id = c.id;
END
GO
INSERT INTO clientes (nombre, correo) VALUES (N'Ana', N'ANA@EJEMPLO.COM');`

// El recorrido completo con SQL Server: adoptar una base existente, reconstruirla
// en otra (donde SQL Server inventa otros nombres para las restricciones), generar
// una migración con commit, bajarla y subirla, verificar, y qué pasa cuando una
// migración falla a la mitad (SQL Server la deshace completa).
func TestSQLServerDePuntaAPunta(t *testing.T) {
	legado, companero := pruebabd.NuevaSQLServer(t), pruebabd.NuevaSQLServer(t)
	ejecutarSQLServer(t, legado, legadoSQLServer)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("MARGA_VERIFICAR_URL", "")
	dir := t.TempDir()
	t.Chdir(dir)
	clitest.DebeCorrer(t, "init")

	// El motor sale de la cadena (sqlserver://…), aunque el proyecto diga postgresql.
	clitest.DebeCorrer(t, "env", "add", "dev", legado)
	if out := clitest.DebeCorrer(t, "env", "probar", "dev"); !strings.Contains(out, "Conexión correcta") {
		t.Errorf("env probar:\n%s", out)
	}
	if out := clitest.DebeCorrer(t, "status"); !strings.Contains(out, "marga adoptar") {
		t.Errorf("status debía sugerir marga adoptar:\n%s", out)
	}

	out := clitest.DebeCorrer(t, "adoptar")
	for _, quiero := range []string{"la 0001 reconstruye el esquema igual", "el DOWN deja la base vacía"} {
		if !strings.Contains(out, quiero) {
			t.Errorf("falta %q en:\n%s", quiero, out)
		}
	}
	up, err := os.ReadFile(filepath.Join(dir, "migrations", "0001_esquema_inicial.up.sql"))
	if err != nil {
		t.Fatal("no escribió la 0001")
	}
	for _, quiero := range []string{"CREATE TABLE clientes", "IDENTITY(1,1)", "GO\nCREATE FUNCTION fn_total", "CREATE TRIGGER trg_clientes_ins", "CREATE VIEW v_clientes"} {
		if !strings.Contains(string(up), quiero) {
			t.Errorf("la 0001 debería tener %q:\n%s", quiero, up)
		}
	}
	if strings.Contains(string(up), "PK__") || strings.Contains(string(up), "DF__") {
		t.Errorf("la 0001 no debe llevar los nombres que inventó SQL Server:\n%s", up)
	}
	if out := clitest.DebeCorrer(t, "drift"); !strings.Contains(out, "Sin drift") {
		t.Errorf("drift tras adoptar:\n%s", out)
	}
	if n := contarSQLServer(t, legado, "SELECT COUNT(*) FROM clientes"); n != 1 {
		t.Errorf("adoptar no debe tocar los datos: %d clientes", n)
	}

	// Un compañero reconstruye la base desde cero (y el trigger funciona).
	clitest.DebeCorrer(t, "env", "add", "companero", companero)
	clitest.DebeCorrer(t, "up", "--env", "companero")
	ejecutarSQLServer(t, companero, "INSERT INTO clientes (nombre, correo) VALUES (N'Beto', N'BETO@X.COM')")
	if n := contarSQLServer(t, companero, "SELECT COUNT(*) FROM clientes WHERE correo = N'beto@x.com'"); n != 1 {
		t.Error("el trigger no se creó bien en la base del compañero")
	}

	// Cambios a mano en dev → drift → commit los guarda como migración.
	ejecutarSQLServer(t, legado, `ALTER TABLE clientes ADD telefono varchar(20) NULL;
CREATE INDEX ix_clientes_tel ON clientes (telefono);`)
	if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "telefono") {
		t.Errorf("drift debía ver la columna nueva:\n%s", out)
	}
	out = clitest.DebeCorrer(t, "commit", "--env", "dev", "agregar telefono")
	if !strings.Contains(out, "0002_agregar_telefono") {
		t.Fatalf("commit:\n%s", out)
	}
	up2, _ := os.ReadFile(filepath.Join(dir, "migrations", "0002_agregar_telefono.up.sql"))
	if !strings.Contains(string(up2), "ALTER TABLE clientes ADD telefono varchar(20) NULL;") {
		t.Errorf("UP de la 0002:\n%s", up2)
	}
	if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "Sin drift") {
		t.Errorf("drift tras commit:\n%s", out)
	}

	// down y up sobre dev; y la 0002 también en la base del compañero.
	clitest.DebeCorrer(t, "down", "--env", "dev")
	if contarSQLServer(t, legado, "SELECT COUNT(*) FROM sys.columns WHERE object_id = OBJECT_ID('clientes') AND name = 'telefono'") != 0 {
		t.Error("down no quitó la columna")
	}
	clitest.DebeCorrer(t, "up", "--env", "dev")
	clitest.DebeCorrer(t, "up", "--env", "companero")
	if out := clitest.DebeCorrer(t, "status", "--env", "dev"); !strings.Contains(out, "0002_agregar_telefono") || !strings.Contains(out, "0 pendientes") {
		t.Errorf("status:\n%s", out)
	}

	// verificar crea una base temporal de SQL Server en el mismo servidor.
	if out := clitest.DebeCorrer(t, "verificar", "--env", "dev"); !strings.Contains(out, "Todo bien") {
		t.Errorf("verificar:\n%s", out)
	}

	// Una migración que falla a la mitad: SQL Server deshace también el CREATE TABLE.
	clitest.EscribirMigracion(t, dir, "0003_a_medias",
		"CREATE TABLE notas (id int PRIMARY KEY);\nCREATE TABLE notas (id int PRIMARY KEY);\n",
		"DROP TABLE IF EXISTS notas;\n")
	out, err = clitest.Correr(t, "up", "--env", "dev")
	if err == nil {
		t.Fatal("la 0003 debía fallar")
	}
	if visto := err.Error() + "\n" + out; !strings.Contains(visto, "SQL Server 2714") || !strings.Contains(visto, "se deshizo") || strings.Contains(visto, "pudo quedar a medias") {
		t.Errorf("mensaje de la migración fallida:\n%s", visto)
	}
	if contarSQLServer(t, legado, "SELECT COUNT(*) FROM sys.tables WHERE name = 'notas'") != 0 {
		t.Error("la tabla de la migración fallida debía deshacerse")
	}
	os.Remove(filepath.Join(dir, "migrations", "0003_a_medias.up.sql"))
	os.Remove(filepath.Join(dir, "migrations", "0003_a_medias.down.sql"))

	// marga sql sí puede probar un ALTER en SQL Server y deshacerlo.
	if out := clitest.DebeCorrer(t, "sql", "--env", "dev", "-c", "ALTER TABLE clientes ADD x int; DELETE FROM clientes; SELECT COUNT(*) AS quedan FROM clientes"); !strings.Contains(out, "se deshizo") {
		t.Errorf("sql:\n%s", out)
	}
	if n := contarSQLServer(t, legado, "SELECT COUNT(*) FROM clientes"); n != 1 {
		t.Errorf("el DELETE de prueba debía deshacerse: %d clientes", n)
	}
	if contarSQLServer(t, legado, "SELECT COUNT(*) FROM sys.columns WHERE object_id = OBJECT_ID('clientes') AND name = 'x'") != 0 {
		t.Error("el ALTER de prueba debía deshacerse")
	}
}

func ejecutarSQLServer(t *testing.T, cadena, q string) {
	t.Helper()
	db := abrirSQLServer(t, cadena)
	defer db.Close()
	if err := (sqlserver.Motor{}).Ejecutar(context.Background(), db, q); err != nil {
		t.Fatal((sqlserver.Motor{}).Explicar(err, q))
	}
}

func contarSQLServer(t *testing.T, cadena, q string) int {
	t.Helper()
	db := abrirSQLServer(t, cadena)
	defer db.Close()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func abrirSQLServer(t *testing.T, cadena string) *sql.DB {
	t.Helper()
	c, err := sqlserver.Motor{}.Conexion(cadena)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlserver", c)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
