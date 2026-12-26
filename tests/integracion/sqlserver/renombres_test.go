package sqlserver_test

import (
	"context"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func TestRenombres(t *testing.T) {
	ctx := context.Background()
	db, _ := pruebabd.AbrirSQLServer(t)
	dev, _ := pruebabd.AbrirSQLServer(t)
	inicial := `
CREATE TABLE clientes (id int IDENTITY PRIMARY KEY, tel varchar(20) NOT NULL, edad int CHECK (edad > 0), INDEX tel (tel));
CREATE TABLE pedidos (id int PRIMARY KEY, cliente_id int CONSTRAINT fk_c REFERENCES clientes (id));
GO
CREATE VIEW v_tel AS SELECT id, tel FROM clientes;
GO
CREATE TRIGGER t_tel ON clientes AFTER INSERT AS SET NOCOUNT ON;
GO
`
	pruebabd.ExecSQLServer(t, db, inicial+`INSERT INTO clientes (tel) VALUES ('555');`)
	pruebabd.ExecSQLServer(t, dev, inicial)
	a, err := sqlserver.Motor{}.Leer(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	pruebabd.ExecSQLServer(t, dev, `
DROP TRIGGER t_tel; DROP VIEW v_tel;
EXEC sp_rename N'clientes', N'personas';
GO
EXEC sp_rename N'personas.tel', N'telefono', 'COLUMN';
GO
CREATE VIEW v_tel AS SELECT id, telefono FROM personas;
GO
CREATE TRIGGER t_tel ON personas AFTER INSERT AS SET NOCOUNT ON;`)
	b, _ := sqlserver.Motor{}.Leer(ctx, dev)
	rs := []esquema.Renombre{
		{Clase: esquema.RenombreTabla, De: "clientes", A: "personas"},
		{Clase: esquema.RenombreColumna, Padre: "personas", De: "tel", A: "telefono"},
	}
	gen, err := motor.GenerarConRenombres(sqlserver.Motor{}, a, b, rs)
	if err != nil {
		t.Fatal(err)
	}
	pruebabd.ExecSQLServer(t, db, gen.Up)
	if r, _ := (sqlserver.Motor{}).Leer(ctx, db); len(esquema.Comparar(b, r)) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, esquema.Comparar(b, r))
	}
	var tel string
	if err := db.QueryRow(`SELECT telefono FROM personas`).Scan(&tel); err != nil || tel != "555" {
		t.Fatalf("se perdieron los datos: %q %v\n%s", tel, err, gen.Up)
	}
	pruebabd.ExecSQLServer(t, db, gen.Down)
	if r, _ := (sqlserver.Motor{}).Leer(ctx, db); len(esquema.Comparar(a, r)) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, esquema.Comparar(a, r))
	}
	// Una columna que usa un CHECK: SQL Server no la renombra, y se dice antes de escribir nada.
	if _, err := (sqlserver.Motor{}).Renombrar(a, esquema.Renombre{Clase: esquema.RenombreColumna, Padre: "clientes", De: "edad", A: "anios"}); err == nil {
		t.Error("renombrar una columna con CHECK debía dar error")
	}
}
