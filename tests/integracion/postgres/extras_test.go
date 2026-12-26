package postgres_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/postgres"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

func leerPg(t *testing.T, db *sql.DB) esquema.Esquema {
	t.Helper()
	e, err := postgres.Leer(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// idaYVuelta: el UP lleva una base con `a` a `b`, el DOWN la regresa, y desde cero se llega a los dos.
func idaYVuelta(t *testing.T, sqlA, sqlB string) esquema.Cambios {
	t.Helper()
	dev, _ := pruebabd.Abrir(t)
	pruebabd.Exec(t, dev, sqlA)
	a := leerPg(t, dev)
	pruebabd.Exec(t, dev, sqlB)
	b := leerPg(t, dev)
	gen := postgres.Generar(a, b)

	otra, _ := pruebabd.Abrir(t)
	pruebabd.Exec(t, otra, sqlA)
	for i := range 2 { // dos veces: después de un DOWN se tiene que poder subir otra vez
		pruebabd.Exec(t, otra, gen.Up)
		if d := esquema.Comparar(b, leerPg(t, otra)); len(d) != 0 {
			t.Fatalf("vuelta %d: el UP no llegó a B:\n%s\n%v", i, gen.Up, d)
		}
		pruebabd.Exec(t, otra, gen.Down)
		if d := esquema.Comparar(a, leerPg(t, otra)); len(d) != 0 {
			t.Fatalf("vuelta %d: el DOWN no regresó a A:\n%s\n%v", i, gen.Down, d)
		}
	}
	for _, e := range []esquema.Esquema{a, b} {
		cero, _ := pruebabd.Abrir(t)
		g := postgres.Generar(esquema.Esquema{}, e)
		pruebabd.Exec(t, cero, g.Up)
		if d := esquema.Comparar(e, leerPg(t, cero)); len(d) != 0 {
			t.Fatalf("desde cero no se llega:\n%s\n%v", g.Up, d)
		}
		pruebabd.Exec(t, cero, g.Down)
		if d := esquema.Comparar(esquema.Esquema{}, leerPg(t, cero)); len(d) != 0 {
			t.Fatalf("el DOWN completo dejó cosas:\n%s\n%v", g.Down, d)
		}
	}
	return gen
}

// Los roles son de todo el servidor: se crean si faltan y se dejan.
func crearRoles(t *testing.T, roles ...string) {
	t.Helper()
	db, _ := pruebabd.Abrir(t)
	for _, r := range roles {
		if _, err := db.Exec(`CREATE ROLE ` + r); err != nil && !strings.Contains(err.Error(), "already exists") {
			t.Fatal(err)
		}
	}
}

func TestPermisosYComentarios(t *testing.T) {
	crearRoles(t, "marga_lector", `"marga Editor"`)
	gen := idaYVuelta(t, `
CREATE TABLE clientes (id serial PRIMARY KEY, nombre text, tel text);
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
CREATE FUNCTION saludar(n text) RETURNS text LANGUAGE sql AS $$ SELECT 'hola ' || n $$;
CREATE FUNCTION secreta() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;
REVOKE EXECUTE ON FUNCTION secreta() FROM PUBLIC;
GRANT SELECT, INSERT ON clientes TO marga_lector WITH GRANT OPTION;
GRANT SELECT ON v_clientes TO marga_lector;
GRANT EXECUTE ON FUNCTION saludar(text) TO marga_lector;
COMMENT ON TABLE clientes IS 'Los de siempre';
COMMENT ON COLUMN clientes.tel IS 'Con lada';
COMMENT ON VIEW v_clientes IS 'Para reportes';
COMMENT ON FUNCTION saludar(text) IS 'Saluda';`, `
REVOKE ALL ON clientes FROM marga_lector CASCADE;
GRANT SELECT (id, nombre), UPDATE (nombre) ON clientes TO marga_lector;
GRANT ALL ON clientes TO "marga Editor";
GRANT USAGE ON SEQUENCE clientes_id_seq TO "marga Editor";
REVOKE EXECUTE ON FUNCTION saludar(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION secreta() TO PUBLIC;
COMMENT ON TABLE clientes IS E'It''s \\ nuevo\nen dos líneas';
COMMENT ON COLUMN clientes.tel IS NULL;
COMMENT ON COLUMN clientes.nombre IS 'Completo';
DROP VIEW v_clientes;
ALTER TABLE clientes ALTER COLUMN nombre TYPE varchar(80);
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
GRANT SELECT ON v_clientes TO marga_lector;
COMMENT ON VIEW v_clientes IS 'Para reportes';`)
	// La vista se rehace por el cambio de tipo: recupera su permiso y su comentario.
	for _, s := range []string{"GRANT SELECT ON v_clientes TO marga_lector;", "COMMENT ON VIEW v_clientes IS 'Para reportes';", "SELECT (id, nombre)"} {
		if !strings.Contains(gen.Up, s) {
			t.Errorf("falta %q:\n%s", s, gen.Up)
		}
	}
	if !strings.Contains(strings.Join(gen.Avisos, "\n"), "deben existir") {
		t.Errorf("debía avisar de los roles: %v", gen.Avisos)
	}
}

func TestSeguridadPorFilas(t *testing.T) {
	crearRoles(t, "marga_lector")
	gen := idaYVuelta(t, `
CREATE TABLE equipos (id int PRIMARY KEY, dueno text);
CREATE TABLE notas (id int PRIMARY KEY, equipo int, autor text, privada boolean);
CREATE FUNCTION mi_equipo() RETURNS int LANGUAGE sql STABLE AS $$ SELECT 1 $$;
ALTER TABLE notas ENABLE ROW LEVEL SECURITY;
CREATE POLICY del_equipo ON notas USING (equipo = mi_equipo());
CREATE POLICY propias ON notas FOR UPDATE TO marga_lector USING (autor = current_user) WITH CHECK (autor = current_user);
CREATE POLICY por_dueno ON notas FOR SELECT USING (EXISTS (SELECT 1 FROM equipos e WHERE e.id = notas.equipo AND e.dueno = current_user));`, `
ALTER TABLE notas FORCE ROW LEVEL SECURITY;
ALTER TABLE equipos ENABLE ROW LEVEL SECURITY;
DROP POLICY propias ON notas;
CREATE POLICY propias ON notas AS RESTRICTIVE FOR UPDATE TO marga_lector USING (autor = current_user AND NOT privada);
DROP POLICY del_equipo ON notas; DROP POLICY por_dueno ON notas;
ALTER TABLE notas ALTER COLUMN equipo TYPE bigint;
CREATE POLICY del_equipo ON notas USING (equipo = mi_equipo());
CREATE POLICY por_dueno ON notas FOR SELECT USING (EXISTS (SELECT 1 FROM equipos e WHERE e.id = notas.equipo AND e.dueno = current_user));
CREATE POLICY todos ON equipos FOR SELECT TO PUBLIC USING (true);`+"\n")
	if strings.Contains(gen.Up, "DISABLE ROW LEVEL") {
		t.Errorf("no debía desactivar nada:\n%s", gen.Up)
	}
}

func TestDominios(t *testing.T) {
	idaYVuelta(t, `
CREATE FUNCTION valido(t text) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$ SELECT t <> '' $$;
CREATE DOMAIN correo AS text CONSTRAINT con_arroba CHECK (VALUE LIKE '%@%');
CREATE DOMAIN monto AS numeric(10,2) DEFAULT 0 NOT NULL;
CREATE DOMAIN viejo AS int;
CREATE TABLE clientes (id int PRIMARY KEY, correo correo, saldo monto, v viejo);`, `
ALTER TABLE clientes DROP COLUMN v;
DROP DOMAIN viejo;
ALTER DOMAIN correo DROP CONSTRAINT con_arroba;
ALTER DOMAIN correo ADD CONSTRAINT con_arroba CHECK (VALUE ~ '^[^@]+@[^@]+$');
ALTER DOMAIN correo SET NOT NULL;
ALTER DOMAIN monto DROP NOT NULL;
ALTER DOMAIN monto SET DEFAULT 1;
COMMENT ON DOMAIN monto IS 'En pesos';
CREATE DOMAIN codigo AS text CONSTRAINT codigo_ok CHECK (valido(VALUE));
CREATE DOMAIN codigo_corto AS codigo CONSTRAINT corto CHECK (length(VALUE) < 5);
ALTER TABLE clientes ADD COLUMN codigo codigo_corto;`)
}

func TestParticiones(t *testing.T) {
	crearRoles(t, "marga_lector")
	gen := idaYVuelta(t, `
CREATE TABLE clientes (id int PRIMARY KEY);
CREATE FUNCTION nada() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TABLE ventas (id bigint GENERATED ALWAYS AS IDENTITY, fecha date NOT NULL, cliente int REFERENCES clientes, region text,
  total numeric CHECK (total >= 0), PRIMARY KEY (id, fecha), UNIQUE (region, fecha)) PARTITION BY RANGE (fecha);
CREATE INDEX ventas_cliente ON ventas (cliente);
CREATE TABLE ventas_2025 PARTITION OF ventas FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
CREATE TABLE ventas_otras PARTITION OF ventas DEFAULT;
CREATE TRIGGER t_ventas BEFORE INSERT ON ventas FOR EACH ROW EXECUTE FUNCTION nada();`, `
CREATE TABLE a_ventas_2026 PARTITION OF ventas FOR VALUES FROM ('2026-01-01') TO ('2027-01-01') PARTITION BY RANGE (fecha);
CREATE TABLE a_2026_a PARTITION OF a_ventas_2026 FOR VALUES FROM ('2026-01-01') TO ('2026-07-01');
CREATE INDEX solo_a ON a_2026_a (total);
GRANT SELECT ON a_2026_a TO marga_lector;
ALTER TABLE ventas ADD COLUMN nota text;
ALTER TABLE ventas DETACH PARTITION ventas_2025;
DROP TABLE ventas_otras;
CREATE TABLE eventos (id int, tipo text) PARTITION BY HASH (id);
CREATE TABLE eventos_0 PARTITION OF eventos FOR VALUES WITH (MODULUS 2, REMAINDER 0);`)
	if !strings.Contains(gen.Up, "DETACH PARTITION ventas_2025") || strings.Contains(gen.Up, "DROP TABLE ventas_2025") {
		t.Errorf("separar una partición no debe borrarla:\n%s", gen.Up)
	}
}

// Una línea base del formato 2 no sabe de permisos, comentarios ni particiones: la primera
// vez que se lee con esta versión no cuentan como cambios hechos a mano.
func TestLineaBaseV2(t *testing.T) {
	crearRoles(t, "marga_lector")
	db, _ := pruebabd.Abrir(t)
	pruebabd.Exec(t, db, `
CREATE DOMAIN d AS int;
CREATE TABLE t (id int, f date) PARTITION BY RANGE (f);
CREATE TABLE t1 PARTITION OF t FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
COMMENT ON TABLE t IS 'x'; GRANT SELECT ON t TO marga_lector;
CREATE FUNCTION f() RETURNS int LANGUAGE sql AS 'SELECT 1';`)
	real := leerPg(t, db)
	v2 := esquema.Esquema{Version: 2, Motor: "postgresql", Tablas: []esquema.Tabla{
		{Nombre: "t", Columnas: []esquema.Columna{{Nombre: "id", Tipo: "integer", Nulo: true}, {Nombre: "f", Tipo: "date", Nulo: true}}},
		{Nombre: "t1", Columnas: []esquema.Columna{{Nombre: "id", Tipo: "integer", Nulo: true}, {Nombre: "f", Tipo: "date", Nulo: true}}},
	}, Funciones: []esquema.Funcion{{Nombre: "f", Retorno: "integer", Definicion: real.Funciones[0].Definicion}}}
	e, nuevos := esquema.Completar(v2, real)
	if d := esquema.Comparar(e, real); len(d) != 0 || len(nuevos) != 3 {
		t.Fatalf("diferencias %v, incorporados %v", d, nuevos)
	}
	if g := postgres.Generar(e, real); strings.TrimSpace(g.Up+g.Down) != "" {
		t.Fatalf("no debía generar nada:\n%s\n%s", g.Up, g.Down)
	}
}

// Nombres que necesitan comillas (mayúsculas, como los de Prisma o Entity Framework, y
// palabras reservadas), en todos los objetos.
func TestNombresConComillas(t *testing.T) {
	crearRoles(t, "marga_lector")
	gen := idaYVuelta(t, `
CREATE SCHEMA IF NOT EXISTS "Ventas";
CREATE TYPE "EstadoPedido" AS ENUM ('Nuevo', 'Pagado');
CREATE TABLE "Clientes" ("Id" serial PRIMARY KEY, "nombreCompleto" text NOT NULL, "order" int DEFAULT 1, viejo int);
CREATE TABLE "user" (id int CONSTRAINT "PK_user" PRIMARY KEY, "group" text CONSTRAINT "CK_Group" CHECK ("group" <> ''), "un dato" int);
CREATE TABLE "Ventas"."Pedidos" ("Id" int PRIMARY KEY, "ClienteId" int, "Estado" "EstadoPedido" DEFAULT 'Nuevo',
  CONSTRAINT "FK_Pedidos_Clientes" FOREIGN KEY ("ClienteId") REFERENCES "Clientes" ("Id") ON DELETE CASCADE);
CREATE UNIQUE INDEX "IX_Clientes_Nombre" ON "Clientes" ("nombreCompleto");
CREATE INDEX "IX_Pedidos" ON "Ventas"."Pedidos" ("ClienteId");
CREATE VIEW "VClientes" AS SELECT "Id", "nombreCompleto" FROM "Clientes";
CREATE VIEW "VDoble" AS SELECT * FROM "VClientes";
CREATE FUNCTION "MiFuncion"("X" int) RETURNS int LANGUAGE sql AS 'SELECT 1';
CREATE FUNCTION "Tocar"() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER "TR_Clientes" BEFORE UPDATE OF "nombreCompleto" ON "Clientes" FOR EACH ROW EXECUTE FUNCTION "Tocar"();
GRANT SELECT ("order"), UPDATE ("nombreCompleto") ON "Clientes" TO marga_lector;
COMMENT ON COLUMN "Clientes"."order" IS 'orden';`, `
DROP VIEW "VDoble"; DROP VIEW "VClientes"; DROP TRIGGER "TR_Clientes" ON "Clientes";
ALTER TABLE "Clientes" ALTER COLUMN "nombreCompleto" TYPE varchar(90), DROP COLUMN viejo, ADD COLUMN "fechaAlta" date, ALTER COLUMN "order" SET NOT NULL;
CREATE VIEW "VClientes" AS SELECT "Id", "nombreCompleto" FROM "Clientes";
CREATE VIEW "VDoble" AS SELECT * FROM "VClientes";
CREATE TRIGGER "TR_Clientes" BEFORE UPDATE OF "nombreCompleto" ON "Clientes" FOR EACH ROW EXECUTE FUNCTION "Tocar"();
ALTER TABLE "Clientes" DISABLE TRIGGER "TR_Clientes";
DROP INDEX "Ventas"."IX_Pedidos";
ALTER TABLE "Ventas"."Pedidos" ALTER COLUMN "Estado" DROP DEFAULT;
ALTER TYPE "EstadoPedido" RENAME TO x; CREATE TYPE "EstadoPedido" AS ENUM ('Pagado', 'Nuevo');
ALTER TABLE "Ventas"."Pedidos" ALTER COLUMN "Estado" TYPE "EstadoPedido" USING "Estado"::text::"EstadoPedido", ALTER COLUMN "Estado" SET DEFAULT 'Nuevo'; DROP TYPE x;
ALTER TABLE "user" DROP CONSTRAINT "CK_Group", ALTER COLUMN "un dato" SET DEFAULT 3, DROP CONSTRAINT "PK_user", ADD PRIMARY KEY (id, "un dato");
DROP FUNCTION "MiFuncion"(int);
CREATE TABLE "Clientes2" ("Id" int UNIQUE);`)
	if !strings.Contains(gen.Up, `"fechaAlta" date`) {
		t.Errorf("faltan comillas:\n%s", gen.Up)
	}
	// Los nombres sencillos siguen sin comillas.
	if strings.Contains(gen.Up, `"viejo"`) || strings.Contains(gen.Up, `"marga_lector"`) {
		t.Errorf("comillas de más:\n%s", gen.Up)
	}
}
