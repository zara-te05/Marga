package sqlserver_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// idaYVuelta: el UP lleva de A a B, el DOWN regresa (dos veces), y desde cero se llega a los dos.
func idaYVuelta(t *testing.T, sqlA, sqlB string) esquema.Cambios {
	t.Helper()
	dev, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, dev, sqlA)
	a := leer(t, dev)
	pruebabd.ExecSQLServer(t, dev, sqlB)
	b := leer(t, dev)
	gen := sqlserver.Generar(a, b)
	otra, _ := pruebabd.AbrirSQLServer(t)
	pruebabd.ExecSQLServer(t, otra, sqlA)
	for i := range 2 {
		pruebabd.ExecSQLServer(t, otra, gen.Up)
		if d := esquema.Comparar(b, leer(t, otra)); len(d) != 0 {
			t.Fatalf("vuelta %d: el UP no llegó a B:\n%s\n%v", i, gen.Up, d)
		}
		pruebabd.ExecSQLServer(t, otra, gen.Down)
		if d := esquema.Comparar(a, leer(t, otra)); len(d) != 0 {
			t.Fatalf("vuelta %d: el DOWN no regresó a A:\n%s\n%v", i, gen.Down, d)
		}
	}
	for _, e := range []esquema.Esquema{a, b} {
		cero, _ := pruebabd.AbrirSQLServer(t)
		g := sqlserver.Generar(esquema.Esquema{}, e)
		pruebabd.ExecSQLServer(t, cero, g.Up)
		if d := esquema.Comparar(e, leer(t, cero)); len(d) != 0 {
			t.Fatalf("desde cero:\n%s\n%v", g.Up, d)
		}
		pruebabd.ExecSQLServer(t, cero, g.Down)
		if d := esquema.Comparar(esquema.Esquema{}, leer(t, cero)); len(d) != 0 {
			t.Fatalf("el DOWN completo dejó cosas:\n%s\n%v", g.Down, d)
		}
	}
	return gen
}

func TestSecuenciasYSinonimos(t *testing.T) {
	idaYVuelta(t, `
CREATE SEQUENCE folios AS int START WITH 100 INCREMENT BY 5 MINVALUE 1 MAXVALUE 9999 CYCLE CACHE 20;
CREATE SEQUENCE vieja AS bigint START WITH 1 INCREMENT BY 1 NO CACHE;
CREATE TABLE facturas (id int PRIMARY KEY DEFAULT NEXT VALUE FOR folios, v bigint DEFAULT NEXT VALUE FOR vieja);
CREATE SYNONYM f FOR dbo.facturas;
CREATE SYNONYM viejo FOR dbo.facturas;`, `
ALTER SEQUENCE folios INCREMENT BY 10 NO CYCLE;
DECLARE @d sysname = (SELECT name FROM sys.default_constraints WHERE COL_NAME(parent_object_id, parent_column_id) = 'v');
EXEC('ALTER TABLE facturas DROP CONSTRAINT ' + @d);
ALTER TABLE facturas DROP COLUMN v;
DROP SEQUENCE vieja;
CREATE SEQUENCE nueva AS decimal(18,0) START WITH 1;
CREATE TABLE notas (id int PRIMARY KEY);
DROP SYNONYM viejo; DROP SYNONYM f;
CREATE SYNONYM f FOR dbo.notas;`)
}

func TestTiposDeTabla(t *testing.T) {
	idaYVuelta(t, `
CREATE TYPE codigo FROM varchar(10) NOT NULL;
GO
CREATE TYPE lineas AS TABLE (id int NOT NULL PRIMARY KEY, cod codigo, cantidad int NOT NULL DEFAULT 1 CHECK (cantidad > 0), doble AS (cantidad * 2));
CREATE TYPE sueltas AS TABLE (x nvarchar(20) NULL);
CREATE TYPE viejas AS TABLE (x int);
GO
CREATE PROCEDURE guardar @l lineas READONLY AS SELECT COUNT(*) FROM @l;
GO
CREATE PROCEDURE otra @s sueltas READONLY AS SELECT COUNT(*) FROM @s;
`, `
DROP PROCEDURE guardar;
DROP TYPE lineas; DROP TYPE viejas;
CREATE TYPE lineas AS TABLE (id int NOT NULL, cod codigo, cantidad int NOT NULL, precio decimal(10,2) NULL, PRIMARY KEY NONCLUSTERED (id, cantidad DESC), UNIQUE CLUSTERED (cod));
GO
CREATE PROCEDURE guardar @l lineas READONLY AS SELECT COUNT(*) FROM @l;
`)
}

func TestSecurityPolicy(t *testing.T) {
	gen := idaYVuelta(t, `
CREATE TABLE notas (id int PRIMARY KEY, autor sysname NOT NULL, texto nvarchar(50) NULL);
CREATE TABLE temas (id int PRIMARY KEY, autor sysname NOT NULL);
GO
CREATE FUNCTION fn_mias(@autor sysname) RETURNS TABLE WITH SCHEMABINDING AS RETURN SELECT 1 AS ok WHERE @autor = USER_NAME();
GO
CREATE SECURITY POLICY mias ADD FILTER PREDICATE dbo.fn_mias(autor) ON dbo.notas, ADD BLOCK PREDICATE dbo.fn_mias(autor) ON dbo.notas AFTER INSERT WITH (STATE = ON);
GO
CREATE SECURITY POLICY apagada ADD FILTER PREDICATE dbo.fn_mias(autor) ON dbo.temas WITH (STATE = OFF);
`, `
DROP SECURITY POLICY mias; DROP SECURITY POLICY apagada;
GO
ALTER FUNCTION fn_mias(@autor sysname) RETURNS TABLE WITH SCHEMABINDING AS RETURN SELECT 1 AS ok WHERE @autor = USER_NAME() OR USER_NAME() = 'jefe';
`+`GO
ALTER TABLE notas ALTER COLUMN texto nvarchar(200) NULL;
GO
CREATE SECURITY POLICY mias ADD FILTER PREDICATE dbo.fn_mias(autor) ON dbo.notas, ADD BLOCK PREDICATE dbo.fn_mias(autor) ON dbo.notas AFTER INSERT WITH (STATE = ON);
GO
CREATE SECURITY POLICY apagada ADD FILTER PREDICATE dbo.fn_mias(autor) ON dbo.temas WITH (STATE = ON);
`)
	if strings.Index(gen.Up, "DROP SECURITY POLICY") > strings.Index(gen.Up, "DROP FUNCTION") {
		t.Errorf("la política se quita antes que su función:\n%s", gen.Up)
	}
}

func TestParticionesSQLServer(t *testing.T) {
	idaYVuelta(t, `
CREATE PARTITION FUNCTION pf_anio (date) AS RANGE RIGHT FOR VALUES ('2025-01-01', '2026-01-01');
CREATE PARTITION SCHEME ps_anio AS PARTITION pf_anio ALL TO ([PRIMARY]);
GO
CREATE TABLE ventas (id int NOT NULL, fecha date NOT NULL, total decimal(10,2) NULL, PRIMARY KEY (id, fecha)) ON ps_anio (fecha);
CREATE INDEX ix_total ON ventas (total);
CREATE TABLE sueltas (id int NULL, fecha date NULL) ON ps_anio (fecha);
CREATE CLUSTERED INDEX ix_sueltas ON sueltas (id) ON ps_anio (fecha);`, `
ALTER PARTITION SCHEME ps_anio NEXT USED [PRIMARY];
ALTER PARTITION FUNCTION pf_anio() SPLIT RANGE ('2027-01-01');
ALTER PARTITION FUNCTION pf_anio() MERGE RANGE ('2025-01-01');
CREATE PARTITION FUNCTION pf_region (nvarchar(10)) AS RANGE LEFT FOR VALUES (N'm', N'it''s');
CREATE PARTITION SCHEME ps_region AS PARTITION pf_region ALL TO ([PRIMARY]);
GO
CREATE TABLE regiones (r nvarchar(10) NOT NULL PRIMARY KEY) ON ps_region (r);`)
}
