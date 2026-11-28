package sqlserver_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func leer(t *testing.T, db *sql.DB) esquema.Esquema {
	t.Helper()
	e, err := sqlserver.Leer(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Un esquema con lo que más se usa en SQL Server y varios casos difíciles:
// palabras reservadas como nombres, un esquema distinto de dbo, IDENTITY con
// semilla, DEFAULT y CHECK sin nombre (SQL Server les inventa uno), UNIQUE sin
// nombre, columnas calculadas, índices con INCLUDE, filtro y DESC, llaves foráneas
// en ciclo, una vista indexada, una función escalar, una de tabla, un procedimiento
// y un trigger desactivado.
const esquemaCompleto = `
CREATE SCHEMA ventas;
GO
CREATE TABLE clientes (
  id int IDENTITY(1,1) PRIMARY KEY,
  nombre nvarchar(120) NOT NULL DEFAULT N'sin ''nombre''',
  email nvarchar(200) NULL UNIQUE,
  [order] int NOT NULL DEFAULT 0,
  saldo decimal(10,2) NULL DEFAULT 0.00 CHECK (saldo >= 0),
  activo bit NOT NULL CONSTRAINT df_clientes_activo DEFAULT 1,
  creado datetime2 NOT NULL DEFAULT SYSUTCDATETIME(),
  nombre_mayus AS UPPER(nombre),
  CONSTRAINT ck_clientes_nombre CHECK (nombre <> N'')
);
CREATE INDEX ix_clientes_nombre ON clientes (nombre, creado DESC) INCLUDE (email) WHERE activo = 1;
CREATE TABLE ventas.pedidos (
  folio bigint IDENTITY(1000,5) NOT NULL,
  cliente_id int NOT NULL,
  total decimal(12,2) NOT NULL,
  iva AS (total * 0.16) PERSISTED,
  ultimo_detalle int NULL,
  CONSTRAINT pk_pedidos PRIMARY KEY (folio),
  CONSTRAINT fk_pedidos_cliente FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE TABLE detalle (
  id int IDENTITY PRIMARY KEY,
  pedido bigint NOT NULL REFERENCES ventas.pedidos (folio),
  [desc] nvarchar(max) NULL
);
ALTER TABLE ventas.pedidos ADD CONSTRAINT fk_pedidos_ultimo FOREIGN KEY (ultimo_detalle) REFERENCES detalle (id);
GO
CREATE VIEW v_clientes WITH SCHEMABINDING AS SELECT id, nombre FROM dbo.clientes WHERE activo = 1;
GO
CREATE UNIQUE CLUSTERED INDEX ix_v_clientes ON v_clientes (id);
GO
CREATE FUNCTION dbo.fn_iva(@monto decimal(12,2)) RETURNS decimal(12,2)
AS
BEGIN
  DECLARE @r decimal(12,2);
  SET @r = @monto * 0.16; -- un comentario con ; adentro
  RETURN @r;
END
GO
CREATE FUNCTION ventas.fn_pedidos(@cliente int) RETURNS TABLE
AS RETURN (SELECT folio, total, dbo.fn_iva(total) AS iva FROM ventas.pedidos WHERE cliente_id = @cliente);
GO
CREATE VIEW v_resumen AS
SELECT c.id, COUNT(p.folio) AS pedidos FROM v_clientes c LEFT JOIN ventas.pedidos p ON p.cliente_id = c.id GROUP BY c.id;
GO
CREATE PROCEDURE sp_cerrar @folio bigint, @resultado nvarchar(200) OUTPUT
AS
BEGIN
  SET NOCOUNT ON;
  IF NOT EXISTS (SELECT 1 FROM ventas.pedidos WHERE folio = @folio)
    SET @resultado = N'ERROR: no existe';
  ELSE
  BEGIN
    UPDATE ventas.pedidos SET total = total WHERE folio = @folio;
    SET @resultado = N'OK';
  END
END
GO
CREATE TRIGGER trg_clientes_ins ON clientes AFTER INSERT
AS
BEGIN
  SET NOCOUNT ON;
  UPDATE c SET email = LOWER(c.email) FROM clientes c JOIN inserted i ON i.id = c.id;
END
GO
CREATE TRIGGER trg_clientes_upd ON clientes AFTER UPDATE AS SET NOCOUNT ON;
GO
DISABLE TRIGGER trg_clientes_upd ON clientes;
`

// Adoptar y verificar dependen de esto: el SQL generado desde un esquema vacío
// tiene que reconstruir exactamente el mismo esquema en otra base (aunque los
// nombres que SQL Server inventa sean otros), y el DOWN tiene que dejarla vacía.
func TestReconstruirDesdeCero(t *testing.T) {
	orig, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, orig, esquemaCompleto)
	real := leer(t, orig)
	if len(real.Tablas) != 3 || len(real.Vistas) != 2 || len(real.Funciones) != 3 || len(real.Triggers) != 2 {
		t.Fatalf("no leyó todo: %d tablas, %d vistas, %d rutinas, %d triggers", len(real.Tablas), len(real.Vistas), len(real.Funciones), len(real.Triggers))
	}
	c := real.Buscar("clientes")
	if c == nil || c.PKNombre != "" || len(c.Checks) != 2 || c.Columnas[0].Identidad != "a" {
		t.Fatalf("clientes: %+v", c)
	}
	if p := real.Buscar("ventas.pedidos"); p == nil || p.PKNombre != "pk_pedidos" || p.Columnas[0].Identidad != "a:1000,5" || p.Columnas[3].Tipo != "AS ([total]*(0.16)) PERSISTED" {
		t.Fatalf("ventas.pedidos: %+v", p)
	}
	for _, col := range c.Columnas {
		switch col.Nombre {
		case "nombre":
			if col.Defecto != "N'sin ''nombre'''" {
				t.Errorf("DEFAULT con comillas: %q", col.Defecto)
			}
		case "order", "activo":
			if col.Defecto != "0" && col.Defecto != "1" {
				t.Errorf("DEFAULT sin paréntesis: %q", col.Defecto)
			}
		}
	}

	gen := sqlserver.Generar(esquema.Esquema{}, real)
	copia, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, copia, gen.Up)
	if d := esquema.Comparar(real, leer(t, copia)); len(d) != 0 {
		t.Fatalf("la copia no salió igual:\n%s\n%v", gen.Up, d)
	}
	pruebabd.ExecSQLServer(t, copia, gen.Down)
	if d := esquema.Comparar(esquema.Esquema{}, leer(t, copia)); len(d) != 0 {
		t.Fatalf("el DOWN no dejó la base vacía:\n%s\n%v", gen.Down, d)
	}
	if g := sqlserver.Generar(real, real); strings.TrimSpace(g.Up) != "" {
		t.Fatalf("sin cambios generó:\n%s", g.Up)
	}
}

// Ida y vuelta: el UP lleva de A a B y el DOWN regresa de B a A. Incluye cambios que
// en SQL Server obligan a quitar y volver a poner cosas: el tipo de una columna con
// índice, UNIQUE y DEFAULT; el tipo de la llave primaria a la que apunta una FK;
// CHECK y DEFAULT sin nombre que hay que buscar en el catálogo.
func TestIdaYVuelta(t *testing.T) {
	db, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, db, esquemaCompleto+`
GO
CREATE TABLE temporal (x int);`)
	a := leer(t, db)

	pruebabd.ExecSQLServer(t, db, `
ALTER TABLE clientes ADD telefono varchar(20) NULL;
DROP INDEX ix_clientes_nombre ON clientes;
GO
DECLARE @uq sysname = (SELECT name FROM sys.key_constraints WHERE parent_object_id = OBJECT_ID('clientes') AND type = 'UQ');
EXEC('ALTER TABLE clientes DROP CONSTRAINT ' + @uq);
GO
ALTER TABLE clientes ALTER COLUMN email nvarchar(250) NULL;
ALTER TABLE clientes ADD UNIQUE (email);
DECLARE @df sysname = (SELECT name FROM sys.default_constraints WHERE parent_object_id = OBJECT_ID('clientes') AND COL_NAME(parent_object_id, parent_column_id) = 'order');
EXEC('ALTER TABLE clientes DROP CONSTRAINT ' + @df);
ALTER TABLE clientes ADD DEFAULT 5 FOR [order];
DECLARE @ck sysname = (SELECT name FROM sys.check_constraints WHERE parent_object_id = OBJECT_ID('clientes') AND is_system_named = 1);
EXEC('ALTER TABLE clientes DROP CONSTRAINT ' + @ck);
ALTER TABLE clientes ADD CONSTRAINT ck_tel CHECK (telefono NOT LIKE '%[^0-9]%');
CREATE INDEX ix_clientes_tel ON clientes (telefono);
DROP TABLE temporal;
CREATE TABLE facturas (
  id int IDENTITY PRIMARY KEY,
  pedido bigint NULL CONSTRAINT fk_facturas_pedido REFERENCES ventas.pedidos (folio),
  folio varchar(20) NOT NULL DEFAULT ''
);
GO
DROP VIEW v_resumen;
GO
ALTER VIEW v_clientes WITH SCHEMABINDING AS SELECT id, nombre, telefono FROM dbo.clientes WHERE activo = 1;
GO
CREATE UNIQUE CLUSTERED INDEX ix_v_clientes ON v_clientes (id);
GO
DROP PROCEDURE sp_cerrar;
GO
ALTER FUNCTION dbo.fn_iva(@monto decimal(12,2)) RETURNS decimal(12,2) AS BEGIN RETURN @monto * 0.16; END
GO
DROP TRIGGER trg_clientes_upd;
GO
CREATE TRIGGER trg_facturas_ins ON facturas AFTER INSERT AS SET NOCOUNT ON;
`)
	b := leer(t, db)

	gen := sqlserver.Generar(a, b)
	for _, s := range []string{"facturas", "telefono", "DROP TABLE temporal", "ix_clientes_tel", "ALTER COLUMN email nvarchar(250) NULL"} {
		if !strings.Contains(gen.Up, s) {
			t.Errorf("el UP debería tener %q:\n%s", s, gen.Up)
		}
	}
	if len(gen.Avisos) == 0 {
		t.Error("debería avisar del borrado de la tabla y del cambio de tipo")
	}

	pruebabd.ExecSQLServer(t, db, gen.Down)
	if d := esquema.Comparar(a, leer(t, db)); len(d) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, d)
	}
	pruebabd.ExecSQLServer(t, db, gen.Up)
	if d := esquema.Comparar(b, leer(t, db)); len(d) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, d)
	}
}

// Cambiar el tipo de una llave primaria a la que apuntan llaves foráneas.
func TestCambiarTipoDeLlavePrimaria(t *testing.T) {
	db, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, db, `
CREATE TABLE a (id int NOT NULL PRIMARY KEY, nombre varchar(10) NULL);
CREATE TABLE b (id int IDENTITY PRIMARY KEY, a_id int NOT NULL REFERENCES a (id), INDEX ix_b_a (a_id));`)
	antes := leer(t, db)
	pruebabd.ExecSQLServer(t, db, `
DECLARE @fk nvarchar(max) = N'', @pk nvarchar(max) = N'';
SELECT @fk += N'ALTER TABLE ' + QUOTENAME(OBJECT_NAME(parent_object_id)) + N' DROP CONSTRAINT ' + QUOTENAME(name) + N';' FROM sys.foreign_keys;
SELECT @pk += N'ALTER TABLE ' + QUOTENAME(OBJECT_NAME(parent_object_id)) + N' DROP CONSTRAINT ' + QUOTENAME(name) + N';' FROM sys.key_constraints WHERE type = 'PK';
EXEC sp_executesql @fk;
EXEC sp_executesql @pk;
DROP INDEX ix_b_a ON b;
ALTER TABLE a ALTER COLUMN id bigint NOT NULL;
ALTER TABLE b ALTER COLUMN a_id bigint NOT NULL;
ALTER TABLE a ADD PRIMARY KEY (id);
ALTER TABLE b ADD PRIMARY KEY (id);
ALTER TABLE b ADD FOREIGN KEY (a_id) REFERENCES a (id);
CREATE INDEX ix_b_a ON b (a_id);`)
	despues := leer(t, db)
	gen := sqlserver.Generar(antes, despues)
	pruebabd.ExecSQLServer(t, db, gen.Down)
	if d := esquema.Comparar(antes, leer(t, db)); len(d) != 0 {
		t.Fatalf("el DOWN no regresó:\n%s\n%v", gen.Down, d)
	}
	pruebabd.ExecSQLServer(t, db, gen.Up)
	if d := esquema.Comparar(despues, leer(t, db)); len(d) != 0 {
		t.Fatalf("el UP no llegó:\n%s\n%v", gen.Up, d)
	}
}

// Un error en un script se reporta con la línea del archivo (no la del lote) y,
// dentro de una transacción, SQL Server deshace también el DDL anterior.
func TestErrorEnScript(t *testing.T) {
	db, _ := pruebabd.AbrirSQLServer(t)
	script := "CREATE TABLE a (id int);\nGO\nCREATE TABLE b (id int);\nCREATE TABLE c (id int,, x int);\nCREATE TABLE d (id int);\n"
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	err = sqlserver.Motor{}.Ejecutar(context.Background(), tx, script)
	_ = tx.Rollback()
	if err == nil {
		t.Fatal("debería fallar")
	}
	if msg := (sqlserver.Motor{}).Explicar(err, script).Error(); !strings.Contains(msg, "línea 4") || !strings.Contains(msg, "SQL Server 102") {
		t.Fatalf("mensaje: %s", msg)
	}
	if e := leer(t, db); len(e.Tablas) != 0 {
		t.Fatalf("SQL Server deshace el DDL con la transacción: %v", e.Tablas)
	}
}
