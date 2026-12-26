package proyecto_test

import (
	"testing"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
)

func TestSandboxGuardarLeerYBorrar(t *testing.T) {
	p, err := proyecto.Iniciar(t.TempDir(), proyecto.Config{Motor: "postgresql"})
	if err != nil {
		t.Fatal(err)
	}
	if s, err := p.Sandbox(); err != nil || s != nil {
		t.Fatalf("sin sandbox debía devolver nil: %v %v", s, err)
	}
	in := &proyecto.Sandbox{Origen: "dev", Motor: "mysql", Base: "marga_sbx_ab12", URL: "mysql://u:p@h/marga_sbx_ab12", Aplicadas: []string{"0001"}}
	if err := p.GuardarSandbox(in); err != nil {
		t.Fatal(err)
	}
	s, err := p.Sandbox()
	if err != nil || s == nil || s.Base != in.Base || s.Origen != "dev" || len(s.Aplicadas) != 1 {
		t.Fatalf("no se leyó lo guardado: %+v %v", s, err)
	}
	if err := p.BorrarSandbox(); err != nil {
		t.Fatal(err)
	}
	if s, _ := p.Sandbox(); s != nil {
		t.Error("BorrarSandbox no borró el estado")
	}
	if err := p.BorrarSandbox(); err != nil {
		t.Errorf("borrar dos veces no es un error: %v", err)
	}
}

// Mientras hay un sandbox, "el único entorno" sigue siendo dev: marga up sin --env
// no debe empezar a pedir --env.
func TestEntornoPorDefectoIgnoraElSandbox(t *testing.T) {
	p, err := proyecto.Iniciar(t.TempDir(), proyecto.Config{Motor: "postgresql"})
	if err != nil {
		t.Fatal(err)
	}
	ents := map[string]proyecto.Entorno{}
	ents["dev"] = proyecto.Entorno{URL: "postgres://x/dev"}
	ents[proyecto.NombreSandbox] = proyecto.Entorno{URL: "postgres://x/marga_sbx_1"}
	if err := p.GuardarEntornos(ents); err != nil {
		t.Fatal(err)
	}
	nombre, e, err := p.Entorno("")
	if err != nil || nombre != "dev" || e.URL != "postgres://x/dev" {
		t.Fatalf("sin nombre debía resolver dev: %q %+v %v", nombre, e, err)
	}
	if nombre, _, err := p.Entorno("sandbox"); err != nil || nombre != "sandbox" {
		t.Errorf("pidiéndolo por nombre sí debe resolver el sandbox: %q %v", nombre, err)
	}
}
