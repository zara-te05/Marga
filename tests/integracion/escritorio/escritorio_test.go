package escritorio_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/controladores/escritorio"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

type app struct {
	t     *testing.T
	url   string
	clave string
	raiz  string
}

func abrir(t *testing.T, entornos map[string]proyecto.Entorno) *app {
	t.Helper()
	raiz := t.TempDir()
	p, err := proyecto.Iniciar(raiz, proyecto.Config{Nombre: "Tienda", Motor: "postgresql"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.GuardarEntornos(entornos); err != nil {
		t.Fatal(err)
	}
	s, err := escritorio.Nuevo(escritorio.Opciones{Raiz: raiz, Recientes: filepath.Join(t.TempDir(), "r.json"), Ejecutable: "/no/existe",
		Resolver: func(_ *proyecto.Proyecto, _ string, e proyecto.Entorno) (proyecto.Entorno, string, error) {
			return e, "", nil
		},
		Rama:         func(*proyecto.Proyecto) string { return "main" },
		EsPersonal:   func(_ string, e proyecto.Entorno) bool { return !e.Compartido },
		EsProduccion: func(n string) bool { return n == "prod" },
		Sugerir:      func(error) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &app{t, srv.URL, s.Clave(), raiz}
}

func (a *app) pedir(metodo, ruta string, q url.Values, cuerpo any, quiero int) map[string]any {
	a.t.Helper()
	if q == nil {
		q = url.Values{}
	}
	if !q.Has("proyecto") {
		q.Set("proyecto", a.raiz)
	}
	b, _ := json.Marshal(cuerpo)
	req, _ := http.NewRequest(metodo, a.url+"/api/"+ruta+"?"+q.Encode(), bytes.NewReader(b))
	req.Header.Set("X-Marga-Clave", a.clave)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != quiero {
		a.t.Fatalf("%s %s %v: %d (esperaba %d) %s", metodo, ruta, cuerpo, res.StatusCode, quiero, data)
	}
	var m map[string]any
	_ = json.Unmarshal(data, &m)
	return m
}

func TestSoloEntraQuienTieneLaClave(t *testing.T) {
	a := abrir(t, nil)
	estado := func(cambia func(*http.Request)) int {
		req, _ := http.NewRequest("GET", a.url+"/api/inicio", nil)
		req.Header.Set("X-Marga-Clave", a.clave)
		cambia(req)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Error("no debe abrir CORS")
		}
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") {
			t.Errorf("CSP: %q", csp)
		}
		return res.StatusCode
	}
	if c := estado(func(*http.Request) {}); c != 200 {
		t.Errorf("con clave: %d", c)
	}
	if c := estado(func(r *http.Request) { r.Header.Del("X-Marga-Clave") }); c != 401 {
		t.Errorf("sin clave: %d", c)
	}
	if c := estado(func(r *http.Request) { r.Header.Set("X-Marga-Clave", "otra") }); c != 401 {
		t.Errorf("con otra clave: %d", c)
	}
	if c := estado(func(r *http.Request) { r.Host = "malo.example:7421" }); c != 403 {
		t.Errorf("con otro dominio apuntando a 127.0.0.1: %d", c)
	}
	// Un proyecto que no se abrió en esta sesión no se puede leer.
	a.pedir("GET", "proyecto", url.Values{"proyecto": {t.TempDir()}}, nil, 404)
}

func TestArchivosSoloDeLasCarpetasDeSQL(t *testing.T) {
	a := abrir(t, nil)
	escribir := func(rel, s string) {
		t.Helper()
		f := filepath.Join(a.raiz, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	escribir("migrations/0001_a.up.sql", "SELECT 1;\r\nSELECT 2;\r\n")
	escribir("migrations/nota.txt", "x")
	escribir("fuera.sql", "x")
	secreto := filepath.Join(t.TempDir(), "secreto.sql")
	if err := os.WriteFile(secreto, []byte("clave"), 0o644); err != nil {
		t.Fatal(err)
	}
	de := func(r string) url.Values { return url.Values{"ruta": {r}} }
	malas := []string{"fuera.sql", "migrations/nota.txt", "migrations/../fuera.sql", "../x.sql", secreto, ".marga/entornos.json", "migrations", ""}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(secreto, filepath.Join(a.raiz, "migrations", "enlace.sql")); err != nil {
			t.Fatal(err)
		}
		a.pedir("GET", "archivo", de("migrations/enlace.sql"), nil, 422)
	}
	for _, m := range malas {
		a.pedir("GET", "archivo", de(m), nil, 403)
		a.pedir("PUT", "archivo", de(m), map[string]string{"contenido": "", "version": ""}, 403)
	}

	r := a.pedir("GET", "archivo", de("migrations/0001_a.up.sql"), nil, 200)
	if r["contenido"] != "SELECT 1;\nSELECT 2;\n" {
		t.Fatalf("%q", r["contenido"])
	}
	n := a.pedir("PUT", "archivo", de("migrations/0001_a.up.sql"), map[string]any{"contenido": "SELECT 3;\n", "version": r["version"]}, 200)
	b, _ := os.ReadFile(filepath.Join(a.raiz, "migrations", "0001_a.up.sql"))
	if string(b) != "SELECT 3;\r\n" {
		t.Fatalf("debe conservar CRLF y no dejar restos: %q", b)
	}
	// Con la versión vieja no se pisa lo nuevo; con la que devolvió el guardado, sí se puede seguir.
	a.pedir("PUT", "archivo", de("migrations/0001_a.up.sql"), map[string]any{"contenido": "x", "version": r["version"]}, 409)
	a.pedir("PUT", "archivo", de("migrations/0001_a.up.sql"), map[string]any{"contenido": "y", "version": n["version"]}, 200)
	a.pedir("GET", "archivo", de("migrations/9999_no.up.sql"), nil, 404)
}

func TestConsultas(t *testing.T) {
	dev, prod := pruebabd.Nueva(t), pruebabd.Nueva(t)
	a := abrir(t, map[string]proyecto.Entorno{"dev": {URL: dev, Motor: "postgresql"}, "prod": {URL: prod, Motor: "postgresql", Compartido: true}})
	q := func(entorno, sql string, guardar bool, quiero int) map[string]any {
		t.Helper()
		return a.pedir("POST", "consulta", nil, map[string]any{"entorno": entorno, "sql": sql, "guardar": guardar}, quiero)
	}
	existe := func(entorno string) bool {
		t.Helper()
		r := q(entorno, "SELECT to_regclass('t')::text AS t", false, 200)
		return r["resultados"].([]any)[0].(map[string]any)["filas"].([]any)[0].([]any)[0] != nil
	}
	q("dev", "CREATE TABLE t (n int)", false, 200)
	if existe("dev") {
		t.Fatal("sin guardar debe deshacerse")
	}
	q("dev", "CREATE TABLE t (n int)", true, 200)
	if !existe("dev") {
		t.Fatal("con guardar debe quedarse")
	}
	q("prod", "CREATE TABLE t (n int)", true, 403)
	q("prod", "CREATE TABLE t (n int)", false, 422)
	q("prod", "COMMIT; CREATE TABLE t (n int);", false, 422)
	if existe("prod") {
		t.Fatal("prod es solo de lectura")
	}
	q("nada", "SELECT 1", false, 404)
	if r := q("dev", "SELECT 1;\nSELECT * FROM no_existe;", false, 422); !strings.Contains(r["error"].(string), "línea 2") {
		t.Fatalf("el error debe decir la línea: %v", r)
	}

	// En una base compartida, aplicar y revertir piden confirmar con su nombre.
	c := func(accion, confirmado string, quiero int) {
		t.Helper()
		a.pedir("POST", "comando", nil, map[string]string{"accion": accion, "entorno": "prod", "confirmado": confirmado}, quiero)
	}
	for _, x := range []string{"up", "down", "aceptar-drift"} {
		c(x, "", 428)
		c(x, "dev", 428)
	}
	c("sql", "prod", 400)
	c("--help", "prod", 400)
}
