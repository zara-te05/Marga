// Package escritorio es la parte de `marga desktop` que corre en tu máquina: sirve la app
// (internal/vistas/escritorio) y lee tus proyectos y tus bases.
//
// Lo que cambia algo (up, down, commit…) no se reimplementa: se corre el comando real de la
// CLI, como hace `marga ui`, así que la app y la terminal hacen exactamente lo mismo.
//
// La app puede ejecutar SQL en tus bases, así que solo atiende a quien abrió la ventana:
// escucha en 127.0.0.1 y cada petición lleva una clave que se inventa en cada arranque.
package escritorio

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/sugerencia"
	vista "github.com/zara-te05/Marga/internal/vistas/escritorio"
)

// Opciones: lo que la app necesita de la CLI.
type Opciones struct {
	Version    string
	Ejecutable string // el marga que corre los comandos
	Raiz       string // proyecto de la carpeta desde la que se abrió ("" si no hay)
	Recientes  string // archivo donde se recuerdan los proyectos abiertos ("" no recuerda)

	// Resolver da la base de la rama de git actual, sin crear nada; falta explica por qué no hay.
	Resolver     func(p *proyecto.Proyecto, nombre string, e proyecto.Entorno) (res proyecto.Entorno, falta string, err error)
	Rama         func(p *proyecto.Proyecto) string // la rama en la que se trabaja
	EsPersonal   func(nombre string, e proyecto.Entorno) bool
	EsProduccion func(nombre string) bool
	Sugerir      func(error) string
}

type Servidor struct {
	op    Opciones
	clave string

	mu       sync.Mutex
	abiertos map[string]bool        // proyectos que se pueden usar en esta sesión
	ocupados map[string]*sync.Mutex // un comando a la vez por proyecto
	corren   sync.WaitGroup
}

func Nuevo(op Opciones) (*Servidor, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	s := &Servidor{op: op, clave: base64.RawURLEncoding.EncodeToString(b), abiertos: map[string]bool{}, ocupados: map[string]*sync.Mutex{}}
	if op.Raiz != "" {
		s.recordar(op.Raiz)
	}
	return s, nil
}

// Clave va en la dirección después de # (los navegadores no mandan esa parte a ningún servidor).
func (s *Servidor) Clave() string { return s.clave }

func init() {
	// En Windows, Go toma los tipos del registro, y hay programas que cambian el de .js: con
	// nosniff el navegador no lo ejecutaría.
	_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".woff2", "font/woff2")
}

// Esperar vuelve cuando terminan los comandos que estén corriendo: cerrar la app no debe cortar
// una migración a la mitad.
func (s *Servidor) Esperar() { s.corren.Wait() }

const cabeceraClave = "X-Marga-Clave"

func (s *Servidor) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(ruta string, h func(w http.ResponseWriter, r *http.Request) error) {
		mux.HandleFunc(ruta, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(cabeceraClave)), []byte(s.clave)) != 1 {
				escribir(w, http.StatusUnauthorized, map[string]string{"error": "esta ventana ya no es válida: abre la app otra vez con marga desktop"})
				return
			}
			if err := h(w, r); err != nil {
				s.fallo(w, err)
			}
		})
	}
	api("GET /api/inicio", s.inicio)
	api("GET /api/carpetas", s.carpetas)
	api("POST /api/abrir", s.abrir)
	api("POST /api/crear", s.crear)

	// Todas estas llevan ?proyecto=RUTA, de un proyecto abierto en esta sesión.
	api("GET /api/proyecto", s.con(s.verProyecto))
	api("GET /api/entorno", s.con(s.verEntorno))
	api("GET /api/esquema", s.con(s.verEsquema))
	api("POST /api/consulta", s.con(s.consulta))
	api("POST /api/cambios", s.con(s.cambios))
	api("GET /api/archivo", s.con(s.leerArchivo))
	api("PUT /api/archivo", s.con(s.guardarArchivo))
	api("GET /api/equipo", s.con(s.verEquipo))
	api("GET /api/equipo/proyectos", s.con(s.proyectosDelServidor))
	api("POST /api/comando", s.con(s.comando))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		escribir(w, http.StatusNotFound, map[string]string{"error": "ruta desconocida"})
	})
	mux.Handle("/", http.FileServerFS(vista.FS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; "+
			"font-src 'self'; connect-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		// Una página cualquiera puede apuntar su dominio a 127.0.0.1 para hablar con la app.
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "dirección no permitida", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- respuestas

func escribir(w http.ResponseWriter, estado int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(estado)
	_ = json.NewEncoder(w).Encode(v)
}

func bien(w http.ResponseWriter, v any) error {
	escribir(w, http.StatusOK, v)
	return nil
}

// errEstado es un error con su código HTTP.
type errEstado struct {
	error
	estado int
}

func (e errEstado) Unwrap() error { return e.error }

func (s *Servidor) fallo(w http.ResponseWriter, err error) {
	estado := http.StatusUnprocessableEntity
	var ee errEstado
	if errors.As(err, &ee) {
		estado = ee.estado
	}
	escribir(w, estado, map[string]string{"error": err.Error(), "prueba": s.op.Sugerir(err)})
}

func leer(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errEstado{err, http.StatusBadRequest}
	}
	return nil
}

// ---------------------------------------------------------------- proyectos

func (s *Servidor) con(h func(http.ResponseWriter, *http.Request, *proyecto.Proyecto) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		raiz := r.URL.Query().Get("proyecto")
		s.mu.Lock()
		ok := s.abiertos[raiz]
		s.mu.Unlock()
		if !ok {
			return errEstado{errors.New("ese proyecto no está abierto"), http.StatusNotFound}
		}
		p, err := proyecto.Buscar(raiz)
		if err != nil {
			return err
		}
		return h(w, r, p)
	}
}

func (s *Servidor) leerRecientes() []string {
	var out []string
	if b, err := os.ReadFile(s.op.Recientes); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return slices.DeleteFunc(out, func(r string) bool { return !esProyecto(r) })
}

// recordar abre el proyecto en esta sesión y lo pone primero en los recientes.
func (s *Servidor) recordar(raiz string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.abiertos[raiz] = true
	if s.op.Recientes == "" {
		return
	}
	rs := append([]string{raiz}, slices.DeleteFunc(s.leerRecientes(), func(r string) bool { return r == raiz })...)
	b, _ := json.MarshalIndent(rs[:min(len(rs), 12)], "", "  ")
	if os.MkdirAll(filepath.Dir(s.op.Recientes), 0o700) == nil {
		_ = os.WriteFile(s.op.Recientes, b, 0o600)
	}
}

func esProyecto(carpeta string) bool {
	_, err := os.Stat(filepath.Join(carpeta, proyecto.Dir, "config.json"))
	return err == nil
}

func nombreDe(p *proyecto.Proyecto) string {
	if p.Config.Nombre != "" {
		return p.Config.Nombre
	}
	return filepath.Base(p.Raiz)
}

func (s *Servidor) inicio(w http.ResponseWriter, _ *http.Request) error {
	type reciente struct {
		Nombre string `json:"nombre"`
		Ruta   string `json:"ruta"`
		Motor  string `json:"motor"`
	}
	rs := []reciente{}
	for _, r := range s.leerRecientes() {
		if p, err := proyecto.Buscar(r); err == nil {
			rs = append(rs, reciente{nombreDe(p), r, p.Config.Motor})
		}
	}
	return bien(w, map[string]any{"version": s.op.Version, "proyecto": s.op.Raiz, "recientes": rs})
}

// carpetas lista las subcarpetas de una ruta, para elegir un proyecto sin escribirla.
func (s *Servidor) carpetas(w http.ResponseWriter, r *http.Request) error {
	ruta := strings.TrimSpace(r.URL.Query().Get("ruta"))
	if ruta == "" {
		var err error
		if ruta, err = os.UserHomeDir(); err != nil {
			return err
		}
	}
	ruta, err := filepath.Abs(ruta)
	if err != nil {
		return err
	}
	es, err := os.ReadDir(ruta)
	if err != nil {
		return sugerencia.Nuevo("no se pudo abrir "+ruta, "revisa que exista y que sea una carpeta")
	}
	type carpeta struct {
		Nombre   string `json:"nombre"`
		Ruta     string `json:"ruta"`
		Proyecto bool   `json:"proyecto"`
	}
	cs := []carpeta{}
	for _, e := range es {
		hija := filepath.Join(ruta, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if st, err := os.Stat(hija); err != nil || !st.IsDir() { // Stat: sigue los enlaces a carpetas
			continue
		}
		cs = append(cs, carpeta{e.Name(), hija, esProyecto(hija)})
	}
	padre := filepath.Dir(ruta)
	if padre == ruta {
		padre = ""
	}
	return bien(w, map[string]any{"ruta": ruta, "padre": padre, "proyecto": esProyecto(ruta), "carpetas": cs})
}

func (s *Servidor) abrir(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Ruta string }
	if err := leer(w, r, &b); err != nil {
		return err
	}
	if !filepath.IsAbs(b.Ruta) {
		return errEstado{errors.New("escribe la ruta completa de la carpeta"), http.StatusBadRequest}
	}
	p, err := proyecto.Buscar(b.Ruta)
	if err != nil {
		return err
	}
	s.recordar(p.Raiz)
	return bien(w, map[string]string{"proyecto": p.Raiz})
}

func (s *Servidor) crear(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Ruta, Nombre, Motor string }
	if err := leer(w, r, &b); err != nil {
		return err
	}
	if st, err := os.Stat(b.Ruta); err != nil || !st.IsDir() || !filepath.IsAbs(b.Ruta) {
		return sugerencia.Nuevo("esa carpeta no existe", "créala primero, o elige otra")
	}
	args := []string{"init", "--local", "--motor=" + b.Motor}
	if n := strings.TrimSpace(b.Nombre); n != "" {
		args = append(args, "--nombre="+n)
	}
	if salida, err := s.marga(b.Ruta, args...).CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(strings.TrimPrefix(string(salida), "Error: ")))
	}
	s.recordar(filepath.Clean(b.Ruta))
	return bien(w, map[string]string{"proyecto": filepath.Clean(b.Ruta)})
}
