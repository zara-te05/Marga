package sqlserver_test

import (
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Comentarios (MS_Description), permisos de roles y tipos alias: el UP, el DOWN y desde cero.
func TestComentariosPermisosYTipos(t *testing.T) {
	dev, _ := pruebabd.AbrirSQLServer(t)
	inicio := `
CREATE ROLE lector;
CREATE ROLE [mi editor];
GO
CREATE SCHEMA ventas;
GO
CREATE TYPE correo FROM nvarchar(200) NOT NULL;
CREATE TYPE viejo FROM int;
GO
CREATE TABLE clientes (id int IDENTITY PRIMARY KEY, nombre nvarchar(50) NOT NULL, email correo, v viejo, mayus AS (upper(nombre)));
CREATE TABLE ventas.pedidos (id int PRIMARY KEY);
GO
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
GO
CREATE PROCEDURE limpiar AS SET NOCOUNT ON;
GO
EXEC sp_addextendedproperty N'MS_Description', N'Los de siempre', N'SCHEMA', N'dbo', N'TABLE', N'clientes';
EXEC sp_addextendedproperty N'MS_Description', N'Completo', N'SCHEMA', N'dbo', N'TABLE', N'clientes', N'COLUMN', N'nombre';
EXEC sp_addextendedproperty N'MS_Description', N'En mayúsculas', N'SCHEMA', N'dbo', N'TABLE', N'clientes', N'COLUMN', N'mayus';
EXEC sp_addextendedproperty N'MS_Description', N'Para reportes', N'SCHEMA', N'dbo', N'VIEW', N'v_clientes';
GRANT SELECT, INSERT ON clientes TO lector WITH GRANT OPTION;
GRANT SELECT ON v_clientes TO lector;
DENY DELETE ON ventas.pedidos TO lector;
GRANT EXECUTE ON limpiar TO lector;
`
	pruebabd.ExecSQLServer(t, dev, inicio)
	a := leer(t, dev)
	if len(a.Dominios) != 2 || a.Buscar("clientes").Comentario != "Los de siempre" || len(a.Buscar("ventas.pedidos").Permisos) != 1 {
		t.Fatalf("lectura: %+v", a)
	}
	pruebabd.ExecSQLServer(t, dev, `
EXEC sp_updateextendedproperty N'MS_Description', N'It''s nuevo', N'SCHEMA', N'dbo', N'TABLE', N'clientes';
EXEC sp_dropextendedproperty N'MS_Description', N'SCHEMA', N'dbo', N'TABLE', N'clientes', N'COLUMN', N'mayus';
ALTER TABLE clientes DROP COLUMN mayus, v;
DROP TYPE viejo;
ALTER TABLE clientes ALTER COLUMN nombre nvarchar(80) NOT NULL;
ALTER TABLE clientes ADD mayus AS (upper(nombre));
EXEC sp_addextendedproperty N'MS_Description', N'En mayúsculas', N'SCHEMA', N'dbo', N'TABLE', N'clientes', N'COLUMN', N'mayus';
REVOKE INSERT ON clientes FROM lector CASCADE;
GRANT UPDATE ON clientes (nombre) TO [mi editor];
REVOKE DELETE ON ventas.pedidos FROM lector;
GO
CREATE TYPE codigo FROM varchar(10);
GO
CREATE TABLE ventas.codigos (id codigo NOT NULL PRIMARY KEY);
GRANT SELECT ON ventas.codigos TO public;
`)
	b := leer(t, dev)
	gen := sqlserver.Generar(a, b)

	db, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, db, inicio)
	for range 2 {
		pruebabd.ExecSQLServer(t, db, gen.Up)
		if d := esquema.Comparar(b, leer(t, db)); len(d) != 0 {
			t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, d)
		}
		pruebabd.ExecSQLServer(t, db, gen.Down)
		if d := esquema.Comparar(a, leer(t, db)); len(d) != 0 {
			t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, d)
		}
	}
	// Desde cero, en una base sin esos roles: la migración los crea.
	cero, _ := pruebabd.AbrirSQLServer(t)
	g := sqlserver.Generar(esquema.Esquema{}, b)
	pruebabd.ExecSQLServer(t, cero, g.Up)
	if d := esquema.Comparar(b, leer(t, cero)); len(d) != 0 {
		t.Fatalf("desde cero:\n%s\n%v", g.Up, d)
	}
}
