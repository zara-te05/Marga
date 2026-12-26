package cli_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/datos/ramabd"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Un esquema con lo que complica una copia: llaves circulares, columnas generadas,
// identidad, vistas encadenadas, una función y un trigger que cambiaría los datos.
type casoRamas struct {
	nombre string
	nueva  func(testing.TB) string
	up     string
	datos  string
}

var casosRamas = []casoRamas{
	{
		nombre: "postgresql", nueva: pruebabd.Nueva,
		up:    "CREATE TABLE clientes (id serial PRIMARY KEY, nombre text NOT NULL, mejor int);\nCREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;\n",
		datos: "INSERT INTO clientes (nombre) VALUES ('Ana'), ('Beto');",
	},
	{
		nombre: "mysql", nueva: pruebabd.NuevaMySQL,
		up: `CREATE TABLE a_pedidos (id INT AUTO_INCREMENT PRIMARY KEY, cliente_id INT NOT NULL, total DECIMAL(10,2) NOT NULL,
  iva DECIMAL(10,2) GENERATED ALWAYS AS (total * 0.16) STORED, visto TIMESTAMP NULL, CHECK (total >= 0));
CREATE TABLE clientes (id INT AUTO_INCREMENT PRIMARY KEY, nombre VARCHAR(100) CHARACTER SET latin1 NOT NULL, ultimo INT NULL,
  CONSTRAINT fk_ultimo FOREIGN KEY (ultimo) REFERENCES a_pedidos (id));
ALTER TABLE a_pedidos ADD CONSTRAINT fk_cliente FOREIGN KEY (cliente_id) REFERENCES clientes (id);
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
CREATE VIEW a_vista AS SELECT nombre FROM v_clientes;
CREATE FUNCTION doble(x INT) RETURNS INT DETERMINISTIC RETURN x * 2;
CREATE TRIGGER t_cli BEFORE INSERT ON clientes FOR EACH ROW SET NEW.nombre = CONCAT(NEW.nombre, '!');
`,
		datos: `INSERT INTO clientes (nombre) VALUES ('Ana'), ('Beto'); INSERT INTO a_pedidos (cliente_id, total) VALUES (1, 100);
UPDATE clientes SET ultimo = 1 WHERE id = 1; DELETE FROM clientes WHERE id = 2;
SET SESSION sql_mode = 'NO_AUTO_VALUE_ON_ZERO'; INSERT INTO clientes (id, nombre) VALUES (0, 'Cero');`,
	},
	{
		nombre: "sqlserver", nueva: pruebabd.NuevaSQLServer,
		up: `CREATE TABLE clientes (id int IDENTITY PRIMARY KEY, nombre nvarchar(100) NOT NULL, mayus AS (upper(nombre)));
GO
CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes;
GO
CREATE TRIGGER t_cli ON clientes AFTER INSERT AS UPDATE c SET nombre = c.nombre + N'!' FROM clientes c JOIN inserted i ON i.id = c.id;
`,
		datos: "INSERT INTO clientes (nombre) VALUES (N'Ana'), (N'Beto');",
	},
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=Ana", "-c", "user.email=ana@ejemplo.com", "-c", "init.defaultBranch=main"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func leerEsquema(t *testing.T, nombreMotor, url string) esquema.Esquema {
	t.Helper()
	ctx := context.Background()
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: nombreMotor})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	e, err := m.EsquemaReal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestBasePorRamaEnLosTresMotores(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git no está instalado")
	}
	for _, caso := range casosRamas {
		t.Run(caso.nombre, func(t *testing.T) {
			ctx := context.Background()
			dev := caso.nueva(t)
			mt, _ := motor.De(caso.nombre)
			mot := mt.(motor.ConRamas)
			base, err := mot.BaseDeCadena(dev)
			if err != nil {
				t.Fatal(err)
			}
			srv, err := mot.Servidor(ctx, dev)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				for _, r := range []string{"feature/a", "feature/b", "feature/vacia"} {
					_ = srv.Borrar(ctx, ramabd.Nombre(base, r), base, true)
				}
				srv.Close()
			})
			urlDe := func(r string) string { u, _ := mot.ConBase(dev, ramabd.Nombre(base, r)); return u }

			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			dir := t.TempDir()
			t.Chdir(dir)
			git(t, dir, "init", "-q")
			clitest.DebeCorrer(t, "init")
			clitest.DebeCorrer(t, "env", "add", "dev", dev)
			clitest.EscribirMigracion(t, dir, "0001_inicio", caso.up, "SELECT 1;\n")
			clitest.DebeCorrer(t, "up", "--env", "dev")
			ejecutarEn(t, caso.nombre, dev, caso.datos)
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-q", "-m", "inicio")
			filas := func(url string) string {
				return strings.Join(consultarTexto(t, caso.nombre, url, "SELECT id, nombre FROM clientes ORDER BY id"), " | ")
			}
			originales := filas(dev)

			// Rama nueva: copia de main, con sus datos tal cual (sin disparar el trigger).
			git(t, dir, "checkout", "-q", "-b", "feature/a")
			out := clitest.DebeCorrer(t, "up", "--env", "dev")
			if !strings.Contains(out, "copia de "+base) {
				t.Fatalf("up en la rama nueva:\n%s", out)
			}
			if d := esquema.Comparar(leerEsquema(t, caso.nombre, dev), leerEsquema(t, caso.nombre, urlDe("feature/a"))); len(d) != 0 {
				t.Fatalf("la copia no tiene el mismo esquema: %v", d)
			}
			if f := filas(urlDe("feature/a")); f != originales || !strings.Contains(f, "Ana") {
				t.Fatalf("datos de la copia:\n%s\nquería:\n%s", f, originales)
			}
			if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "Sin drift") {
				t.Errorf("la copia no debe tener drift:\n%s", out)
			}
			if m, _ := srv.Marca(ctx, ramabd.Nombre(base, "feature/a")); m != "feature/a" {
				t.Fatalf("marca = %q", m)
			}
			if out := clitest.DebeCorrer(t, "url"); strings.TrimSpace(out) != urlDe("feature/a") {
				t.Fatalf("marga url:\n%s", out)
			}

			// Aislamiento, y una rama que sale de otra rama.
			ejecutarEn(t, caso.nombre, urlDe("feature/a"), "CREATE TABLE facturas (id INT PRIMARY KEY);")
			clitest.DebeCorrer(t, "commit", "--env", "dev", "crear facturas")
			if leerEsquema(t, caso.nombre, dev).Buscar("facturas") != nil {
				t.Fatal("la tabla de la rama apareció en la base de main")
			}
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-q", "-m", "facturas")
			git(t, dir, "checkout", "-q", "-b", "feature/b")
			clitest.DebeCorrer(t, "up", "--env", "dev")
			if leerEsquema(t, caso.nombre, urlDe("feature/b")).Buscar("facturas") == nil {
				t.Fatal("la rama que sale de feature/a debía copiar su base")
			}
			if m, _ := srv.Marca(ctx, ramabd.Nombre(base, "feature/b")); m != "feature/b" {
				t.Fatalf("la copia de una rama debe llevar su propia marca: %q", m)
			}

			// Vacía: solo las migraciones, sin datos.
			git(t, dir, "checkout", "-q", "-b", "feature/vacia")
			clitest.DebeCorrer(t, "up", "--env", "dev", "--vacia")
			if f := filas(urlDe("feature/vacia")); f != "" {
				t.Fatalf("la base vacía tiene datos: %s", f)
			}

			git(t, dir, "checkout", "-q", "main")
			if out := clitest.DebeCorrer(t, "ramas"); !strings.Contains(out, ramabd.Nombre(base, "feature/a")) || !strings.Contains(out, "principal") {
				t.Fatalf("marga ramas:\n%s", out)
			}
			// Nunca se borra una base sin la marca de Marga, ni con forzar.
			if err := srv.Borrar(ctx, base, "otra", true); err == nil {
				t.Fatal("borró una base sin marca")
			}
			clitest.DebeCorrer(t, "ramas", "borrar", "feature/a")
			git(t, dir, "branch", "-q", "-D", "feature/b", "feature/vacia")
			clitest.DebeCorrer(t, "ramas", "limpiar")
			for _, r := range []string{"feature/a", "feature/b", "feature/vacia"} {
				if ok, _ := srv.Existe(ctx, ramabd.Nombre(base, r)); ok {
					t.Errorf("la base de %s debía borrarse", r)
				}
			}
			if ok, _ := srv.Existe(ctx, base); !ok {
				t.Fatal("se borró la base principal")
			}
			if _, err := os.Stat(filepath.Join(dir, "migrations", "0001_inicio.up.sql")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func consultarTexto(t *testing.T, nombreMotor, url, q string) []string {
	t.Helper()
	ctx := context.Background()
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: nombreMotor})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	rows, err := m.DB().QueryContext(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		out = append(out, a+"="+b)
	}
	return out
}
