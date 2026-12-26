package cli

import (
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/zara-te05/Marga/internal/controladores/escritorio"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/version"
)

var desktopFlags struct {
	puerto    int
	sinAbrir  bool
	navegador bool
}

const puertoDesktop = 7421

var desktopCmd = &cobra.Command{
	Use:     "desktop",
	Aliases: []string{"escritorio"},
	Short:   "Abre la app: tus bases, un editor de SQL y tus cambios en una ventana",
	Long: `Abre Marga en una ventana, sin servidor y sin internet:

  Bases     el estado de cada entorno, qué falta aplicar y botones para hacerlo
  Editor    tus migraciones, sql/ y seeds/, y consultas con autocompletado de tus tablas
  Cambios   lo que cambiaste en tu base y la migración que sale de ahí

Los botones corren los mismos comandos que la terminal, así que da igual cuál uses.
El SQL que pruebas se deshace al terminar, salvo que marques guardarlo, y en las bases
compartidas (staging, prod) solo se puede consultar.

La app corre en tu máquina (127.0.0.1) y solo la puede usar la ventana que se abre: no
compartas su dirección. En Windows es una ventana propia; en Linux y macOS, una de
Edge, Chrome, Brave o Chromium sin barras, y se cierra con Ctrl+C en la terminal.`,
	Example: `  marga desktop
  marga desktop --navegador      en una pestaña de tu navegador`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, args []string) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		op := escritorio.Opciones{Version: version.Texto(), Ejecutable: exe,
			Resolver: entornoSinCrear, Rama: ramaDeTrabajo, EsPersonal: esPersonal, EsProduccion: esProduccion, Sugerir: Sugerencia}
		if home, err := os.UserHomeDir(); err == nil {
			op.Recientes = filepath.Join(home, ".marga", "escritorio.json")
		}
		// Sin proyecto aquí también se abre: se elige en la ventana.
		if p, err := proyectoActual(); err == nil {
			op.Raiz = p.Raiz
		} else if !errors.Is(err, proyecto.ErrSinProyecto) {
			return err
		}
		s, err := escritorio.Nuevo(op)
		if err != nil {
			return err
		}
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(desktopFlags.puerto)))
		if err != nil && !c.Flags().Changed("puerto") {
			l, err = net.Listen("tcp", "127.0.0.1:0") // ya hay otra ventana: cualquier puerto libre
		}
		if err != nil {
			return err
		}
		url := "http://" + l.Addr().String() + "/#clave=" + s.Clave()

		ctx, parar := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
		defer parar()
		srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
		fin := make(chan error, 1)
		go func() { fin <- srv.Serve(l) }()

		if !desktopFlags.sinAbrir && !desktopFlags.navegador {
			// La ventana es la app: al cerrarla termina.
			datos := ""
			if op.Recientes != "" {
				datos = filepath.Join(filepath.Dir(op.Recientes), "ventana")
			}
			if ventanaPropia(url, datos, func() { linea(c, "%s Marga está abierta. Se cierra con su ventana.", sAcento.Render("✓")) }) {
				s.Esperar()
				return srv.Close()
			}
		}
		linea(c, "%s Marga está abierta. Déjala corriendo; Ctrl+C la cierra.", sAcento.Render("✓"))
		if desktopFlags.sinAbrir {
			linea(c, "  %s", url)
		} else if err := abrirVentana(url, desktopFlags.navegador); err != nil {
			linea(c, "%s No pude abrir la ventana (%v). Abre esta dirección en tu navegador:", sAviso.Render("!"), err)
			linea(c, "  %s", url)
		} else {
			linea(c, "%s", sTenue.Render("  Si no se abrió la ventana: "+url))
		}
		select {
		case err := <-fin:
			return err
		case <-ctx.Done():
			s.Esperar()
			return srv.Close()
		}
	},
}

// abrirVentana usa Edge, Chrome… en modo app (una ventana sin barras, como un programa más).
// Si no hay ninguno, una pestaña del navegador de siempre.
func abrirVentana(url string, pestaña bool) error {
	if !pestaña {
		for _, b := range navegadoresApp() {
			if exec.Command(b, "--app="+url).Start() == nil {
				return nil
			}
		}
	}
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

func navegadoresApp() []string {
	var rutas, out []string
	switch runtime.GOOS {
	case "windows":
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
			if base != "" {
				rutas = append(rutas, filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
					filepath.Join(base, `BraveSoftware\Brave-Browser\Application\brave.exe`))
			}
		}
	case "darwin":
		for _, n := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} {
			rutas = append(rutas, "/Applications/"+n+".app/Contents/MacOS/"+n)
		}
	default:
		for _, n := range []string{"google-chrome", "google-chrome-stable", "microsoft-edge", "chromium", "chromium-browser", "brave-browser"} {
			if r, err := exec.LookPath(n); err == nil {
				out = append(out, r)
			}
		}
	}
	for _, r := range rutas {
		if _, err := os.Stat(r); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func init() {
	f := desktopCmd.Flags()
	f.IntVar(&desktopFlags.puerto, "puerto", puertoDesktop, "puerto en 127.0.0.1 (si está ocupado, otro libre)")
	f.BoolVar(&desktopFlags.sinAbrir, "sin-abrir", false, "no abre la ventana: solo muestra la dirección")
	f.BoolVar(&desktopFlags.navegador, "navegador", false, "ábrela en una pestaña de tu navegador")
}
