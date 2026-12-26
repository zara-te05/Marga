package mysql_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func leerMy(t *testing.T, db *sql.DB) esquema.Esquema {
	t.Helper()
	e, err := mysql.Leer(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Comentarios, particiones y permisos: el UP y el DOWN, y desde cero.
func TestComentariosParticionesYPermisos(t *testing.T) {
	dev, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, dev, `CREATE USER IF NOT EXISTS 'marga_lector'@'%'; CREATE USER IF NOT EXISTS 'marga editor'@'localhost';`)
	inicio := `
CREATE TABLE clientes (id INT AUTO_INCREMENT PRIMARY KEY, nombre VARCHAR(50) COMMENT 'Completo', tel VARCHAR(20)) COMMENT = 'Los de siempre';
CREATE TABLE ventas (id INT NOT NULL, fecha DATE NOT NULL, region VARCHAR(10), PRIMARY KEY (id, fecha))
  PARTITION BY RANGE (YEAR(fecha)) (PARTITION p25 VALUES LESS THAN (2026), PARTITION resto VALUES LESS THAN MAXVALUE);
CREATE TABLE logs (id INT PRIMARY KEY, t VARCHAR(10));
CREATE VIEW v_clientes AS SELECT id FROM clientes;
GRANT SELECT, INSERT ON clientes TO 'marga_lector'@'%' WITH GRANT OPTION;
GRANT SELECT ON v_clientes TO 'marga_lector'@'%';
GRANT SELECT ON logs TO 'marga editor'@'localhost';
`
	pruebabd.ExecMySQL(t, dev, inicio)
	a := leerMy(t, dev)
	pruebabd.ExecMySQL(t, dev, `
ALTER TABLE clientes MODIFY COLUMN nombre VARCHAR(50), MODIFY COLUMN tel VARCHAR(20) COMMENT 'It''s \\ con lada', COMMENT = '';
ALTER TABLE ventas PARTITION BY RANGE COLUMNS (fecha) (PARTITION p25 VALUES LESS THAN ('2026-01-01'), PARTITION p26 VALUES LESS THAN ('2027-01-01'), PARTITION resto VALUES LESS THAN (MAXVALUE));
ALTER TABLE logs PARTITION BY HASH (id) PARTITIONS 4;
REVOKE INSERT, GRANT OPTION ON clientes FROM 'marga_lector'@'%';
GRANT UPDATE (nombre, tel) ON clientes TO 'marga_lector'@'%';
REVOKE SELECT ON logs FROM 'marga editor'@'localhost';
CREATE TABLE codigos (id INT PRIMARY KEY COMMENT 'uno') COMMENT 'dos' PARTITION BY KEY () PARTITIONS 2;
GRANT ALL ON codigos TO 'marga editor'@'localhost';`)
	b := leerMy(t, dev)
	gen := mysql.Generar(a, b)

	db, _ := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, db, inicio+"INSERT INTO ventas VALUES (1, '2025-05-05', 'n'), (2, '2026-05-05', 's');")
	for range 2 {
		pruebabd.ExecMySQL(t, db, gen.Up)
		if d := esquema.Comparar(b, leerMy(t, db)); len(d) != 0 {
			t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, d)
		}
		pruebabd.ExecMySQL(t, db, gen.Down)
		if d := esquema.Comparar(a, leerMy(t, db)); len(d) != 0 {
			t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, d)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ventas`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("cambiar particiones perdió filas: %d %v", n, err)
	}
	for _, e := range []esquema.Esquema{a, b} {
		cero, _ := pruebabd.AbrirMySQL(t)
		g := mysql.Generar(esquema.Esquema{}, e)
		pruebabd.ExecMySQL(t, cero, g.Up)
		if d := esquema.Comparar(e, leerMy(t, cero)); len(d) != 0 {
			t.Fatalf("desde cero:\n%s\n%v", g.Up, d)
		}
		pruebabd.ExecMySQL(t, cero, g.Down)
	}

	// Los permisos no siguen a una tabla renombrada: la migración los vuelve a dar.
	r := esquema.Renombre{Clase: esquema.RenombreTabla, De: "clientes", A: "personas"}
	c := esquema.Renombrar(a, []esquema.Renombre{r})
	c.Vistas = nil
	g, err := motor.GenerarConRenombres(mysql.Motor{}, a, c, []esquema.Renombre{r})
	if err != nil {
		t.Fatal(err)
	}
	pruebabd.ExecMySQL(t, db, g.Up)
	if d := esquema.Comparar(c, leerMy(t, db)); len(d) != 0 {
		t.Fatalf("renombrar con permisos:\n%s\n%v", g.Up, d)
	}
}

// Borrar una base temporal no deja permisos huérfanos en el servidor.
func TestBaseTemporalNoDejaPermisos(t *testing.T) {
	ctx := context.Background()
	db, url := pruebabd.AbrirMySQL(t)
	pruebabd.ExecMySQL(t, db, `CREATE USER IF NOT EXISTS 'marga_lector'@'%';`)
	nombre, u, fin, err := mysql.Motor{}.BaseTemporal(ctx, url, "marga_prueba_")
	if err != nil {
		t.Fatal(err)
	}
	dsn, _ := mysql.Motor{}.Conexion(u)
	temp, _ := sql.Open("mysql", dsn)
	pruebabd.ExecMySQL(t, temp, `CREATE TABLE t (id INT, x INT); GRANT SELECT, UPDATE (x) ON t TO 'marga_lector'@'%' WITH GRANT OPTION;`)
	temp.Close()
	if err := fin(true); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM mysql.tables_priv WHERE Db = ?) + (SELECT COUNT(*) FROM mysql.columns_priv WHERE Db = ?)`, nombre, nombre).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quedaron %d permisos de %s: %v", n, nombre, err)
	}
	if strings.TrimSpace(nombre) == "" {
		t.Fatal("sin nombre")
	}
}
