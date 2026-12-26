package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/internal/modelos/riesgo"
	"github.com/zara-te05/Marga/internal/modelos/sugerencia"
)

// marga sandbox: una base virtual y desechable (como un contenedor) para probar
// cambios sin tocar tu base. Se crea vacía en el mismo servidor y se le aplican las
// migraciones que ya tiene tu entorno; todo lo que hagas ahí (con --env sandbox) es
// de mentira. Al terminar se acepta (la migración se aplica en tu entorno y la base
// virtual se borra) o se descarta (solo se borra). Funciona con PostgreSQL, MySQL
// y SQL Server porque usa BaseTemporal, el migrador y verificar de cada motor.

const (
	nombreSandbox  = proyecto.NombreSandbox
	prefijoSandbox = "marga_sbx_"
)

var sandboxFlags struct {
	env            string
	seeds          bool
	sinProbar      bool
	sinAplicar     bool
	push           bool
	permitirRiesgo bool
	borrarMigr     bool
	si             bool
	simular        bool
}

var sandboxCmd = &cobra.Command{
	Use:   "sandbox",
	Short: "Una base virtual y desechable para probar cambios antes de subirlos",
	Long: `Crea una base de datos virtual y aislada, trabaja en ella y, si todo funcionó,
acéptala o descártala. En ambos casos la base virtual se destruye.

  marga sandbox crear                      crea la base virtual con lo que ya tiene tu entorno
  marga commit --env sandbox "agregar rfc" haz cambios y genera la migración (también: marga sql -e sandbox)
  marga sandbox probar                     aplica, revierte y vuelve a aplicar lo nuevo; revisa el riesgo
  marga sandbox aceptar                    prueba, aplica la migración en tu entorno y borra el sandbox
  marga sandbox descartar                  borra el sandbox sin dejar rastro

Lo que se acepta es la migración (los archivos de migrations/), no la base virtual.
El sandbox se crea sin datos: las migraciones y los objetos repetibles, y con --seeds
también los datos de prueba. Con --env sandbox funcionan commit, up, down, status,
drift, sql y esquema.

Necesita permiso para crear bases en el servidor (igual que marga verificar).
Con MySQL, que no deshace el DDL, es donde más conviene probar antes.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error { return sandboxEstado(c) },
}

var sandboxCrearCmd = &cobra.Command{
	Use:   "crear",
	Short: "Crea la base virtual con las migraciones que ya tiene tu entorno",
	Example: `  marga sandbox crear
  marga sandbox crear --env dev --seeds`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		// Con Ctrl+C se corta lo que esté corriendo y el defer de abajo borra la base a medias.
		ctx, dejar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer dejar()
		p, err := proyectoActual()
		if err != nil {
			return err
		}
		if actual, err := p.Sandbox(); err != nil {
			return err
		} else if actual != nil {
			return sugerencia.Nuevof("marga sandbox probar, aceptar o descartar", "ya hay un sandbox activo (%s)", actual.Base)
		}
		locales, err := p.Migraciones()
		if err != nil {
			return err
		}
		nombre, err := entornoPersonalPorDefecto(p, sandboxFlags.env)
		if err != nil {
			return sugerencia.Con(err, "marga sandbox crear --env dev")
		}
		if nombre == nombreSandbox {
			return sugerencia.Nuevo("el sandbox no se puede crear a partir de sí mismo", "marga sandbox crear --env dev")
		}
		_, e, err := p.Entorno(nombre)
		if err != nil {
			return err
		}
		if e, err = resolverRama(ctx, c, p, nombre, e, locales); err != nil {
			return err
		}
		mot, err := motor.De(e.Motor)
		if err != nil {
			return err
		}
		temp, ok := mot.(motor.ConTemporales)
		if !ok {
			return sugerencia.Nuevof("usa un entorno de "+strings.Join(motor.Soportados(), ", "), "el sandbox todavía no funciona con %s", mot.Nombre())
		}
		servidor, err := e.URLReal()
		if err != nil {
			return err
		}

		// Qué tiene aplicado el entorno de origen (solo se lee; nunca se modifica).
		origen, err := migrador.Abrir(ctx, e)
		if err != nil {
			err = fmt.Errorf("%s: %w", nombre, err)
			if sugerencia.De(err) == "" {
				err = sugerencia.Con(err, pruebaConexion(e.Motor, nombre))
			}
			return err
		}
		hist, err := origen.Historial(ctx)
		if err != nil {
			origen.Close()
			return err
		}
		aMano, err := cambiosAMano(ctx, origen)
		origen.Close()
		if err != nil {
			return err
		}
		if len(aMano) > 0 {
			linea(c, "%s %s tiene cambios hechos a mano que no están en ninguna migración: el sandbox no los va a tener.", sAviso.Render("!"), nombre)
			linea(c, "  prueba: marga commit --env %s \"descripción\" antes de crear el sandbox", nombre)
		}
		aplicadas := map[string]bool{}
		for _, a := range hist {
			aplicadas[a.Version] = true
		}
		var base []proyecto.Migracion
		var versiones []string
		for _, l := range locales {
			if aplicadas[l.Version] {
				base = append(base, l)
				versiones = append(versiones, l.Version)
			}
		}
		reps, err := p.Repetibles()
		if err != nil {
			return err
		}
		var seeds []proyecto.Script
		if sandboxFlags.seeds {
			if seeds, err = p.Seeds(); err != nil {
				return err
			}
		}

		nombreBD, u, fin, err := temp.BaseTemporal(ctx, servidor, prefijoSandbox)
		if err != nil {
			return sugerencia.Con(err, "dale permiso al usuario para crear bases (igual que para marga verificar)")
		}
		listo := false
		defer func() {
			// Si algo falla, la base no se queda a medias en el servidor.
			if err := fin(!listo); err != nil && !listo {
				linea(c, "%s no se pudo borrar la base temporal %s: %v", sAviso.Render("!"), nombreBD, err)
			}
		}()

		linea(c, "Creando el sandbox %s en %s…", sNegri.Render(nombreBD), mot.Nombre())
		m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: u, Motor: e.Motor})
		if err != nil {
			return err
		}
		defer m.Close()
		err = m.Subir(ctx, base, "marga sandbox", func(mig proyecto.Migracion, d time.Duration, _ *esquema.Esquema, err error) {
			if err != nil {
				linea(c, "  %s %s %s", sError.Render("✗"), mig.ID(), sError.Render(err.Error()))
				return
			}
			linea(c, "  %s %s %s", sAcento.Render("✓"), relleno(mig.ID(), 40), sTenue.Render(fmt.Sprintf("%dms", d.Milliseconds())))
		})
		if ctx.Err() != nil {
			return sugerencia.Nuevo("cancelado: el sandbox no se creó", "marga sandbox crear")
		}
		if err != nil {
			return sugerencia.Con(fmt.Errorf("el sandbox no se pudo armar con las migraciones de %s: %w", nombre, err),
				"corrige esa migración (marga verificar la prueba desde cero) y repite marga sandbox crear")
		}
		if len(reps) > 0 {
			if err := m.AplicarScripts(ctx, migrador.TipoRepetible, reps, "marga sandbox", true, nil); err != nil {
				return sugerencia.Con(fmt.Errorf("un objeto repetible no se pudo aplicar en el sandbox: %w", err), "revisa los archivos de sql/")
			}
		}
		if len(seeds) > 0 {
			if err := m.AplicarScripts(ctx, migrador.TipoSeed, seeds, "marga sandbox", false, nil); err != nil {
				return sugerencia.Con(fmt.Errorf("un seed no se pudo aplicar en el sandbox: %w", err), "revisa los archivos de seeds/")
			}
		}
		real, err := m.EsquemaReal(ctx)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return sugerencia.Nuevo("cancelado: el sandbox no se creó", "marga sandbox crear")
		}
		raw, err := json.Marshal(real)
		if err != nil {
			return err
		}
		ids := make([]string, len(locales))
		for i, l := range locales {
			ids[i] = l.ID()
		}
		s := &proyecto.Sandbox{
			Origen: nombre, Motor: mot.Nombre(), Base: nombreBD, URL: u, CreadoEn: time.Now(),
			Migraciones: ids, Aplicadas: versiones, Esquema: raw,
		}
		if err := p.GuardarSandbox(s); err != nil {
			return err
		}
		ents, err := p.Entornos()
		if err != nil {
			_ = p.BorrarSandbox()
			return err
		}
		ents[nombreSandbox] = proyecto.Entorno{URL: u, Motor: e.Motor, Compartido: false}
		if err := p.GuardarEntornos(ents); err != nil {
			_ = p.BorrarSandbox()
			return err
		}
		listo = true

		linea(c, "%s Sandbox listo: %s con %s de %s", sAcento.Render("✓"), sNegri.Render(nombreBD),
			plural(len(base), "migración", "migraciones"), nombre)
		linea(c, "")
		linea(c, "Trabaja en él con el entorno %s:", sNegri.Render(nombreSandbox))
		linea(c, "  marga sql --env sandbox              consola de SQL (usa --guardar para que los cambios queden)")
		linea(c, "  marga commit --env sandbox \"…\"       convierte lo que cambiaste en una migración")
		linea(c, "  marga up --env sandbox               aplica migraciones nuevas")
		linea(c, "Cuando termines: marga sandbox probar → aceptar o descartar")
		return nil
	},
}

var sandboxProbarCmd = &cobra.Command{
	Use:   "probar",
	Short: "Prueba lo nuevo del sandbox: riesgo, DOWN, y volver a aplicar",
	Long: `Con las migraciones nuevas del sandbox:

  1. aplica las que estén pendientes
  2. revisa el riesgo de cada una (DROP, cambios de tipo, bloqueos…)
  3. revierte todas (de la última a la primera) y comprueba que la base queda
     exactamente como estaba cuando se creó el sandbox
  4. las vuelve a aplicar y comprueba que el esquema es el mismo

Sale con error si algo falla: se puede usar en CI. El sandbox no se borra.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		p, err := proyectoActual()
		if err != nil {
			return err
		}
		s, err := sandboxActivo(p)
		if err != nil {
			return err
		}
		ok, err := probarSandbox(context.Background(), c, p, s)
		if err != nil {
			return err
		}
		if !ok {
			return sugerencia.Nuevo("el sandbox no pasó las pruebas", "corrige los problemas de arriba y repite marga sandbox probar (o marga sandbox descartar)")
		}
		linea(c, "Sigue: marga sandbox aceptar (o marga sandbox descartar)")
		return nil
	},
}

var sandboxAceptarCmd = &cobra.Command{
	Use:   "aceptar",
	Short: "Prueba, aplica la migración en tu entorno y destruye el sandbox",
	Long: `Si lo nuevo del sandbox pasa marga sandbox probar, aplica esas migraciones en el
entorno del que salió el sandbox (solo si es personal: en uno compartido o de
producción te dice el comando y no lo toca) y destruye la base virtual.

Lo que se conserva son los archivos de migrations/. Para compartirlos: marga push
(o usa --push aquí).`,
	Example: `  marga sandbox aceptar
  marga sandbox aceptar --push
  marga sandbox aceptar --sin-aplicar     solo borra el sandbox y deja los archivos`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		ctx := context.Background()
		p, err := proyectoActual()
		if err != nil {
			return err
		}
		s, err := sandboxActivo(p)
		if err != nil {
			return err
		}
		if !sandboxFlags.sinProbar {
			ok, err := probarSandbox(ctx, c, p, s)
			if err != nil {
				return err
			}
			if !ok {
				return sugerencia.Nuevo("el sandbox no pasó las pruebas: no se aceptó nada y el sandbox sigue ahí",
					"corrige y repite marga sandbox probar; o descártalo con marga sandbox descartar")
			}
		}
		nuevas, err := nuevasDelSandbox(p, s)
		if err != nil {
			return err
		}
		if len(nuevas) == 0 {
			return sugerencia.Nuevo("el sandbox no tiene migraciones nuevas que aceptar", `marga commit --env sandbox "descripción"  (o marga sandbox descartar)`)
		}
		aplicada := false
		if !sandboxFlags.sinAplicar {
			if aplicada, err = aplicarAlOrigen(ctx, c, p, s, nuevas); err != nil {
				return err
			}
		}
		if err := destruirSandbox(ctx, p, s); err != nil {
			return sugerencia.Con(fmt.Errorf("se aceptó, pero no se pudo borrar el sandbox %s: %w", s.Base, err), "marga sandbox descartar")
		}
		linea(c, "%s Sandbox %s destruido", sAcento.Render("✓"), s.Base)
		if aplicada {
			linea(c, "%s %s aplicadas en %s", sAcento.Render("✓"), plural(len(nuevas), "migración", "migraciones"), s.Origen)
		}
		if sandboxFlags.push {
			if err := pushCmd.RunE(pushCmd, nil); err != nil {
				return sugerencia.Con(fmt.Errorf("el sandbox ya se destruyó, pero marga push falló: %w", err), "repite marga push")
			}
			return nil
		}
		linea(c, "Para compartirlas con el equipo: marga push")
		return nil
	},
}

var sandboxDescartarCmd = &cobra.Command{
	Use:   "descartar",
	Short: "Destruye el sandbox sin dejar rastro",
	Long: `Borra la base virtual y el entorno sandbox. Las migraciones que generaste con
marga commit --env sandbox quedan en migrations/ (son archivos tuyos y git los
puede deshacer); con --borrar-migraciones también se borran.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		ctx := context.Background()
		p, err := proyectoActual()
		if err != nil {
			return err
		}
		s, err := sandboxActivo(p)
		if err != nil {
			return err
		}
		locales, err := p.Migraciones()
		if err != nil {
			return err
		}
		antes := map[string]bool{}
		for _, id := range s.Migraciones {
			antes[id] = true
		}
		var creadas []proyecto.Migracion
		for _, l := range locales {
			if !antes[l.ID()] {
				creadas = append(creadas, l)
			}
		}
		if err := destruirSandbox(ctx, p, s); err != nil {
			return sugerencia.Con(fmt.Errorf("no se pudo borrar el sandbox %s: %w", s.Base, err), "revisa el servidor y repite marga sandbox descartar (o marga sandbox limpiar)")
		}
		linea(c, "%s Sandbox %s destruido", sAcento.Render("✓"), s.Base)
		if len(creadas) == 0 {
			return nil
		}
		if !sandboxFlags.borrarMigr {
			linea(c, "%s Quedan %s en migrations/ que se generaron durante el sandbox:", sAviso.Render("!"), plural(len(creadas), "migración", "migraciones"))
			for _, m := range creadas {
				linea(c, "    %s", m.ID())
			}
			linea(c, "prueba: repite con --borrar-migraciones, o bórralas con git (git clean / git checkout)")
			return nil
		}
		for _, m := range creadas {
			up, down := p.ArchivosMigracion(m)
			for _, f := range []string{up, down} {
				if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			linea(c, "  %s %s borrada", sTenue.Render("·"), m.ID())
		}
		return nil
	},
}

var sandboxLimpiarCmd = &cobra.Command{
	Use:   "limpiar",
	Short: "Borra los sandboxes que quedaron huérfanos en el servidor",
	Long: `Busca en el servidor las bases que empiezan con marga_sbx_ y no son el sandbox
activo (por ejemplo, si se cerró la terminal a la mitad de un crear) y las borra.`,
	Args: cobra.NoArgs,
	RunE: func(c *cobra.Command, _ []string) error {
		ctx := context.Background()
		p, err := proyectoActual()
		if err != nil {
			return err
		}
		nombre, err := entornoPersonalPorDefecto(p, sandboxFlags.env)
		if err != nil {
			return sugerencia.Con(err, "marga sandbox limpiar --env dev")
		}
		_, e, err := p.Entorno(nombre)
		if err != nil {
			return err
		}
		mot, err := motor.De(e.Motor)
		if err != nil {
			return err
		}
		lim, ok := mot.(motor.ConLimpieza)
		if !ok {
			return sugerencia.Nuevof("usa un entorno de "+strings.Join(motor.Soportados(), ", "), "limpiar todavía no funciona con %s", mot.Nombre())
		}
		servidor, err := e.URLReal()
		if err != nil {
			return err
		}
		bases, err := lim.ListarBases(ctx, servidor, prefijoSandbox)
		if err != nil {
			return err
		}
		activo := ""
		if s, err := p.Sandbox(); err == nil && s != nil {
			activo = s.Base
		}
		var huerfanas []string
		for _, b := range bases {
			if b != activo {
				huerfanas = append(huerfanas, b)
			}
		}
		if len(huerfanas) == 0 {
			linea(c, "%s No hay sandboxes huérfanos en el servidor de %s", sAcento.Render("✓"), nombre)
			return nil
		}
		linea(c, "Sandboxes huérfanos en %s:", sNegri.Render(nombre))
		for _, b := range huerfanas {
			linea(c, "    %s", b)
		}
		if sandboxFlags.simular {
			linea(c, "%s", sTenue.Render("(simulación: no se borró nada)"))
			return nil
		}
		if !sandboxFlags.si {
			ok, err := confirmar("¿Borrarlos?", false)
			if err != nil {
				return sugerencia.Con(err, "marga sandbox limpiar --si")
			}
			if !ok {
				linea(c, "No se borró nada.")
				return nil
			}
		}
		for _, b := range huerfanas {
			if err := lim.BorrarBase(ctx, servidor, b); err != nil {
				linea(c, "  %s %s: %v", sError.Render("✗"), b, err)
				continue
			}
			linea(c, "  %s %s borrada", sAcento.Render("✓"), b)
		}
		return nil
	},
}

// ---------------------------------------------------------------- piezas

func sandboxActivo(p *proyecto.Proyecto) (*proyecto.Sandbox, error) {
	s, err := p.Sandbox()
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, sugerencia.Nuevo("no hay un sandbox activo en este proyecto", "marga sandbox crear")
	}
	return s, nil
}

// cambiosAMano: lo que cambió en la base sin pasar por una migración. A diferencia de
// Drift no guarda una línea base si no la hay: solo lee.
func cambiosAMano(ctx context.Context, m *migrador.Migrador) ([]string, error) {
	base, err := m.LineaBase(ctx)
	if err != nil || base == nil {
		return nil, err
	}
	real, err := m.EsquemaReal(ctx)
	if err != nil {
		return nil, err
	}
	return esquema.Comparar(*base, real), nil
}

func sandboxEstado(c *cobra.Command) error {
	p, err := proyectoActual()
	if err != nil {
		return err
	}
	s, err := p.Sandbox()
	if err != nil {
		return err
	}
	if s == nil {
		linea(c, "No hay un sandbox activo.")
		linea(c, "prueba: marga sandbox crear")
		return nil
	}
	nuevas, err := nuevasDelSandbox(p, s)
	if err != nil {
		return err
	}
	linea(c, "Sandbox %s · %s · creado %s", sNegri.Render(s.Base), s.Motor, hace(s.CreadoEn))
	linea(c, "  desde %s · %s", s.Origen, plural(len(nuevas), "migración nueva", "migraciones nuevas"))
	linea(c, "  %s", sTenue.Render(proyecto.Entorno{URL: s.URL}.URLOculta()))
	if time.Since(s.CreadoEn) > 7*24*time.Hour {
		linea(c, "%s Lleva más de una semana: si ya no lo usas, marga sandbox descartar", sAviso.Render("!"))
	}
	linea(c, "Trabaja con --env sandbox; después: marga sandbox probar → aceptar o descartar")
	return nil
}

// nuevasDelSandbox: las migraciones que el sandbox no traía al crearse (las que
// hiciste con commit o new, y las que estaban pendientes en el entorno de origen).
func nuevasDelSandbox(p *proyecto.Proyecto, s *proyecto.Sandbox) ([]proyecto.Migracion, error) {
	locales, err := p.Migraciones()
	if err != nil {
		return nil, err
	}
	base := map[string]bool{}
	for _, v := range s.Aplicadas {
		base[v] = true
	}
	var out []proyecto.Migracion
	for _, l := range locales {
		if !base[l.Version] {
			out = append(out, l)
		}
	}
	return out, nil
}

// destruirSandbox borra la base virtual, el entorno sandbox, sus snapshots y el estado.
// Si la base ya no existe no es un error.
func destruirSandbox(ctx context.Context, p *proyecto.Proyecto, s *proyecto.Sandbox) error {
	mot, err := motor.De(s.Motor)
	if err != nil {
		return err
	}
	lim, ok := mot.(motor.ConLimpieza)
	if !ok {
		return fmt.Errorf("el motor %s no sabe borrar bases temporales", mot.Nombre())
	}
	if err := lim.BorrarBase(ctx, s.URL, s.Base); err != nil {
		return err
	}
	if ents, err := p.Entornos(); err == nil {
		if _, hay := ents[nombreSandbox]; hay {
			delete(ents, nombreSandbox)
			_ = p.GuardarEntornos(ents)
		}
	}
	_ = p.BorrarSnapshots(nombreSandbox)
	return p.BorrarSandbox()
}

func invertir(migs []proyecto.Migracion) []proyecto.Migracion {
	out := make([]proyecto.Migracion, len(migs))
	for i, m := range migs {
		out[len(migs)-1-i] = m
	}
	return out
}

// probarSandbox corre las pruebas del sandbox. Devuelve false si algo falló (los
// problemas ya se imprimieron); el error es solo para lo que impide probar.
func probarSandbox(ctx context.Context, c *cobra.Command, p *proyecto.Proyecto, s *proyecto.Sandbox) (bool, error) {
	m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: s.URL, Motor: s.Motor})
	if err != nil {
		return false, sugerencia.Con(fmt.Errorf("no se pudo conectar al sandbox %s: %w", s.Base, err),
			"quizá se borró a mano: marga sandbox descartar y luego marga sandbox crear")
	}
	defer m.Close()
	locales, err := p.Migraciones()
	if err != nil {
		return false, err
	}
	aplicadas, err := m.Historial(ctx)
	if err != nil {
		return false, err
	}
	var pendientes []proyecto.Migracion
	var fallos []string
	for _, f := range migrador.Comparar(locales, aplicadas) {
		switch f.Situacion {
		case migrador.Pendiente:
			if f.Local != nil {
				pendientes = append(pendientes, *f.Local)
			}
		case migrador.Modificada, migrador.Huerfana:
			fallos = append(fallos, fmt.Sprintf("el historial del sandbox no cuadra con los archivos (%s)", f.ID()))
		}
	}
	terminar := func() (bool, error) {
		linea(c, "")
		if len(fallos) == 0 {
			linea(c, "%s Todo bien: lo nuevo se aplica, se revierte limpio y se vuelve a aplicar", sAcento.Render("✓"))
			return true, nil
		}
		linea(c, "%s %s:", sError.Render("✗"), plural(len(fallos), "problema", "problemas"))
		for _, f := range fallos {
			linea(c, "    - %s", f)
		}
		return false, nil
	}
	if len(fallos) > 0 {
		return terminar()
	}

	// Lo que se cambió en el sandbox sin convertirlo en migración se perdería al destruirlo.
	if sinCommit, err := cambiosAMano(ctx, m); err != nil {
		return false, err
	} else if len(sinCommit) > 0 {
		mostrarDrift(c, nombreSandbox, sinCommit, 8)
		fallos = append(fallos, `el sandbox tiene cambios que no están en ninguna migración: guárdalos con marga commit --env sandbox "descripción"`)
		return terminar()
	}
	for _, mig := range pendientes {
		if proyecto.EsVacio(mig.Up) {
			fallos = append(fallos, mig.ID()+" no tiene SQL todavía")
		}
	}
	if len(fallos) > 0 {
		return terminar()
	}

	paso := func(t string) { linea(c, "\n%s", sNegri.Render(t)) }
	aplicar := func(migs []proyecto.Migracion) error {
		return m.Subir(ctx, migs, "marga sandbox", func(mig proyecto.Migracion, d time.Duration, _ *esquema.Esquema, err error) {
			if err != nil {
				linea(c, "  %s %s %s", sError.Render("✗"), mig.ID(), sError.Render(err.Error()))
				return
			}
			linea(c, "  %s %s %s", sAcento.Render("✓"), relleno(mig.ID(), 40), sTenue.Render(fmt.Sprintf("%dms", d.Milliseconds())))
		})
	}

	if len(pendientes) > 0 {
		paso("1. Aplicar lo pendiente en el sandbox")
		if err := aplicar(pendientes); err != nil {
			fallos = append(fallos, fmt.Sprintf("no se aplica en el sandbox: %v", err))
			return terminar()
		}
	}
	nuevas, err := nuevasDelSandbox(p, s)
	if err != nil {
		return false, err
	}
	if len(nuevas) == 0 {
		return false, sugerencia.Nuevo("el sandbox no tiene migraciones nuevas que probar", `haz cambios en el sandbox y usa: marga commit --env sandbox "descripción"`)
	}

	paso("2. Riesgo")
	hayRiesgo := false
	for _, mig := range nuevas {
		hs := riesgo.AnalizarMotor(m.Motor().Nombre(), mig.Up, mig.Down)
		mostrarRiesgo(c, mig.ID(), hs, false)
		if n := riesgo.Nivel(hs); n == "medio" || n == "alto" {
			hayRiesgo = true
		}
		if riesgo.Nivel(hs) == "alto" && !sandboxFlags.permitirRiesgo {
			fallos = append(fallos, fmt.Sprintf("%s tiene riesgo ALTO (si es a propósito: --permitir-riesgo)", mig.ID()))
		}
	}
	if !hayRiesgo {
		linea(c, "  %s", sTenue.Render("sin hallazgos"))
	}

	var inicial *esquema.Esquema
	if len(s.Esquema) > 0 {
		var e esquema.Esquema
		if json.Unmarshal(s.Esquema, &e) == nil {
			inicial = &e
		}
	}
	final, err := m.EsquemaReal(ctx)
	if err != nil {
		return false, err
	}

	paso("3. Revertir lo nuevo")
	err = m.Bajar(ctx, invertir(nuevas), func(mig proyecto.Migracion, _ time.Duration, _ *esquema.Esquema, err error) {
		if err != nil {
			linea(c, "  %s %s %s", sError.Render("✗"), relleno(mig.ID(), 40), sError.Render(err.Error()))
			return
		}
		linea(c, "  %s %s", sAcento.Render("↩"), mig.ID())
	})
	if err != nil {
		fallos = append(fallos, fmt.Sprintf("el DOWN falla: %v (si el sandbox quedó a medias: marga sandbox descartar y marga sandbox crear)", err))
		return terminar()
	}
	if tras, err := m.EsquemaReal(ctx); err != nil {
		return false, err
	} else if inicial != nil {
		if dif := esquema.Comparar(*inicial, tras); len(dif) > 0 {
			linea(c, "  %s los DOWN no dejan la base como estaba al crear el sandbox:", sError.Render("✗"))
			for _, d := range dif {
				linea(c, "        %s", d)
			}
			fallos = append(fallos, fmt.Sprintf("los DOWN no deshacen todo (%s)", resumirLista(dif, 2)))
		} else {
			linea(c, "  %s", sTenue.Render("la base vuelve exactamente al estado en que se creó el sandbox"))
		}
	}

	paso("4. Aplicar otra vez")
	if err := aplicar(nuevas); err != nil {
		fallos = append(fallos, fmt.Sprintf("después de revertir no se vuelve a aplicar: %v", err))
		return terminar()
	}
	if real, err := m.EsquemaReal(ctx); err != nil {
		return false, err
	} else if dif := esquema.Comparar(final, real); len(dif) > 0 {
		fallos = append(fallos, fmt.Sprintf("al volver a aplicar, el esquema no es el mismo (%s)", resumirLista(dif, 2)))
	}
	return terminar()
}

// aplicarAlOrigen aplica las migraciones nuevas en el entorno del que salió el sandbox,
// solo si es personal. Devuelve true si quedaron aplicadas ahí.
func aplicarAlOrigen(ctx context.Context, c *cobra.Command, p *proyecto.Proyecto, s *proyecto.Sandbox, nuevas []proyecto.Migracion) (bool, error) {
	_, eo, err := p.Entorno(s.Origen)
	if err != nil {
		linea(c, "%s El entorno %s ya no existe: no se aplicó en ninguna base.", sAviso.Render("!"), s.Origen)
		return false, nil
	}
	if eo.Compartido || esProduccion(s.Origen) {
		linea(c, "%s %s es un entorno compartido: no lo toco desde aquí. Aplícalo con: marga up --env %s", sAviso.Render("!"), s.Origen, s.Origen)
		return false, nil
	}
	locales, err := p.Migraciones()
	if err != nil {
		return false, err
	}
	if eo, err = resolverRama(ctx, c, p, s.Origen, eo, locales); err != nil {
		return false, err
	}
	mo, err := migrador.Abrir(ctx, eo)
	if err != nil {
		return false, sugerencia.Con(fmt.Errorf("%s: %w", s.Origen, err), pruebaConexion(eo.Motor, s.Origen))
	}
	defer mo.Close()
	hist, err := mo.Historial(ctx)
	if err != nil {
		return false, err
	}
	var faltan []proyecto.Migracion
	for _, f := range migrador.Comparar(nuevas, hist) {
		if f.Situacion == migrador.Pendiente && f.Local != nil {
			faltan = append(faltan, *f.Local)
		}
	}
	if len(faltan) == 0 {
		return true, nil
	}
	if err := revisarDrift(ctx, c, mo, s.Origen); err != nil {
		return false, sugerencia.Con(fmt.Errorf("el sandbox sigue ahí: %w", err),
			"si los cambios de "+s.Origen+" son correctos, marga drift --aceptar --env "+s.Origen+"; si no, deshazlos, y repite marga sandbox aceptar")
	}
	linea(c, "\nAplicando %s en %s…", plural(len(faltan), "migración", "migraciones"), sNegri.Render(s.Origen))
	guardarSnapshotPrevio(ctx, p, mo, eo.ClaveSnapshots(s.Origen), locales, faltan[0])
	err = mo.Subir(ctx, faltan, autor(p), func(mig proyecto.Migracion, d time.Duration, snap *esquema.Esquema, err error) {
		if err != nil {
			linea(c, "  %s %s %s", sError.Render("✗"), mig.ID(), sError.Render(err.Error()))
			return
		}
		if snap != nil {
			_ = p.GuardarSnapshot(eo.ClaveSnapshots(s.Origen), mig.ID(), snap)
		}
		linea(c, "  %s %s %s", sAcento.Render("✓"), relleno(mig.ID(), 40), sTenue.Render(fmt.Sprintf("%dms", d.Milliseconds())))
	})
	if err != nil {
		return false, sugerencia.Con(fmt.Errorf("no se pudo aplicar en %s: %w", s.Origen, err),
			"el sandbox sigue ahí: revisa con marga drift --env "+s.Origen+", corrige y repite marga sandbox aceptar")
	}
	reportar(c, p, s.Origen, eo, mo, nil, nil)
	return true, nil
}

func init() {
	sandboxCrearCmd.Flags().StringVarP(&sandboxFlags.env, "env", "e", "", "entorno del que se toman las migraciones (por defecto dev)")
	sandboxCrearCmd.Flags().BoolVar(&sandboxFlags.seeds, "seeds", false, "también carga los datos de prueba (seeds/)")
	sandboxProbarCmd.Flags().BoolVar(&sandboxFlags.permitirRiesgo, "permitir-riesgo", false, "no falla por migraciones de riesgo ALTO")
	sandboxAceptarCmd.Flags().BoolVar(&sandboxFlags.permitirRiesgo, "permitir-riesgo", false, "no falla por migraciones de riesgo ALTO")
	sandboxAceptarCmd.Flags().BoolVar(&sandboxFlags.sinProbar, "sin-probar", false, "acepta sin volver a correr las pruebas")
	sandboxAceptarCmd.Flags().BoolVar(&sandboxFlags.sinAplicar, "sin-aplicar", false, "no aplica las migraciones en el entorno de origen")
	sandboxAceptarCmd.Flags().BoolVar(&sandboxFlags.push, "push", false, "después de aceptar, ejecuta marga push")
	sandboxDescartarCmd.Flags().BoolVar(&sandboxFlags.borrarMigr, "borrar-migraciones", false, "también borra las migraciones que se generaron en el sandbox")
	sandboxLimpiarCmd.Flags().StringVarP(&sandboxFlags.env, "env", "e", "", "entorno cuyo servidor se limpia (por defecto dev)")
	sandboxLimpiarCmd.Flags().BoolVar(&sandboxFlags.si, "si", false, "no pide confirmación")
	sandboxLimpiarCmd.Flags().BoolVar(&sandboxFlags.simular, "simular", false, "solo muestra qué se borraría")
	sandboxCmd.AddCommand(sandboxCrearCmd, sandboxProbarCmd, sandboxAceptarCmd, sandboxDescartarCmd, sandboxLimpiarCmd)
}
