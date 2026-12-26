package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/tests/apoyo/clitest"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// sesion habla con la API como una persona, para hacer lo que en la web son clics.
type sesion struct {
	t          *testing.T
	url, token string
}

func (s *sesion) pedir(metodo, ruta string, body, out any) {
	s.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(metodo, s.url+"/api"+ruta, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		s.t.Fatalf("%s %s: %s", metodo, ruta, res.Status)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			s.t.Fatal(err)
		}
	}
}

func entrar(t *testing.T, url, ruta, nombre, email string) *sesion {
	t.Helper()
	s := &sesion{t: t, url: url}
	datos := map[string]string{"email": email, "password": "clave-segura-1"}
	if nombre != "" {
		datos["nombre"] = nombre
	}
	var r struct{ Token string }
	s.pedir("POST", ruta, datos, &r)
	s.token = r.Token
	return s
}

// En un entorno protegido, `marga up` aplica un objeto de sql/ solo cuando otra persona
// aprobó justo esa versión.
func TestRepetiblesEnEntornoProtegido(t *testing.T) {
	servidor := servidorDePrueba(t)
	prod := pruebabd.Nueva(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("MARGA_SERVIDOR", "")
	dir := t.TempDir()
	t.Chdir(dir)
	clitest.DebeCorrer(t, "login", "--servidor", servidor, "--email", "ana@ejemplo.com", "--password", "clave-segura-1")
	clitest.DebeCorrer(t, "init", "--servidor", servidor, "--crear", "Tienda")
	clitest.DebeCorrer(t, "env", "add", "prod", prod)
	clitest.EscribirMigracion(t, dir, "0001_crear_clientes", "CREATE TABLE clientes (id serial PRIMARY KEY, nombre text);\n", "DROP TABLE clientes;\n")
	clitest.DebeCorrer(t, "up", "--env", "prod", "--si")
	clitest.DebeCorrer(t, "push")

	ana := entrar(t, servidor, "/auth/login", "", "ana@ejemplo.com")
	beto := entrar(t, servidor, "/auth/register", "Beto", "beto@ejemplo.com")
	var repos []struct{ ID int64 }
	ana.pedir("GET", "/repos", nil, &repos)
	base := fmt.Sprintf("/repos/%d", repos[0].ID)
	ana.pedir("POST", base+"/colaboradores", map[string]string{"email": "beto@ejemplo.com", "permiso": "escritura"}, nil)
	ana.pedir("PATCH", base+"/entornos/prod", map[string]bool{"requiere_aprobacion": true}, nil)
	aprobar := func() {
		t.Helper()
		var rs []struct {
			ID           int64
			Aprobaciones int
		}
		beto.pedir("GET", base+"/repetibles?rama=main", nil, &rs)
		for _, r := range rs {
			beto.pedir("POST", fmt.Sprintf("%s/repetibles/%d/revisiones", base, r.ID), map[string]string{"estado": "aprobado"}, nil)
		}
	}
	escribir := func(sql string) {
		t.Helper()
		ruta := filepath.Join(dir, "sql", "vistas", "nombres.sql")
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ruta, []byte(sql), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	escribir("CREATE OR REPLACE VIEW nombres AS SELECT nombre FROM clientes;\n")
	clitest.DebeFallar(t, "súbelo con marga push", "up", "--env", "prod", "--si")
	// push lo envía aunque no haya migraciones nuevas, una sola vez.
	if out := stripANSI(clitest.DebeCorrer(t, "push")); !strings.Contains(out, "sql/vistas/nombres.sql") {
		t.Fatalf("push no envió el repetible:\n%s", out)
	}
	if out := clitest.DebeCorrer(t, "push"); !strings.Contains(out, "Nada que enviar") {
		t.Fatalf("segundo push:\n%s", out)
	}
	clitest.DebeFallar(t, "falta que alguien lo apruebe", "up", "--env", "prod", "--si")
	if clitest.ExisteTabla(t, prod, "nombres") {
		t.Fatal("se aplicó sin aprobación")
	}
	aprobar()
	clitest.DebeCorrer(t, "up", "--env", "prod", "--si")
	if !clitest.ExisteTabla(t, prod, "nombres") {
		t.Fatal("no se aplicó con aprobación")
	}

	// Editarlo pide otra aprobación, aunque se envíe junto a una migración nueva.
	escribir("CREATE OR REPLACE VIEW nombres AS SELECT nombre, id FROM clientes;\n")
	clitest.DebeFallar(t, "súbelo con marga push", "up", "--env", "prod", "--si")
	clitest.DebeCorrer(t, "push")
	clitest.DebeFallar(t, "falta que alguien lo apruebe", "up", "--env", "prod", "--si")
	aprobar()
	clitest.DebeCorrer(t, "up", "--env", "prod", "--si")
	if out := clitest.DebeCorrer(t, "up", "--env", "prod", "--si"); !strings.Contains(out, "ya está al día") {
		t.Fatalf("up final:\n%s", out)
	}
}

// Un servidor anterior no conoce los repetibles: push avisa y sigue, y un entorno
// protegido no los aplica.
func TestRepetiblesConServidorAnterior(t *testing.T) {
	destino, _ := url.Parse(servidorDePrueba(t))
	proxy := httputil.NewSingleHostReverseProxy(destino)
	viejo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repetibles") {
			r.URL.Path = "/api/no-existe"
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(viejo.Close)
	prod := pruebabd.Nueva(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("MARGA_SERVIDOR", "")
	dir := t.TempDir()
	t.Chdir(dir)
	clitest.DebeCorrer(t, "login", "--servidor", viejo.URL, "--email", "ana@ejemplo.com", "--password", "clave-segura-1")
	clitest.DebeCorrer(t, "init", "--servidor", viejo.URL, "--crear", "Tienda")
	clitest.DebeCorrer(t, "env", "add", "prod", prod)
	clitest.DebeCorrer(t, "status", "--env", "prod")
	ana := entrar(t, viejo.URL, "/auth/login", "", "ana@ejemplo.com")
	var repos []struct{ ID int64 }
	ana.pedir("GET", "/repos", nil, &repos)
	ana.pedir("PATCH", fmt.Sprintf("/repos/%d/entornos/prod", repos[0].ID), map[string]bool{"requiere_aprobacion": true}, nil)
	if err := os.MkdirAll(filepath.Join(dir, "sql"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sql", "uno.sql"), []byte("CREATE OR REPLACE VIEW uno AS SELECT 1 AS n;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := clitest.DebeCorrer(t, "push"); !strings.Contains(out, "actualiza marga-server") {
		t.Fatalf("push:\n%s", out)
	}
	if out := clitest.DebeCorrer(t, "up", "--env", "prod", "--si"); !strings.Contains(out, "no se aplican aquí") {
		t.Fatalf("up:\n%s", out)
	}
	if clitest.ExisteTabla(t, prod, "uno") {
		t.Fatal("se aplicó sin que nadie pudiera revisarlo")
	}
}
