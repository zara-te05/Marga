package mysql_test

import (
	"context"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func TestRenombres(t *testing.T) {
	ctx := context.Background()
	db, _ := pruebabd.AbrirMySQL(t)
	dev, _ := pruebabd.AbrirMySQL(t)
	inicial := `
CREATE TABLE clientes (id INT AUTO_INCREMENT PRIMARY KEY, tel VARCHAR(20) NOT NULL, edad INT CHECK (edad > 0), INDEX tel (tel), jefe INT, FOREIGN KEY (jefe) REFERENCES clientes (id));
CREATE TABLE pedidos (id INT PRIMARY KEY, cliente_id INT, CONSTRAINT fk_c FOREIGN KEY (cliente_id) REFERENCES clientes (id));
CREATE VIEW v_tel AS SELECT id, tel FROM clientes;
CREATE TRIGGER t_tel BEFORE INSERT ON clientes FOR EACH ROW SET NEW.tel = TRIM(NEW.tel);
`
	pruebabd.ExecMySQL(t, db, inicial+`INSERT INTO clientes (tel) VALUES ('555');`)
	pruebabd.ExecMySQL(t, dev, inicial)
	a, err := mysql.Motor{}.Leer(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	pruebabd.ExecMySQL(t, dev, `
DROP TRIGGER t_tel; DROP VIEW v_tel;
RENAME TABLE clientes TO personas;
ALTER TABLE personas RENAME COLUMN tel TO telefono;
CREATE VIEW v_tel AS SELECT id, telefono FROM personas;
CREATE TRIGGER t_tel BEFORE INSERT ON personas FOR EACH ROW SET NEW.telefono = TRIM(NEW.telefono);`)
	b, _ := mysql.Motor{}.Leer(ctx, dev)
	rs := []esquema.Renombre{
		{Clase: esquema.RenombreTabla, De: "clientes", A: "personas"},
		{Clase: esquema.RenombreColumna, Padre: "personas", De: "tel", A: "telefono"},
	}
	gen, err := motor.GenerarConRenombres(mysql.Motor{}, a, b, rs)
	if err != nil {
		t.Fatal(err)
	}
	pruebabd.ExecMySQL(t, db, gen.Up)
	if r, _ := (mysql.Motor{}).Leer(ctx, db); len(esquema.Comparar(b, r)) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, esquema.Comparar(b, r))
	}
	var tel string
	if err := db.QueryRow(`SELECT telefono FROM personas`).Scan(&tel); err != nil || tel != "555" {
		t.Fatalf("se perdieron los datos: %q %v\n%s", tel, err, gen.Up)
	}
	pruebabd.ExecMySQL(t, db, gen.Down)
	if r, _ := (mysql.Motor{}).Leer(ctx, db); len(esquema.Comparar(a, r)) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, esquema.Comparar(a, r))
	}
	// Una columna que usa un CHECK: MySQL no la renombra, y se dice antes de escribir nada.
	if _, err := (mysql.Motor{}).Renombrar(a, esquema.Renombre{Clase: esquema.RenombreColumna, Padre: "clientes", De: "edad", A: "anios"}); err == nil {
		t.Error("renombrar una columna con CHECK debía dar error")
	}
}
