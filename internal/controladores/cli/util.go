package cli

import (
	"context"
	"fmt"
	"github.com/zara-te05/Marga/internal/datos/motor"
	"io"
	"os"
	"os/user"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor/mysql"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/datos/ramabd"
	"github.com/zara-te05/Marga/internal/datos/remoto"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/internal/modelos/sugerencia"
)

var (
	sAcento = lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")).Bold(true)
	sTenue  = lipgloss.NewStyle().Foreground(lipgloss.Color("#64748B"))
	sAviso  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24"))
	sError  = lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171"))
	sNegri  = lipgloss.NewStyle().Bold(true)
)

func out(c *cobra.Command) io.Writer { return c.OutOrStdout() }

func linea(c *cobra.Command, format string, a ...any) { fmt.Fprintf(out(c), format+"\n", a...) }

func proyectoActual() (*proyecto.Proyecto, error) { return proyecto.Buscar(".") }

// ResetFlags devuelve todos los flags a su valor por defecto. Lo usan las pruebas,
// que ejecutan el mismo árbol de comandos de Cobra muchas veces.
func ResetFlags(c *cobra.Command) {
	reset := func(f *pflag.Flag) {
		if l, ok := f.Value.(pflag.SliceValue); ok {
			_ = l.Replace(nil) // Set("[]") agregaría el texto "[]" a la lista
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	c.Flags().VisitAll(reset)
	c.PersistentFlags().VisitAll(reset)
	for _, sub := range c.Commands() {
		ResetFlags(sub)
	}
}

// autor identifica quién aplica una migración (se guarda en marga_history).
func autor(p *proyecto.Proyecto) string {
	if p != nil && p.Config.Servidor != "" {
		if m, err := remoto.LeerCredenciales(); err == nil {
			if c, ok := m[remoto.NormalizarServidor(p.Config.Servidor)]; ok && c.Email != "" {
				return c.Email
			}
		}
	}
	nombre := "desconocido"
	if u, err := user.Current(); err == nil {
		nombre = u.Username
	}
	host, _ := os.Hostname()
	return nombre + "@" + host
}

var reProd = regexp.MustCompile(`(?i)^(prod|produccion|producción|production)`)

// esProduccion: los entornos con nombre de producción piden --si para cambios.
func esProduccion(nombre string) bool { return reProd.MatchString(nombre) }

func hace(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "hace un momento"
	case d < time.Hour:
		return fmt.Sprintf("hace %dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("hace %dh", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("hace %d días", int(d.Hours()/24))
	}
	return t.Local().Format("2006-01-02")
}

func relleno(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

func driverDe(motor string) (string, error) {
	switch motor {
	case "postgresql", "":
		return "postgres", nil
	case "mysql":
		return "mysql", nil
	case "sqlserver":
		return "sqlserver", nil
	}
	return "", sugerencia.Nuevof("usa --motor postgresql, mysql o sqlserver", "motor no soportado: %s", motor)
}

// cadenaDriver convierte la cadena del entorno en la que espera el driver
// (mysql://… → DSN del driver de MySQL). Si Marga no migra ese motor, la deja igual.
// (SQL Server: el driver entiende la cadena tal cual; Marga solo exige que diga la base.)
func cadenaDriver(nombreMotor, cadena string) (string, error) {
	m, err := motor.De(nombreMotor)
	if err != nil {
		return cadena, nil
	}
	return m.Conexion(cadena)
}

// motorProyecto: el motor de las migraciones del proyecto. Si todos los entornos
// usan el mismo (un proyecto iniciado con el motor por defecto y luego apuntado a
// MySQL), es ese; si no, el de config.json.
func motorProyecto(p *proyecto.Proyecto) string {
	ents, err := p.Entornos()
	if err != nil || len(ents) == 0 {
		return p.Config.Motor
	}
	motor := ""
	for _, e := range ents {
		m := e.Motor
		if m == "" {
			m = p.Config.Motor
		}
		if motor != "" && m != motor {
			return p.Config.Motor
		}
		motor = m
	}
	return motor
}

// baseDeCadena: el nombre de la base de una cadena de conexión ("" si no se sabe).
func baseDeCadena(cadena string) string {
	if mysql.EsCadena(cadena) {
		b, _ := mysql.BaseDeCadena(cadena)
		return b
	}
	if sqlserver.EsCadena(cadena) {
		b, _ := sqlserver.BaseDeCadena(cadena)
		return b
	}
	b, _ := ramabd.BaseDeURL(cadena)
	return b
}

// plural: plural(1, "migración", "migraciones") -> "1 migración".
func plural(n int, uno, varios string) string {
	if n == 1 {
		return "1 " + uno
	}
	return fmt.Sprintf("%d %s", n, varios)
}

// ---------------------------------------------------------------- Reporte al servidor

// nombreReporte: los entornos personales se reportan como "dev@usuario" para que
// la base local de cada quien no se mezcle con la de sus compañeros.
func nombreReporte(nombre string, e proyecto.Entorno, cred remoto.Credencial) string {
	if e.Compartido {
		return nombre
	}
	u := cred.Nombre
	if u == "" {
		u, _, _ = strings.Cut(cred.Email, "@")
	}
	u = regexp.MustCompile(`[^a-zA-Z0-9._-]+`).ReplaceAllString(strings.ToLower(u), "-")
	if u == "" {
		return nombre
	}
	return nombre + "@" + u
}

// reportar envía al servidor qué tiene aplicado el entorno, su esquema real y su drift.
// Es opcional: si el proyecto no está vinculado o no hay sesión, no hace nada.
func reportar(c *cobra.Command, p *proyecto.Proyecto, nombre string, e proyecto.Entorno, m *migrador.Migrador,
	real *esquema.Esquema, drift []string) {
	if nombre == nombreSandbox { // la base virtual no se reporta al servidor
		return
	}
	if p == nil || p.Config.Servidor == "" || p.Config.RepoID == 0 {
		return
	}
	cli, cred, err := remoto.Conectado(p.Config.Servidor)
	if err != nil {
		return
	}
	ctx := context.Background()
	hist, err := m.Historial(ctx)
	if err != nil {
		linea(c, "%s No se pudo leer el historial para reportarlo: %v", sAviso.Render("!"), err)
		return
	}
	if real == nil {
		if r, err := m.EsquemaReal(ctx); err == nil {
			real = &r
		}
	}
	if drift == nil {
		drift = []string{}
	}
	mapa, _ := p.Remoto()
	aplicadas := make([]remoto.MigracionAplicada, 0, len(hist))
	for _, a := range hist {
		var commit *string
		if h, ok := mapa[a.Version+"_"+a.Nombre]; ok {
			commit = &h
		}
		aplicadas = append(aplicadas, remoto.MigracionAplicada{
			Version: a.Version, Nombre: a.Nombre, Checksum: a.Checksum, Commit: commit,
			AplicadaEn: a.AplicadaEn, DuracionMs: a.DuracionMs, AplicadaPor: a.AplicadaPor,
		})
	}
	nombreRep := nombreReporte(nombre, e, cred)
	err = cli.ReportarEntorno(p.Config.RepoID, nombreRep, remoto.ReporteEntorno{
		Motor: e.Motor, Compartido: e.Compartido, Rama: e.RamaGit, Aplicadas: aplicadas, Esquema: real, Drift: drift,
	})
	if err != nil {
		linea(c, "%s No se pudo enviar el estado al servidor: %v", sAviso.Render("!"), err)
		return
	}
	linea(c, "%s", sTenue.Render("↗ estado de "+nombreRep+" enviado al servidor"))
}

// mostrarDrift imprime los cambios hechos fuera de Marga (máximo `limite`; 0 = todos).
func mostrarDrift(c *cobra.Command, nombre string, cambios []string, limite int) {
	linea(c, "%s %s en %s:", sAviso.Render("!"), plural(len(cambios), "cambio hecho fuera de Marga", "cambios hechos fuera de Marga"), sNegri.Render(nombre))
	for i, ch := range cambios {
		if limite > 0 && i == limite {
			linea(c, "    …y %d más (marga drift --env %s)", len(cambios)-limite, nombre)
			break
		}
		linea(c, "    %s", ch)
	}
}

// nombresTipo: cómo se llama cada tipo de objeto del esquema al mostrarlo.
var nombresTipo = map[string]string{
	"tabla": "tabla", "funcion": "función", "procedimiento": "procedimiento", "vista": "vista",
	"vista_materializada": "vista materializada", "trigger": "trigger", "tipo": "tipo",
}

// nombreConflicto: "tabla clientes", "función calcular_total"…
func nombreConflicto(cf remoto.Conflicto) string {
	tipo := nombresTipo[cf.Tipo]
	if tipo == "" {
		tipo = "tabla"
	}
	return sTenue.Render(tipo+" ") + sNegri.Render(cf.Tabla)
}

// avisarIncorporados explica, una sola vez por base, que la línea base se puso al
// día con los objetos que esta versión de Marga ya entiende, y cuáles son.
// enCommit: la migración que se está generando no los incluye; hay que decirlo.
func avisarIncorporados(c *cobra.Command, m *migrador.Migrador, nombre string, enCommit bool) {
	n := len(m.Incorporados)
	if n == 0 {
		return
	}
	linea(c, "%s Marga ahora también sigue más cosas del esquema (funciones, vistas, triggers, permisos, comentarios, particiones…). Lo que ya había en %s se tomó como punto de partida (no cuenta como drift):",
		sAviso.Render("!"), sNegri.Render(nombre))
	for i, o := range m.Incorporados {
		if i == 12 {
			linea(c, "    …y %d más", n-i)
			break
		}
		linea(c, "    %s", sTenue.Render(o))
	}
	if enCommit {
		linea(c, "  Esos objetos no van en esta migración. Si alguno es un cambio tuyo que debía ir, agrégalo a mano a los archivos generados (o con marga new).")
	}
	m.Incorporados = nil
}

// soloComentarios: el SQL no tiene ninguna sentencia (vacío o solo comentarios "--").
func soloComentarios(sql string) bool {
	for _, l := range strings.Split(sql, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "--") {
			return false
		}
	}
	return true
}

// dialectoDe: el DDL de un esquema se escribe en el dialecto de su motor
// (si no se conoce, el de PostgreSQL).
func dialectoDe(nombre string) esquema.Dialecto {
	if m, err := motor.De(nombre); err == nil {
		return m
	}
	return motor.PorDefecto()
}
