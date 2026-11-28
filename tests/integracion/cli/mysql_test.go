package cli_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Una base de MySQL que ya existía antes de Marga, escrita como se escribe en
// Workbench: con DELIMITER, una función, un procedimiento, una vista y un trigger.
const legadoMySQL = `
CREATE TABLE clientes (
  id INT AUTO_INCREMENT PRIMARY KEY,
  nombre VARCHAR(120) NOT NULL,
  correo VARCHAR(200) UNIQUE,
  actualizado DATETIME NULL ON UPDATE CURRENT_TIMESTAMP
);
CREATE TABLE pedidos (
  id INT AUTO_INCREMENT PRIMARY KEY,
  cliente_id INT NOT NULL,
  total DECIMAL(10,2) NOT NULL CHECK (total >= 0),
  CONSTRAINT pedidos_cliente_fk FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE
);
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
DELIMITER //
CREATE FUNCTION fn_total(p_cliente INT) RETURNS DECIMAL(10,2) READS SQL DATA
BEGIN
  DECLARE t DECIMAL(10,2);
  SELECT COALESCE(SUM(total), 0) INTO t FROM pedidos WHERE cliente_id = p_cliente;
  RETURN t;
END //
CREATE TRIGGER trg_clientes_bi BEFORE INSERT ON clientes FOR EACH ROW
BEGIN
  SET NEW.correo = LOWER(NEW.correo);
END //
DELIMITER ;
INSERT INTO clientes (nombre, correo) VALUES ('Ana', 'ANA@EJEMPLO.COM');`

// El recorrido completo con MySQL: adoptar una base existente, reconstruirla en
// otra, generar una migración con commit, bajarla y subirla, verificar, y qué
// pasa cuando una migración falla a la mitad.
func TestMySQLDePuntaAPunta(t *testing.T) {
	legado, companero := pruebabd.NuevaMySQL(t), pruebabd.NuevaMySQL(t)
	ejecutarMySQL(t, legado, legadoMySQL)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("MARGA_VERIFICAR_URL", "")
	dir := t.TempDir()
	t.Chdir(dir)
	clitest.DebeCorrer(t, "init")

	// El motor sale de la cadena (mysql://…), aunque el proyecto diga postgresql.
	clitest.DebeCorrer(t, "env", "add", "dev", legado)
	if out := clitest.DebeCorrer(t, "env", "probar", "dev"); !strings.Contains(out, "Conexión correcta") || strings.Contains(out, ":marga@") {
		t.Errorf("env probar (y la clave oculta):\n%s", out)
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
	for _, quiero := range []string{"CREATE TABLE clientes", "AUTO_INCREMENT", "DELIMITER $$", "CREATE FUNCTION `fn_total`", "CREATE TRIGGER trg_clientes_bi", "CREATE VIEW v_clientes"} {
		if !strings.Contains(string(up), quiero) {
			t.Errorf("la 0001 debería tener %q:\n%s", quiero, up)
		}
	}
	if strings.Contains(string(up), "DEFINER") {
		t.Errorf("la 0001 no debe llevar DEFINER (depende del usuario):\n%s", up)
	}
	if out := clitest.DebeCorrer(t, "drift"); !strings.Contains(out, "Sin drift") {
		t.Errorf("drift tras adoptar:\n%s", out)
	}
	if n := contarMySQL(t, legado, "SELECT COUNT(*) FROM clientes"); n != 1 {
		t.Errorf("adoptar no debe tocar los datos: %d clientes", n)
	}

	// Un compañero reconstruye la base desde cero (y el trigger funciona).
	clitest.DebeCorrer(t, "env", "add", "companero", companero)
	clitest.DebeCorrer(t, "up", "--env", "companero")
	ejecutarMySQL(t, companero, "INSERT INTO clientes (nombre, correo) VALUES ('Beto', 'BETO@X.COM')")
	if n := contarMySQL(t, companero, "SELECT COUNT(*) FROM clientes WHERE correo = 'beto@x.com'"); n != 1 {
		t.Error("el trigger no se creó bien en la base del compañero")
	}

	// Cambios a mano en dev → drift → commit los guarda como migración.
	ejecutarMySQL(t, legado, `ALTER TABLE clientes ADD COLUMN telefono VARCHAR(20) NULL AFTER correo;
CREATE INDEX clientes_tel_idx ON clientes (telefono);`)
	if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "telefono") {
		t.Errorf("drift debía ver la columna nueva:\n%s", out)
	}
	out = clitest.DebeCorrer(t, "commit", "--env", "dev", "agregar telefono")
	if !strings.Contains(out, "0002_agregar_telefono") {
		t.Fatalf("commit:\n%s", out)
	}
	up2, _ := os.ReadFile(filepath.Join(dir, "migrations", "0002_agregar_telefono.up.sql"))
	if !strings.Contains(string(up2), "ADD COLUMN telefono varchar(20) AFTER correo") {
		t.Errorf("UP de la 0002:\n%s", up2)
	}
	if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "Sin drift") {
		t.Errorf("drift tras commit:\n%s", out)
	}

	// down y up sobre dev.
	clitest.DebeCorrer(t, "down", "--env", "dev")
	if contarMySQL(t, legado, "SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'clientes' AND COLUMN_NAME = 'telefono'") != 0 {
		t.Error("down no quitó la columna")
	}
	clitest.DebeCorrer(t, "up", "--env", "dev")
	if out := clitest.DebeCorrer(t, "status", "--env", "dev"); !strings.Contains(out, "0002_agregar_telefono") || !strings.Contains(out, "0 pendientes") {
		t.Errorf("status:\n%s", out)
	}

	// verificar crea una base temporal de MySQL en el mismo servidor.
	if out := clitest.DebeCorrer(t, "verificar", "--env", "dev"); !strings.Contains(out, "Todo bien") {
		t.Errorf("verificar:\n%s", out)
	}

	// Una migración que falla a la mitad: MySQL no deshace el DDL, y Marga lo dice.
	clitest.EscribirMigracion(t, dir, "0003_a_medias",
		"CREATE TABLE notas (id INT PRIMARY KEY);\nCREATE TABLE notas (id INT PRIMARY KEY);\n",
		"DROP TABLE IF EXISTS notas;\n")
	out, err = clitest.Correr(t, "up", "--env", "dev")
	if err == nil {
		t.Fatal("la 0003 debía fallar")
	}
	for _, quiero := range []string{"pudo quedar a medias", "MySQL no deshace", "MySQL 1050", "marga drift"} {
		if visto := err.Error() + "\n" + out; !strings.Contains(visto, quiero) {
			t.Errorf("falta %q en:\n%s", quiero, visto)
		}
	}
	if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "notas") {
		t.Errorf("drift debía mostrar la tabla que quedó creada:\n%s", out)
	}

	// marga sql no puede "probar y deshacer" un ALTER en MySQL: se niega en vez de
	// aplicarlo diciendo que no cambió nada. Las consultas y los datos sí se prueban.
	clitest.DebeFallar(t, "--guardar", "sql", "--env", "dev", "-c", "ALTER TABLE clientes ADD COLUMN x INT")
	clitest.DebeFallar(t, "--guardar", "sql", "--env", "dev", "-c", "SELECT 1; DROP TABLE pedidos")
	if contarMySQL(t, legado, "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'pedidos'") != 1 {
		t.Fatal("marga sql sin --guardar borró una tabla")
	}
	if out := clitest.DebeCorrer(t, "sql", "--env", "dev", "-c", "DELETE FROM clientes; SELECT COUNT(*) AS quedan FROM clientes"); !strings.Contains(out, "se deshizo") {
		t.Errorf("sql:\n%s", out)
	}
	if n := contarMySQL(t, legado, "SELECT COUNT(*) FROM clientes"); n != 1 {
		t.Errorf("el DELETE de prueba debía deshacerse: %d clientes", n)
	}
}

func ejecutarMySQL(t *testing.T, cadena, q string) {
	t.Helper()
	db := abrirMySQL(t, cadena)
	defer db.Close()
	if err := (mysql.Motor{}).Ejecutar(context.Background(), db, q); err != nil {
		t.Fatal(err)
	}
}

func contarMySQL(t *testing.T, cadena, q string) int {
	t.Helper()
	db := abrirMySQL(t, cadena)
	defer db.Close()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func abrirMySQL(t *testing.T, cadena string) *sql.DB {
	t.Helper()
	dsn, err := mysql.Motor{}.Conexion(cadena)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
