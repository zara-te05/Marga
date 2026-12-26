package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// marga commit --renombrar: el dato sobrevive en otra base, de ida y de vuelta.
func TestCommitRenombrar(t *testing.T) {
	renombrar := map[string]string{
		"postgresql": "ALTER TABLE clientes RENAME COLUMN nombre TO nombre_completo;",
		"mysql":      "ALTER TABLE clientes RENAME COLUMN nombre TO nombre_completo;",
		"sqlserver":  "EXEC sp_rename N'clientes.nombre', N'nombre_completo', 'COLUMN';",
	}
	for _, caso := range casosSandbox {
		t.Run(caso.nombre, func(t *testing.T) {
			dev, otra := caso.nueva(t), caso.nueva(t)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			dir := t.TempDir()
			t.Chdir(dir)
			clitest.DebeCorrer(t, "init")
			clitest.DebeCorrer(t, "env", "add", "dev", dev)
			clitest.DebeCorrer(t, "env", "add", "otra", otra)
			clitest.EscribirMigracion(t, dir, "0001_clientes", caso.up1, caso.down1)
			clitest.DebeCorrer(t, "up", "--env", "dev")
			clitest.DebeCorrer(t, "up", "--env", "otra")
			ejecutarEn(t, caso.motor, otra, "INSERT INTO clientes (nombre) VALUES ('Ana');")
			ejecutarEn(t, caso.motor, dev, renombrar[caso.motor])

			// Sin decirlo, Marga avisa y sugiere la opción exacta.
			out := clitest.DebeCorrer(t, "commit", "--env", "dev", "--dry-run", "renombrar")
			if !strings.Contains(out, "clientes.nombre=nombre_completo") {
				t.Errorf("debía sugerir --renombrar:\n%s", out)
			}
			clitest.DebeFallar(t, "no se renombró", "commit", "--env", "dev", "--renombrar", "clientes.id=nombre_completo", "x")
			clitest.DebeCorrer(t, "commit", "--env", "dev", "--renombrar", "clientes.nombre=nombre_completo", "renombrar nombre")
			clitest.DebeCorrer(t, "up", "--env", "otra")
			if out := clitest.DebeCorrer(t, "sql", "--env", "otra", "-c", "SELECT nombre_completo FROM clientes"); !strings.Contains(out, "Ana") {
				t.Errorf("se perdió el dato al renombrar:\n%s", out)
			}
			if out := clitest.DebeCorrer(t, "drift", "--env", "otra"); !strings.Contains(out, "Sin drift") {
				t.Errorf("drift:\n%s", out)
			}
			clitest.DebeCorrer(t, "down", "--env", "otra")
			if out := clitest.DebeCorrer(t, "sql", "--env", "otra", "-c", "SELECT nombre FROM clientes"); !strings.Contains(out, "Ana") {
				t.Errorf("se perdió el dato en el DOWN:\n%s", out)
			}
			clitest.DebeCorrer(t, "verificar", "--env", "dev")
		})
	}
}

// marga commit --concurrente: un índice, fuera de una transacción, de ida y de vuelta.
func TestCommitConcurrente(t *testing.T) {
	dev, otra := pruebabd.Nueva(t), pruebabd.Nueva(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	dir := t.TempDir()
	t.Chdir(dir)
	clitest.DebeCorrer(t, "init")
	clitest.DebeCorrer(t, "env", "add", "dev", dev)
	clitest.DebeCorrer(t, "env", "add", "otra", otra)
	clitest.EscribirMigracion(t, dir, "0001_clientes", casosSandbox[0].up1, casosSandbox[0].down1)
	clitest.DebeCorrer(t, "up", "--env", "dev")
	ejecutarEn(t, "postgresql", dev, "CREATE INDEX cli_nombre ON clientes (nombre); ALTER TABLE clientes ADD COLUMN x int;")
	clitest.DebeFallar(t, "el único cambio", "commit", "--env", "dev", "--concurrente", "indice")
	ejecutarEn(t, "postgresql", dev, "ALTER TABLE clientes DROP COLUMN x;")
	clitest.DebeCorrer(t, "commit", "--env", "dev", "--concurrente", "indice")
	up, _ := os.ReadFile(filepath.Join(dir, "migrations", "0002_indice.up.sql"))
	if !strings.Contains(string(up), "marga:sin-transaccion") || !strings.Contains(string(up), "CREATE INDEX CONCURRENTLY") {
		t.Fatalf("UP:\n%s", up)
	}
	clitest.DebeCorrer(t, "up", "--env", "otra")
	clitest.DebeCorrer(t, "down", "--env", "otra")
	clitest.DebeCorrer(t, "up", "--env", "otra")
	if out := clitest.DebeCorrer(t, "drift", "--env", "otra"); !strings.Contains(out, "Sin drift") {
		t.Errorf("drift:\n%s", out)
	}
}
