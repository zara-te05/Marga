package motor_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func TestConexionMySQL(t *testing.T) {
	m := mysql.Motor{}
	for entrada, quiere := range map[string][]string{
		"mysql://ana:s3cr%40to@db.local/tienda":                  {"ana:s3cr@to@tcp(db.local:3306)/tienda?", "multiStatements=true", "parseTime=true", "clientFoundRows=true"},
		"mysql://ana:x@127.0.0.1:3307/tienda?tls=skip-verify":    {"tcp(127.0.0.1:3307)/tienda", "tls=skip-verify"},
		"ana:x@tcp(localhost:3306)/tienda?charset=utf8mb4":       {"ana:x@tcp(localhost:3306)/tienda?", "charset=utf8mb4", "multiStatements=true"},
		"ana:x@tcp(localhost:3306)/tienda?multiStatements=false": {"multiStatements=true"},
	} {
		dsn, err := m.Conexion(entrada)
		if err != nil {
			t.Fatalf("%s: %v", entrada, err)
		}
		for _, q := range quiere {
			if !strings.Contains(dsn, q) {
				t.Errorf("%s → %s: falta %q", entrada, dsn, q)
			}
		}
	}
	if _, err := m.Conexion("mysql://ana:x@localhost:3306/"); err == nil {
		t.Error("sin base debería fallar")
	}
	if b, _ := mysql.BaseDeCadena("ana:x@tcp(h:3306)/tienda"); b != "tienda" {
		t.Errorf("base: %q", b)
	}
	if u, _ := mysql.ConBase("mysql://ana:x@h:3306/tienda?tls=true", "otra"); u != "mysql://ana:x@h:3306/otra?tls=true" {
		t.Errorf("ConBase URL: %s", u)
	}
	if u, _ := mysql.ConBase("ana:x@tcp(h:3306)/tienda", "otra"); !strings.Contains(u, "@tcp(h:3306)/otra") {
		t.Errorf("ConBase DSN: %s", u)
	}
	for _, s := range []string{"mysql://a@h/b", "a:b@tcp(h:3306)/c", "a@unix(/tmp/s)/c"} {
		if !mysql.EsCadena(s) {
			t.Errorf("%s debería reconocerse como MySQL", s)
		}
	}
	if mysql.EsCadena("postgres://a@h/b") {
		t.Error("postgres no es MySQL")
	}
}

func TestSentenciasConDelimiter(t *testing.T) {
	if s := mysql.Sentencias("CREATE TABLE a (x INT);\nCREATE TABLE b (x INT);\n"); len(s) != 1 {
		t.Fatalf("sin DELIMITER va completo (el servidor lo separa): %q", s)
	}
	if s := mysql.Sentencias("-- solo un comentario\n"); len(s) != 0 {
		t.Fatalf("solo comentarios: %q", s)
	}
	script := `CREATE TABLE a (x INT);
DELIMITER $$
CREATE PROCEDURE p()
BEGIN
  SELECT '$$ dentro de una cadena';
  SELECT 1; -- $$ en un comentario
END$$
CREATE TRIGGER t BEFORE INSERT ON a FOR EACH ROW BEGIN SET NEW.x = 1; END $$
DELIMITER ;
INSERT INTO a VALUES (1);
`
	s := mysql.Sentencias(script)
	if len(s) != 4 {
		t.Fatalf("esperaba 4 trozos, salieron %d: %q", len(s), s)
	}
	if !strings.Contains(s[1], "'$$ dentro de una cadena'") || !strings.HasSuffix(strings.TrimSpace(s[1]), "END") {
		t.Errorf("el procedimiento se cortó mal: %q", s[1])
	}
	if !strings.HasPrefix(strings.TrimSpace(s[3]), "INSERT") {
		t.Errorf("después de DELIMITER ; sigue el script normal: %q", s[3])
	}
}

func TestDDLMySQL(t *testing.T) {
	tab := esquema.Tabla{Nombre: "order", PK: []string{"id"}, Columnas: []esquema.Columna{
		{Nombre: "id", Tipo: "int unsigned", Identidad: "d"},
		{Nombre: "key", Tipo: "varchar(20)", Nulo: true, Defecto: "'x'"},
	}}
	ddl := mysql.DDLTabla(tab)
	for _, q := range []string{"CREATE TABLE `order`", "id int unsigned NOT NULL AUTO_INCREMENT", "`key` varchar(20) DEFAULT 'x'", "PRIMARY KEY (id)"} {
		if !strings.Contains(ddl, q) {
			t.Errorf("falta %q en:\n%s", q, ddl)
		}
	}
	f := mysql.DDLFuncion(esquema.Funcion{Definicion: "CREATE FUNCTION f() RETURNS INT DETERMINISTIC BEGIN RETURN 1; END"})
	if !strings.HasPrefix(f, "DELIMITER $$\n") || !strings.Contains(f, "END$$\nDELIMITER ;") {
		t.Errorf("una rutina con cuerpo compuesto va con DELIMITER:\n%s", f)
	}
	if g := mysql.DDLFuncion(esquema.Funcion{Definicion: "CREATE FUNCTION f() RETURNS INT DETERMINISTIC RETURN 1"}); strings.Contains(g, "DELIMITER") {
		t.Errorf("una rutina de una sola sentencia no necesita DELIMITER:\n%s", g)
	}
	if q := (mysql.Motor{}).SQL(`UPDATE t SET a = $1, b = CURRENT_TIMESTAMP WHERE c = $2`); q != `UPDATE t SET a = ?, b = UTC_TIMESTAMP(6) WHERE c = ?` {
		t.Errorf("SQL: %s", q)
	}
}
