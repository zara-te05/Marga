// Servidor para las pruebas de la web: Marga completo sobre una base nueva, más unas rutas
// /_pruebas/ con lo que un navegador no puede hacer (leer el correo, pedir otra base).
// Lo levanta Playwright (tests/web/playwright.config.js).
package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"github.com/zara-te05/Marga/internal/controladores/api"
	"github.com/zara-te05/Marga/internal/datos/database"
	"github.com/zara-te05/Marga/internal/datos/store"
	"github.com/zara-te05/Marga/internal/servicios/config"
	"github.com/zara-te05/Marga/internal/servicios/correo"
)

func main() {
	if err := correr(); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func correr() error {
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	base := os.Getenv("MARGA_TEST_DB_URL")
	if base == "" {
		return errors.New("define MARGA_TEST_DB_URL (un PostgreSQL donde se puedan crear bases) para probar la web")
	}
	puerto := os.Getenv("MARGA_WEB_PUERTO")
	if puerto == "" {
		puerto = "8097"
	}

	// El registro del servidor va a un archivo, para no revolverlo con el de las pruebas.
	if err := os.MkdirAll(".salida", 0o755); err != nil {
		return err
	}
	registro, err := os.Create(filepath.Join(".salida", "servidor.log"))
	if err != nil {
		return err
	}
	defer registro.Close()
	log.SetOutput(registro)

	// La CLI, para la prueba que va de la terminal a la web y de regreso.
	cli := filepath.Join(".salida", "marga")
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	if salida, err := exec.CommandContext(ctx, "go", "build", "-o", cli, "../../cmd/marga").CombinedOutput(); err != nil {
		return fmt.Errorf("no se pudo compilar la CLI: %w\n%s", err, salida)
	}

	bases, err := abrirBases(ctx, base, "marga_web_"+puerto)
	if err != nil {
		return err
	}
	defer bases.cerrar()
	db, err := database.Open(ctx, bases.url(""))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		return err
	}

	buzon, err := nuevoBuzon()
	if err != nil {
		return err
	}
	dir := "127.0.0.1:" + puerto
	host, smtp, _ := net.SplitHostPort(buzon.l.Addr().String())
	marga := api.New(config.Config{
		Addr: dir, URLPublica: "http://" + dir, SessionTTL: time.Hour, DiffTTL: time.Hour,
		ConfiarProxy: true, // cada prueba llega con su propia IP: los límites de intentos son por IP
		SMTP:         correo.Config{Host: host, Puerto: smtp, De: "Marga <no-responder@marga.test>"},
	}, store.New(db, time.Hour)).Handler()

	// El primer usuario es admin de todo el servidor: que no sea el de una prueba.
	r := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"nombre":"Raíz","email":"raiz@marga.test","password":"clave-segura-1"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	marga.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		return fmt.Errorf("no se pudo crear el primer usuario: %d %s", w.Code, w.Body)
	}

	mux := http.NewServeMux()
	mux.Handle("/", marga)
	mux.HandleFunc("GET /_pruebas/correo", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(buzon.de(r.URL.Query().Get("para")))
	})
	mux.HandleFunc("POST /_pruebas/base", func(w http.ResponseWriter, r *http.Request) {
		u, err := bases.nueva(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"url": u})
	})
	mux.HandleFunc("POST /_pruebas/consulta", func(w http.ResponseWriter, r *http.Request) {
		var p struct{ URL, SQL string }
		_ = json.NewDecoder(r.Body).Decode(&p)
		valor, err := consultar(r.Context(), p.URL, p.SQL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(valor)
	})

	srv := &http.Server{Addr: dir, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		fin, cancelar := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelar()
		_ = srv.Shutdown(fin)
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func consultar(ctx context.Context, u, q string) (string, error) {
	db, err := sql.Open("postgres", u)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var s sql.NullString
	err = db.QueryRowContext(ctx, q).Scan(&s)
	return s.String, err
}

// ---------------------------------------------------------------- Bases

// bases crea las de esta corrida, todas con el mismo prefijo, y las borra al terminar.
type bases struct {
	admin   *sql.DB
	raiz    url.URL
	prefijo string
	n       atomic.Int64
}

func abrirBases(ctx context.Context, u, prefijo string) (*bases, error) {
	raiz, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	admin, err := sql.Open("postgres", u)
	if err != nil {
		return nil, err
	}
	b := &bases{admin: admin, raiz: *raiz, prefijo: prefijo}
	if err := b.borrar(ctx); err != nil { // las de una corrida que se cortó
		return nil, err
	}
	return b, b.crear(ctx, "")
}

func (b *bases) url(sufijo string) string {
	u := b.raiz
	u.Path = "/" + b.prefijo + sufijo
	return u.String()
}

func (b *bases) crear(ctx context.Context, sufijo string) error {
	_, err := b.admin.ExecContext(ctx, `CREATE DATABASE `+b.prefijo+sufijo)
	return err
}

func (b *bases) nueva(ctx context.Context) (string, error) {
	sufijo := fmt.Sprintf("_%d", b.n.Add(1))
	return b.url(sufijo), b.crear(ctx, sufijo)
}

func (b *bases) borrar(ctx context.Context) error {
	rows, err := b.admin.QueryContext(ctx, `SELECT datname FROM pg_database WHERE datname = $1 OR starts_with(datname, $1 || '_')`, b.prefijo)
	if err != nil {
		return err
	}
	var nombres []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		nombres = append(nombres, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range nombres {
		if _, err := b.admin.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+n+`" WITH (FORCE)`); err != nil {
			return err
		}
	}
	return nil
}

func (b *bases) cerrar() {
	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	_ = b.borrar(ctx)
	b.admin.Close()
}

// ---------------------------------------------------------------- Correo

// buzon es un servidor SMTP mínimo que guarda lo que recibe.
type buzon struct {
	l       net.Listener
	mu      sync.Mutex
	correos map[string][]string
}

func nuevoBuzon() (*buzon, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &buzon{l: l, correos: map[string][]string{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go b.atender(c)
		}
	}()
	return b, nil
}

func (b *buzon) atender(c net.Conn) {
	defer c.Close()
	decir := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	decir("220 pruebas")
	var para string
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		linea := sc.Text()
		switch orden := strings.ToUpper(linea); {
		case strings.HasPrefix(orden, "RCPT TO:"):
			para = strings.ToLower(strings.Trim(linea[len("RCPT TO:"):], " <>"))
			decir("250 ok")
		case orden == "DATA":
			decir("354 adelante")
			var cuerpo strings.Builder
			for sc.Scan() && sc.Text() != "." {
				cuerpo.WriteString(sc.Text() + "\n")
			}
			b.mu.Lock()
			b.correos[para] = append(b.correos[para], cuerpo.String())
			b.mu.Unlock()
			decir("250 ok")
		case orden == "QUIT":
			decir("221 adiós")
			return
		default:
			decir("250 ok")
		}
	}
}

func (b *buzon) de(para string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string{}, b.correos[strings.ToLower(para)]...)
}
