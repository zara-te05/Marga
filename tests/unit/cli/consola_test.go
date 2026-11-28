package cli_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/controladores/cli"
)

func TestAutocompletadoSQL(t *testing.T) {
	nombres := []string{"cliente_id", "clientes", "nombre"}
	if got := cli.Completar("cli", nombres); strings.Join(got, ",") != "cliente_id,clientes" {
		t.Fatalf("cli → %v", got)
	}
	if got := cli.Completar("sel", nombres); len(got) != 1 || got[0] != "select" {
		t.Fatalf("en minúsculas, la palabra clave también: %v", got)
	}
	if got := cli.Completar("SEL", nombres); len(got) != 1 || got[0] != "SELECT" {
		t.Fatalf("SEL → %v", got)
	}
	if p := cli.PrefijoComun([]string{"cliente_id", "clientes"}); p != "cliente" {
		t.Fatalf("prefijo común: %q", p)
	}
	h := cli.AgregarHistorial(nil, "select 1;")
	h = cli.AgregarHistorial(h, "select 1;")
	if len(h) != 1 {
		t.Fatalf("no se repiten seguidas: %v", h)
	}
	for _, s := range []string{"select 1;", `\d`, "salir"} {
		if !cli.Completo(s) {
			t.Errorf("%q debía estar completa", s)
		}
	}
	if cli.Completo("select 1") {
		t.Error("sin ; no se ejecuta")
	}
}

// En SQL Server: una línea GO ejecuta, y un ; dentro de un BEGIN … END sin cerrar no.
func TestConsolaSQLServer(t *testing.T) {
	for s, quiero := range map[string]bool{
		"CREATE PROCEDURE p AS\nBEGIN\n  SELECT 1;":          false,
		"CREATE PROCEDURE p AS\nBEGIN\n  SELECT 1;\nEND;":    true,
		"CREATE PROCEDURE p AS\nBEGIN\n  SELECT 1;\nEND\ngo": true,
		"BEGIN TRAN;": true,
		"SELECT CASE WHEN x = 1 THEN 'BEGIN' ELSE 'b' END FROM t;":          true,
		"CREATE TRIGGER t ON x AFTER INSERT AS\nBEGIN -- END\n  SET a = 1;": false,
		"SELECT 1\nGO 2":     true,
		"SELECT 1\nGOTO fin": false,
	} {
		if got := cli.Completo(s); got != quiero {
			t.Errorf("Completo(%q) = %v, quería %v", s, got, quiero)
		}
	}
}
