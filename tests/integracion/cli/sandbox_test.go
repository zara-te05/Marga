package cli_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// El sandbox (base virtual y desechable) debe funcionar igual en los tres motores.
type casoSandbox struct {
	nombre, motor string
	nueva         func(testing.TB) string
	up1, down1    string // crea la tabla clientes
	up2, down2    string // le agrega una columna
}

var casosSandbox = []casoSandbox{
	{
		nombre: "postgresql", motor: "postgresql", nueva: pruebabd.Nueva,
		up1: "CREATE TABLE clientes (id SERIAL PRIMARY KEY, nombre TEXT NOT NULL);\n", down1: "DROP TABLE clientes;\n",
		up2: "ALTER TABLE clientes ADD COLUMN telefono TEXT;\n", down2: "ALTER TABLE clientes DROP COLUMN telefono;\n",
	},
	{
		nombre: "mysql", motor: "mysql", nueva: pruebabd.NuevaMySQL,
		up1: "CREATE TABLE clientes (id INT AUTO_INCREMENT PRIMARY KEY, nombre VARCHAR(100) NOT NULL);\n", down1: "DROP TABLE clientes;\n",
		up2: "ALTER TABLE clientes ADD COLUMN telefono VARCHAR(20) NULL;\n", down2: "ALTER TABLE clientes DROP COLUMN telefono;\n",
	},
	{
		nombre: "sqlserver", motor: "sqlserver", nueva: pruebabd.NuevaSQLServer,
		up1: "CREATE TABLE clientes (id INT IDENTITY(1,1) PRIMARY KEY, nombre NVARCHAR(100) NOT NULL);\n", down1: "DROP TABLE clientes;\n",
		up2: "ALTER TABLE clientes ADD telefono NVARCHAR(20) NULL;\n", down2: "ALTER TABLE clientes DROP COLUMN telefono;\n",
	},
}

func sandboxesEnServidor(t *testing.T, nombreMotor, url string) []string {
	t.Helper()
	mot, err := motor.De(nombreMotor)
	if err != nil {
		t.Fatal(err)
	}
	lim, ok := mot.(motor.ConLimpieza)
	if !ok {
		t.Fatalf("el motor %s no implementa ConLimpieza", nombreMotor)
	}
	bases, err := lim.ListarBases(context.Background(), url, "marga_sbx_")
	if err != nil {
		t.Fatal(err)
	}
	return bases
}

func TestSandboxEnLosTresMotores(t *testing.T) {
	for _, caso := range casosSandbox {
		t.Run(caso.nombre, func(t *testing.T) {
			url := caso.nueva(t)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			t.Setenv("MARGA_VERIFICAR_URL", "")
			dir := t.TempDir()
			t.Chdir(dir)
			antes := len(sandboxesEnServidor(t, caso.motor, url))

			clitest.DebeCorrer(t, "init")
			clitest.DebeCorrer(t, "env", "add", "dev", url)
			clitest.EscribirMigracion(t, dir, "0001_clientes", caso.up1, caso.down1)
			clitest.DebeCorrer(t, "up", "--env", "dev")

			// 0002 queda pendiente en dev: justo lo que se quiere probar antes de aplicarla.
			clitest.EscribirMigracion(t, dir, "0002_telefono", caso.up2, caso.down2)

			out := clitest.DebeCorrer(t, "sandbox", "crear", "--env", "dev")
			if !strings.Contains(out, "Sandbox listo") {
				t.Fatalf("sandbox crear:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(dir, ".marga", "sandbox.json")); err != nil {
				t.Fatal("no guardó el estado del sandbox")
			}
			if n := len(sandboxesEnServidor(t, caso.motor, url)); n != antes+1 {
				t.Fatalf("el servidor debería tener 1 sandbox más: antes %d, ahora %d", antes, n)
			}
			if out := clitest.DebeCorrer(t, "env", "ls"); !strings.Contains(out, "sandbox") {
				t.Errorf("env ls debía mostrar el entorno sandbox:\n%s", out)
			}
			if out := clitest.DebeCorrer(t, "sandbox"); !strings.Contains(out, "marga_sbx_") {
				t.Errorf("sandbox (estado):\n%s", out)
			}
			// Sin --env, marga sigue usando dev aunque exista el sandbox.
			clitest.DebeCorrer(t, "status")
			if out := clitest.DebeCorrer(t, "status", "--env", "sandbox"); !strings.Contains(out, "0001_clientes") {
				t.Errorf("el sandbox debía traer la 0001:\n%s", out)
			}
			// Un segundo sandbox no se permite mientras hay uno activo.
			clitest.DebeFallar(t, "ya hay un sandbox activo", "sandbox", "crear", "--env", "dev")

			// probar: aplica lo pendiente, revierte, vuelve a aplicar; y no toca dev.
			out = clitest.DebeCorrer(t, "sandbox", "probar")
			for _, quiero := range []string{"0002_telefono", "Todo bien"} {
				if !strings.Contains(out, quiero) {
					t.Errorf("sandbox probar: falta %q en:\n%s", quiero, out)
				}
			}
			if out := clitest.DebeCorrer(t, "status", "--env", "dev"); strings.Contains(out, "0 pendientes") {
				t.Errorf("dev no debía cambiar antes de aceptar:\n%s", out)
			}

			// aceptar: aplica en dev y destruye el sandbox.
			out = clitest.DebeCorrer(t, "sandbox", "aceptar")
			if !strings.Contains(out, "destruido") {
				t.Errorf("sandbox aceptar:\n%s", out)
			}
			if out := clitest.DebeCorrer(t, "status", "--env", "dev"); !strings.Contains(out, "0 pendientes") {
				t.Errorf("tras aceptar, dev debía tener la 0002 aplicada:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(dir, ".marga", "sandbox.json")); err == nil {
				t.Error("aceptar debía borrar el estado del sandbox")
			}
			if n := len(sandboxesEnServidor(t, caso.motor, url)); n != antes {
				t.Errorf("la base virtual debía borrarse: antes %d, ahora %d", antes, n)
			}
			if out := clitest.DebeCorrer(t, "env", "ls"); strings.Contains(out, "sandbox") {
				t.Errorf("el entorno sandbox debía desaparecer:\n%s", out)
			}

			// Un DOWN que no deshace lo que hizo el UP: probar y aceptar fallan,
			// el sandbox sigue ahí, y descartar lo destruye.
			clitest.DebeCorrer(t, "sandbox", "crear", "--env", "dev")
			clitest.EscribirMigracion(t, dir, "0003_mala", "CREATE TABLE notas (id INT PRIMARY KEY);\n", "SELECT 1;\n")
			clitest.DebeFallar(t, "los DOWN no deshacen todo", "sandbox", "probar")
			clitest.DebeFallar(t, "no pasó las pruebas", "sandbox", "aceptar")
			if out := clitest.DebeCorrer(t, "sandbox"); !strings.Contains(out, "marga_sbx_") {
				t.Errorf("tras un aceptar fallido el sandbox debía seguir ahí:\n%s", out)
			}
			if out := clitest.DebeCorrer(t, "status", "--env", "dev"); !strings.Contains(out, "0003_mala") {
				t.Errorf("la 0003 debía seguir como pendiente en dev:\n%s", out)
			}
			out = clitest.DebeCorrer(t, "sandbox", "descartar", "--borrar-migraciones")
			if !strings.Contains(out, "destruido") || !strings.Contains(out, "0003_mala") {
				t.Errorf("sandbox descartar:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(dir, "migrations", "0003_mala.up.sql")); err == nil {
				t.Error("--borrar-migraciones debía borrar la 0003")
			}
			if _, err := os.Stat(filepath.Join(dir, "migrations", "0002_telefono.up.sql")); err != nil {
				t.Error("la 0002 (anterior al sandbox) no debía borrarse")
			}
			if n := len(sandboxesEnServidor(t, caso.motor, url)); n != antes {
				t.Errorf("tras descartar no debían quedar sandboxes: antes %d, ahora %d", antes, n)
			}
			// Sin sandbox, los comandos lo dicen con su siguiente paso.
			clitest.DebeFallar(t, "marga sandbox crear", "sandbox", "probar")
		})
	}
}

func ejecutarEn(t *testing.T, nombreMotor, url, q string) {
	t.Helper()
	ctx := context.Background()
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: nombreMotor})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Motor().Ejecutar(ctx, m.DB(), q); err != nil {
		t.Fatal(err)
	}
}

// El flujo principal: cambiar la base virtual a mano, marga commit --env sandbox y aceptar.
// Lo que no se convirtió en migración, y los cambios a mano en dev, detienen el aceptar.
func TestSandboxConCommit(t *testing.T) {
	for _, caso := range casosSandbox {
		t.Run(caso.nombre, func(t *testing.T) {
			url := caso.nueva(t)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			dir := t.TempDir()
			t.Chdir(dir)
			clitest.DebeCorrer(t, "init")
			clitest.DebeCorrer(t, "env", "add", "dev", url)
			clitest.EscribirMigracion(t, dir, "0001_clientes", caso.up1, caso.down1)
			clitest.DebeCorrer(t, "up", "--env", "dev")
			clitest.DebeCorrer(t, "sandbox", "crear", "--env", "dev")
			p, err := proyecto.Buscar(dir)
			if err != nil {
				t.Fatal(err)
			}
			s, err := p.Sandbox()
			if err != nil || s == nil {
				t.Fatal("no hay sandbox", err)
			}
			t.Cleanup(func() { _, _ = clitest.Correr(t, "sandbox", "descartar") })

			ejecutarEn(t, caso.motor, s.URL, caso.up2)
			clitest.DebeFallar(t, "no están en ninguna migración", "sandbox", "aceptar")
			clitest.DebeCorrer(t, "commit", "--env", "sandbox", "agregar telefono")
			if out := clitest.DebeCorrer(t, "sandbox", "probar"); !strings.Contains(out, "Todo bien") {
				t.Errorf("probar:\n%s", out)
			}

			ejecutarEn(t, caso.motor, url, "CREATE TABLE a_mano (id INT PRIMARY KEY);")
			clitest.DebeFallar(t, "marga drift --aceptar", "sandbox", "aceptar")
			if s, _ := p.Sandbox(); s == nil {
				t.Fatal("con drift en dev el sandbox debía seguir ahí")
			}
			clitest.DebeCorrer(t, "drift", "--aceptar", "--env", "dev")
			clitest.DebeCorrer(t, "sandbox", "aceptar")
			if out := clitest.DebeCorrer(t, "status", "--env", "dev"); !strings.Contains(out, "0002_agregar_telefono") || !strings.Contains(out, "0 pendientes") {
				t.Errorf("status de dev:\n%s", out)
			}
			if out := clitest.DebeCorrer(t, "drift", "--env", "dev"); !strings.Contains(out, "Sin drift") {
				t.Errorf("drift de dev:\n%s", out)
			}
		})
	}
}
