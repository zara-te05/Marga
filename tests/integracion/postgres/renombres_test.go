package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/motor/postgres"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Quitar valores de un ENUM que se usa en todas partes: DEFAULT, CHECK, índice parcial,
// arreglo, vista, función y trigger. Los datos se conservan; y si una fila usa el valor, falla.
func TestQuitarValorDeEnum(t *testing.T) {
	ctx := context.Background()
	cuerpo := func(valores string) string {
		return `
CREATE TYPE estado AS ENUM (` + valores + `);
CREATE TABLE pedidos (
  id serial PRIMARY KEY,
  estado estado NOT NULL DEFAULT 'nuevo',
  historial estado[] DEFAULT '{}',
  nota text,
  CONSTRAINT nota_ck CHECK (estado <> 'pagado' OR nota IS NOT NULL)
);
CREATE INDEX pedidos_nuevos ON pedidos (id) WHERE estado = 'nuevo';
CREATE INDEX pedidos_estado ON pedidos (estado);
CREATE VIEW v_nuevos AS SELECT id, estado FROM pedidos WHERE estado = 'nuevo';
CREATE FUNCTION contar(e estado) RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM pedidos WHERE estado = e $$;
CREATE FUNCTION nada() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER t_estado BEFORE UPDATE OF estado ON pedidos FOR EACH ROW WHEN (NEW.estado = 'pagado') EXECUTE FUNCTION nada();`
	}
	db, _ := pruebabd.Abrir(t)
	pruebabd.Exec(t, db, cuerpo(`'nuevo', 'viejo', 'pagado'`))
	pruebabd.Exec(t, db, `INSERT INTO pedidos (estado, historial, nota) VALUES ('nuevo', '{nuevo,pagado}', NULL), ('pagado', '{}', 'x')`)
	a, _ := postgres.Leer(ctx, db)
	otra, _ := pruebabd.Abrir(t)
	pruebabd.Exec(t, otra, cuerpo(`'pagado', 'nuevo'`)) // quita uno y además reordena
	b, _ := postgres.Leer(ctx, otra)

	gen := postgres.Generar(a, b)
	pruebabd.Exec(t, db, gen.Up)
	if r, _ := postgres.Leer(ctx, db); len(esquema.Comparar(b, r)) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, esquema.Comparar(b, r))
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM pedidos WHERE estado = 'pagado' OR historial = '{nuevo,pagado}'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("se perdieron datos: %d %v", n, err)
	}
	pruebabd.Exec(t, db, gen.Down)
	if r, _ := postgres.Leer(ctx, db); len(esquema.Comparar(a, r)) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, esquema.Comparar(a, r))
	}

	pruebabd.Exec(t, db, `INSERT INTO pedidos (estado) VALUES ('viejo')`)
	if _, err := db.Exec(gen.Up); err == nil || !strings.Contains(err.Error(), "viejo") {
		t.Fatalf("con filas que usan el valor debía fallar: %v", err)
	}
	if r, _ := postgres.Leer(ctx, db); len(esquema.Comparar(a, r)) != 0 {
		t.Fatal("la migración fallida debía deshacerse completa")
	}
}

// Renombrar tabla, columna y valor de ENUM a la vez, con todo lo que los usa.
func TestRenombres(t *testing.T) {
	ctx := context.Background()
	db, _ := pruebabd.Abrir(t)
	dev, _ := pruebabd.Abrir(t)
	inicial := `
CREATE TYPE estado AS ENUM ('nuevo', 'pagado');
CREATE TABLE clientes (id serial PRIMARY KEY, tel text NOT NULL, estado estado DEFAULT 'nuevo', CONSTRAINT tel_ck CHECK (tel <> 'tel'));
CREATE UNIQUE INDEX tel ON clientes (tel, lower(tel));
CREATE TABLE pedidos (id serial PRIMARY KEY, cliente_tel text, cliente_id int REFERENCES clientes (id));
CREATE INDEX activos ON clientes (id) WHERE estado = 'nuevo';
CREATE VIEW v_tel AS SELECT id, tel FROM clientes;
CREATE FUNCTION nada() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER t_tel BEFORE UPDATE OF tel ON clientes FOR EACH ROW EXECUTE FUNCTION nada();`
	pruebabd.Exec(t, db, inicial+`INSERT INTO clientes (tel) VALUES ('555');`)
	pruebabd.Exec(t, dev, inicial)
	a, _ := postgres.Leer(ctx, dev)
	pruebabd.Exec(t, dev, `
ALTER TABLE clientes RENAME TO personas;
ALTER TABLE personas RENAME COLUMN tel TO telefono;
ALTER TYPE estado RENAME VALUE 'nuevo' TO 'creado';
ALTER TABLE personas ADD COLUMN correo text;`)
	b, _ := postgres.Leer(ctx, dev)

	var rs []esquema.Renombre
	for _, s := range []string{"clientes=personas", "personas.tel=telefono", "tipo:estado.nuevo=creado"} {
		r, err := esquema.LeerRenombre(s, a, b)
		if err != nil {
			t.Fatal(err)
		}
		rs = append(rs, r)
	}
	gen, err := motor.GenerarConRenombres(postgres.Motor{}, a, b, rs)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"DROP TABLE", "DROP COLUMN tel", "DROP INDEX", "DROP CONSTRAINT"} {
		if strings.Contains(gen.Up, s) {
			t.Errorf("un renombre no debe llevar %q:\n%s", s, gen.Up)
		}
	}
	pruebabd.Exec(t, db, gen.Up)
	if r, _ := postgres.Leer(ctx, db); len(esquema.Comparar(b, r)) != 0 {
		t.Fatalf("el UP no llegó a B:\n%s\n%v", gen.Up, esquema.Comparar(b, r))
	}
	var tel string
	if err := db.QueryRow(`SELECT telefono FROM personas WHERE estado = 'creado'`).Scan(&tel); err != nil || tel != "555" {
		t.Fatalf("se perdieron los datos: %q %v", tel, err)
	}
	pruebabd.Exec(t, db, gen.Down)
	if r, _ := postgres.Leer(ctx, db); len(esquema.Comparar(a, r)) != 0 {
		t.Fatalf("el DOWN no regresó a A:\n%s\n%v", gen.Down, esquema.Comparar(a, r))
	}
	if err := db.QueryRow(`SELECT tel FROM clientes`).Scan(&tel); err != nil || tel != "555" {
		t.Fatalf("el DOWN perdió los datos: %q %v", tel, err)
	}
}
