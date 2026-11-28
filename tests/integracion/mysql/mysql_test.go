package mysql_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func leer(t *testing.T, db *sql.DB) esquema.Esquema {
	t.Helper()
	e, err := mysql.Leer(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Un esquema con lo que más se usa en MySQL y varios casos difíciles: palabras
// reservadas como nombres, DEFAULT con comillas y expresiones, columnas generadas,
// ON UPDATE CURRENT_TIMESTAMP, AUTO_INCREMENT que no es la llave primaria, CHECK
// con texto, índices funcionales y con prefijo, llaves foráneas en ciclo.
const esquemaCompleto = `
CREATE TABLE clientes (
  id INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  nombre VARCHAR(120) NOT NULL DEFAULT 'sin ''nombre''',
  email VARCHAR(200) NULL,
` + "  `order` INT NOT NULL DEFAULT 0," + `
  saldo DECIMAL(10,2) DEFAULT 0.00,
  activo TINYINT(1) NOT NULL DEFAULT 1,
  tipo ENUM('persona','empresa') NOT NULL DEFAULT 'persona',
  datos JSON DEFAULT (JSON_OBJECT()),
  creado TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  modificado DATETIME(3) NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  nombre_mayus VARCHAR(120) AS (UPPER(nombre)) VIRTUAL,
  UNIQUE KEY clientes_email_uq (email),
  KEY clientes_nombre_idx (nombre(20), creado DESC),
  CONSTRAINT clientes_saldo_ck CHECK (saldo >= 0),
  CONSTRAINT clientes_nombre_ck CHECK (nombre <> '')
);
CREATE TABLE pedidos (
  folio BIGINT NOT NULL,
  num INT NOT NULL AUTO_INCREMENT,
  cliente_id INT UNSIGNED NOT NULL,
  total DECIMAL(12,2) NOT NULL,
  iva DECIMAL(12,2) GENERATED ALWAYS AS (total * 0.16) STORED,
  ultimo_detalle INT NULL,
  PRIMARY KEY (folio),
  UNIQUE KEY pedidos_num_uq (num),
  KEY pedidos_funcional_idx ((total * 2)),
  CONSTRAINT pedidos_cliente_fk FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE TABLE detalle (
  id INT AUTO_INCREMENT PRIMARY KEY,
  pedido BIGINT NOT NULL,
  ` + "`desc`" + ` TEXT,
  FOREIGN KEY (pedido) REFERENCES pedidos (folio)
);
ALTER TABLE pedidos ADD CONSTRAINT pedidos_ultimo_fk FOREIGN KEY (ultimo_detalle) REFERENCES detalle (id) ON DELETE SET NULL;

CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes WHERE activo = 1 WITH CHECK OPTION;
CREATE SQL SECURITY INVOKER VIEW v_resumen AS SELECT c.id, COUNT(p.folio) AS pedidos FROM v_clientes c LEFT JOIN pedidos p ON p.cliente_id = c.id GROUP BY c.id;

DELIMITER $$
CREATE FUNCTION fn_iva(monto DECIMAL(12,2)) RETURNS DECIMAL(12,2) DETERMINISTIC
BEGIN
  DECLARE r DECIMAL(12,2);
  SET r = monto * 0.16; -- un comentario con ; adentro
  RETURN r;
END$$
CREATE PROCEDURE sp_cerrar(IN p_folio BIGINT, OUT p_resultado VARCHAR(200))
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pedidos WHERE folio = p_folio) THEN
    SET p_resultado = 'ERROR: no existe';
  ELSE
    UPDATE pedidos SET total = total WHERE folio = p_folio;
    SET p_resultado = 'OK';
  END IF;
END$$
CREATE TRIGGER trg_clientes_bi BEFORE INSERT ON clientes FOR EACH ROW
BEGIN
  SET NEW.nombre = TRIM(NEW.nombre);
END$$
DELIMITER ;
CREATE TRIGGER trg_clientes_bi2 BEFORE INSERT ON clientes FOR EACH ROW SET NEW.email = LOWER(NEW.email);
`

// Adoptar y verificar dependen de esto: el SQL generado desde un esquema vacío
// tiene que reconstruir exactamente el mismo esquema en otra base, y el DOWN
// tiene que dejarla vacía.
func TestReconstruirDesdeCero(t *testing.T) {
	orig, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, orig, esquemaCompleto)
	real := leer(t, orig)
	if len(real.Tablas) != 3 || len(real.Vistas) != 2 || len(real.Funciones) != 2 || len(real.Triggers) != 2 {
		t.Fatalf("no leyó todo: %d tablas, %d vistas, %d rutinas, %d triggers", len(real.Tablas), len(real.Vistas), len(real.Funciones), len(real.Triggers))
	}

	gen := mysql.Generar(esquema.Esquema{}, real)
	copia, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, copia, gen.Up)
	if d := esquema.Comparar(real, leer(t, copia)); len(d) != 0 {
		t.Fatalf("la copia no salió igual:\n%s\n%v", gen.Up, d)
	}
	pruebabd.ExecMySQL(t, copia, gen.Down)
	if d := esquema.Comparar(esquema.Esquema{}, leer(t, copia)); len(d) != 0 {
		t.Fatalf("el DOWN no dejó la base vacía:\n%s\n%v", gen.Down, d)
	}
	// Sin cambios no genera nada.
	if g := mysql.Generar(real, real); strings.TrimSpace(g.Up) != "" {
		t.Fatalf("sin cambios generó:\n%s", g.Up)
	}
}

// Ida y vuelta: el UP lleva de A a B y el DOWN regresa de B a A.
func TestIdaYVuelta(t *testing.T) {
	db, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, db, esquemaCompleto+`
CREATE TABLE temporal (x INT);`)
	a := leer(t, db)

	pruebabd.ExecMySQL(t, db, `
ALTER TABLE clientes ADD COLUMN telefono VARCHAR(20) NULL AFTER email;
ALTER TABLE clientes MODIFY COLUMN email VARCHAR(250) NULL;
ALTER TABLE clientes MODIFY COLUMN nombre VARCHAR(150) NULL DEFAULT 'anónimo';
ALTER TABLE clientes DROP CHECK clientes_nombre_ck;
ALTER TABLE clientes ADD CONSTRAINT clientes_tel_ck CHECK (telefono REGEXP '^[0-9]+$');
ALTER TABLE pedidos DROP FOREIGN KEY pedidos_cliente_fk;
ALTER TABLE clientes MODIFY COLUMN id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT;
ALTER TABLE pedidos MODIFY COLUMN cliente_id BIGINT UNSIGNED NOT NULL;
ALTER TABLE pedidos ADD CONSTRAINT pedidos_cliente_fk FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE ON UPDATE CASCADE;
DROP INDEX clientes_nombre_idx ON clientes;
CREATE INDEX clientes_tel_idx ON clientes (telefono);
DROP TABLE temporal;
CREATE TABLE facturas (
  id INT AUTO_INCREMENT PRIMARY KEY,
  pedido BIGINT NULL,
  folio VARCHAR(20) NOT NULL DEFAULT '',
  CONSTRAINT facturas_pedido_fk FOREIGN KEY (pedido) REFERENCES pedidos (folio)
);
DROP VIEW v_resumen;
CREATE OR REPLACE VIEW v_clientes AS SELECT id, nombre, telefono FROM clientes WHERE activo = 1;
DROP PROCEDURE sp_cerrar;
DROP FUNCTION fn_iva;
CREATE FUNCTION fn_iva(monto DECIMAL(12,2)) RETURNS DECIMAL(12,2) DETERMINISTIC RETURN monto * 0.16;
DROP TRIGGER trg_clientes_bi2;
CREATE TRIGGER trg_facturas_bi BEFORE INSERT ON facturas FOR EACH ROW SET NEW.folio = UPPER(NEW.folio);`)
	b := leer(t, db)

	gen := mysql.Generar(a, b)
	for _, s := range []string{"facturas", "telefono", "DROP TABLE temporal", "clientes_tel_idx", "MODIFY COLUMN cliente_id", "DROP FOREIGN KEY pedidos_cliente_fk"} {
		if !strings.Contains(gen.Up, s) {
			t.Errorf("el UP debería tener %q:\n%s", s, gen.Up)
		}
	}
	if len(gen.Avisos) == 0 {
		t.Error("debería avisar del borrado de la tabla y del cambio de tipo")
	}

	pruebabd.ExecMySQL(t, db, gen.Down)
	if d := esquema.Comparar(a, leer(t, db)); len(d) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, d)
	}
	pruebabd.ExecMySQL(t, db, gen.Up)
	if d := esquema.Comparar(b, leer(t, db)); len(d) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, d)
	}
}

// Las vistas no deben llevar el nombre de la base: si no, la migración generada
// en una base apuntaría a esa base y no a la del entorno donde se aplica.
func TestVistaSinNombreDeBase(t *testing.T) {
	db, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, db, `CREATE TABLE t (id INT PRIMARY KEY); CREATE VIEW v AS SELECT id FROM t;`)
	var base string
	if err := db.QueryRow(`SELECT DATABASE()`).Scan(&base); err != nil {
		t.Fatal(err)
	}
	e := leer(t, db)
	if len(e.Vistas) != 1 || strings.Contains(e.Vistas[0].Definicion, base) {
		t.Fatalf("la vista trae el nombre de la base: %+v", e.Vistas)
	}
	if len(e.Vistas[0].Depende) != 1 || e.Vistas[0].Depende[0] != "tabla:t" {
		t.Fatalf("dependencias: %v", e.Vistas[0].Depende)
	}
}

// Un error en la tercera sentencia de un script se reporta (no se pierde entre
// los resultados de las anteriores) y dice en qué línea está.
func TestErrorEnScript(t *testing.T) {
	db, _ := pruebabd.AbrirMySQL(t)
	script := "CREATE TABLE a (id INT);\nCREATE TABLE b (id INT);\nCREATE TABLE c (id INT,, x INT);\nCREATE TABLE d (id INT);\n"
	err := mysql.Motor{}.Ejecutar(context.Background(), db, script)
	if err == nil {
		t.Fatal("debería fallar")
	}
	if msg := (mysql.Motor{}).Explicar(err, script).Error(); !strings.Contains(msg, "línea 3") || !strings.Contains(msg, "MySQL 1064") {
		t.Fatalf("mensaje: %s", msg)
	}
	e := leer(t, db)
	if e.Buscar("a") == nil || e.Buscar("b") == nil || e.Buscar("d") != nil {
		t.Fatalf("debería quedar lo anterior al error (MySQL no deshace DDL): %v", e.Tablas)
	}
}
