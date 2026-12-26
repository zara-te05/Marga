package escritorio

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/internal/modelos/riesgo"
)

type resumenEntorno struct {
	Nombre     string `json:"nombre"`
	Motor      string `json:"motor"`
	URL        string `json:"url"` // sin la contraseña
	Personal   bool   `json:"personal"`
	Produccion bool   `json:"produccion"`
}

func (s *Servidor) resumen(nombre string, e proyecto.Entorno) resumenEntorno {
	return resumenEntorno{nombre, e.Motor, e.URLOculta(), s.op.EsPersonal(nombre, e), s.op.EsProduccion(nombre)}
}

func (s *Servidor) verProyecto(w http.ResponseWriter, _ *http.Request, p *proyecto.Proyecto) error {
	es, err := p.Entornos()
	if err != nil {
		return err
	}
	entornos := []resumenEntorno{}
	for _, n := range proyecto.NombresEntornos(es) {
		entornos = append(entornos, s.resumen(n, es[n]))
	}
	// Primero los personales (donde se trabaja) y al final producción.
	rango := func(r resumenEntorno) int {
		switch {
		case r.Personal:
			return 0
		case !r.Produccion:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(entornos, func(a, b resumenEntorno) int { return rango(a) - rango(b) })
	locales, err := p.TodasLasMigraciones()
	if err != nil {
		return err
	}
	type capa struct {
		ID     string `json:"id"`
		Clase  string `json:"clase"`
		Lineas int    `json:"lineas"`
	}
	capas := []capa{}
	for _, l := range locales {
		capas = append(capas, capa{l.ID(), claseDe(l.Up), strings.Count(strings.TrimSpace(l.Up), "\n") + 1})
	}
	sandbox, err := verSandbox(p)
	if err != nil {
		return err
	}
	archivos, err := listarArchivos(p)
	if err != nil {
		return err
	}
	return bien(w, map[string]any{"nombre": nombreDe(p), "ruta": p.Raiz, "motor": p.Config.Motor,
		"servidor": p.Config.Servidor, "vinculado": p.Config.Servidor != "" && p.Config.RepoID != 0,
		"entornos": entornos, "archivos": archivos, "migraciones": capas, "sandbox": sandbox})
}

// conectar abre la base del entorno (?entorno= o el que se pida). falta: la rama todavía no tiene base.
func (s *Servidor) conectar(ctx context.Context, p *proyecto.Proyecto, nombre string) (m *migrador.Migrador, e proyecto.Entorno, falta string, err error) {
	es, err := p.Entornos()
	if err != nil {
		return nil, e, "", err
	}
	e, ok := es[nombre]
	if !ok {
		return nil, e, "", errEstado{errors.New("el entorno " + nombre + " no existe"), http.StatusNotFound}
	}
	if e, falta, err = s.op.Resolver(p, nombre, e); err != nil || falta != "" {
		return nil, e, falta, err
	}
	m, err = migrador.Abrir(ctx, e)
	return m, e, "", err
}

// abierta es conectar para lo que no puede seguir sin base.
func (s *Servidor) abierta(ctx context.Context, p *proyecto.Proyecto, nombre string) (*migrador.Migrador, proyecto.Entorno, error) {
	m, e, falta, err := s.conectar(ctx, p, nombre)
	if err == nil && falta != "" {
		err = errEstado{errors.New(falta), http.StatusConflict}
	}
	return m, e, err
}

type filaMigracion struct {
	ID           string     `json:"id"`
	Situacion    string     `json:"situacion"`
	FueraDeOrden bool       `json:"fuera_de_orden"`
	Archivo      string     `json:"archivo"` // el .up.sql ("" si no existe)
	Riesgo       string     `json:"riesgo"`
	AplicadaEn   *time.Time `json:"aplicada_en"`
	AplicadaPor  string     `json:"aplicada_por"`
	DuracionMs   int        `json:"duracion_ms"`
}

func (s *Servidor) verEntorno(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	nombre := r.URL.Query().Get("entorno")
	locales, err := p.Migraciones()
	if err != nil {
		return err
	}
	m, e, falta, err := s.conectar(ctx, p, nombre)
	if err != nil {
		return err
	}
	var aplicadas []migrador.Aplicada
	drift, repetibles := []string{}, []map[string]string{}
	nuevaBase, conTablas := false, false
	if m != nil {
		defer m.Close()
		if aplicadas, err = m.Historial(ctx); err != nil {
			return err
		}
		cambios, real, nueva, err := m.Drift(ctx)
		if err != nil {
			return err
		}
		drift, nuevaBase = append(drift, cambios...), nueva
		conTablas = len(real.Tablas) > 0
		reps, err := p.Repetibles()
		if err != nil {
			return err
		}
		hechos, err := m.Scripts(ctx, migrador.TipoRepetible)
		if err != nil {
			return err
		}
		fs, _ := migrador.CompararScripts(reps, hechos)
		for _, f := range fs {
			repetibles = append(repetibles, map[string]string{"archivo": rutaRel(p, p.DirRepetibles(), f.Script.Archivo), "estado": string(f.Estado)})
		}
	}
	filas := []filaMigracion{}
	for _, f := range migrador.Comparar(locales, aplicadas) {
		x := filaMigracion{ID: f.ID(), Situacion: string(f.Situacion), FueraDeOrden: f.FueraDeOrden}
		if f.Local != nil {
			x.Archivo = rutaRel(p, p.DirMigraciones(), f.Local.ID()+".up.sql")
			x.Riesgo = riesgo.Nivel(riesgo.AnalizarMotor(e.Motor, f.Local.Up, f.Local.Down))
		}
		if f.Registro != nil {
			x.AplicadaEn, x.AplicadaPor, x.DuracionMs = &f.Registro.AplicadaEn, f.Registro.AplicadaPor, f.Registro.DuracionMs
		}
		filas = append(filas, x)
	}
	return bien(w, map[string]any{"entorno": s.resumen(nombre, e), "rama": e.RamaGit, "base": e.Base, "falta": falta,
		"migraciones": filas, "drift": drift, "linea_base_nueva": nuevaBase, "con_tablas": conTablas, "repetibles": repetibles})
}

func (s *Servidor) verEsquema(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m, _, err := s.abierta(ctx, p, r.URL.Query().Get("entorno"))
	if err != nil {
		return err
	}
	defer m.Close()
	e, err := m.EsquemaReal(ctx)
	if err != nil {
		return err
	}
	type columna struct {
		Nombre string `json:"nombre"`
		Tipo   string `json:"tipo"`
		PK     bool   `json:"pk"`
	}
	type llave struct {
		Columnas []string `json:"columnas"`
		Tabla    string   `json:"tabla"`
	}
	type objeto struct {
		Tipo     string    `json:"tipo"`
		Nombre   string    `json:"nombre"`
		DDL      string    `json:"ddl"`
		Columnas []columna `json:"columnas,omitempty"`
		FKs      []llave   `json:"fks,omitempty"`
	}
	objetos := []objeto{}
	for _, o := range e.Objetos(m.Motor()) {
		x := objeto{Tipo: o.Tipo, Nombre: o.Nombre, DDL: o.DDL}
		if t := e.Buscar(o.Nombre); o.Tipo == "tabla" && t != nil {
			for _, c := range t.Columnas {
				x.Columnas = append(x.Columnas, columna{c.Nombre, c.Tipo, slices.Contains(t.PK, c.Nombre)})
			}
			for _, f := range t.FKs {
				x.FKs = append(x.FKs, llave{f.Columnas, f.Tabla})
			}
		}
		objetos = append(objetos, x)
	}
	return bien(w, map[string]any{"motor": m.Motor().Nombre(), "objetos": objetos})
}

const limiteFilas = 500

func (s *Servidor) consulta(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	var b struct {
		Entorno, SQL string
		Guardar      bool
	}
	if err := leer(w, r, &b); err != nil {
		return err
	}
	if strings.TrimSpace(b.SQL) == "" {
		return errEstado{errors.New("no hay SQL que ejecutar"), http.StatusBadRequest}
	}
	// Sin límite de tiempo: cerrar la pestaña o Cancelar corta la consulta.
	m, e, err := s.abierta(r.Context(), p, b.Entorno)
	if err != nil {
		return err
	}
	defer m.Close()
	personal := s.op.EsPersonal(b.Entorno, e)
	if b.Guardar && !personal {
		return errEstado{errors.New(b.Entorno + " es compartido: aquí solo se puede consultar. Haz el cambio en tu base y conviértelo en una migración"), http.StatusForbidden}
	}
	inicio := time.Now()
	var res []migrador.Resultado
	if personal {
		res, err = m.Consultar(r.Context(), proyecto.Normalizar(b.SQL), b.Guardar, limiteFilas)
	} else {
		res, err = m.ConsultarSoloLectura(r.Context(), proyecto.Normalizar(b.SQL), limiteFilas)
	}
	if err != nil {
		return err
	}
	type tabla struct {
		Columnas []string    `json:"columnas"`
		Filas    [][]*string `json:"filas"` // null es NULL
		Total    int         `json:"total"`
	}
	tablas := []tabla{}
	for _, x := range res {
		t := tabla{Columnas: x.Columnas, Filas: [][]*string{}, Total: x.Total}
		for i, f := range x.Filas {
			fila := make([]*string, len(f))
			for j := range f {
				if !x.Nulos[i][j] {
					fila[j] = &f[j]
				}
			}
			t.Filas = append(t.Filas, fila)
		}
		tablas = append(tablas, t)
	}
	return bien(w, map[string]any{"resultados": tablas, "ms": time.Since(inicio).Milliseconds(), "guardado": b.Guardar})
}

// cambios muestra qué cambió en la base desde la última migración y el SQL que escribiría
// marga commit, con los renombres que la persona marcó.
func (s *Servidor) cambios(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	var b struct {
		Entorno   string
		Renombres []string
	}
	if err := leer(w, r, &b); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	m, e, err := s.abierta(ctx, p, b.Entorno)
	if err != nil {
		return err
	}
	defer m.Close()
	type renombre struct {
		Opcion  string `json:"opcion"`
		Texto   string `json:"texto"`
		Elegido bool   `json:"elegido"`
	}
	out := struct {
		Cambios   []string          `json:"cambios"`
		Renombres []renombre        `json:"renombres"`
		Clase     string            `json:"clase"`
		Up        string            `json:"up"`
		Down      string            `json:"down"`
		Avisos    []string          `json:"avisos"`
		Riesgo    []riesgo.Hallazgo `json:"riesgo"`
	}{[]string{}, []renombre{}, "", "", "", []string{}, []riesgo.Hallazgo{}}
	base, err := m.LineaBase(ctx)
	if err != nil {
		return err
	}
	if base == nil { // todavía no hay con qué comparar: verEntorno la crea
		return bien(w, out)
	}
	real, err := m.EsquemaReal(ctx)
	if err != nil {
		return err
	}
	out.Cambios = append(out.Cambios, esquema.Comparar(*base, real)...)
	if len(out.Cambios) == 0 {
		return bien(w, out)
	}
	var elegidos []esquema.Renombre
	for _, o := range b.Renombres {
		x, err := esquema.LeerRenombre(o, *base, real)
		if err != nil {
			return errEstado{err, http.StatusBadRequest}
		}
		elegidos = append(elegidos, x)
	}
	for _, x := range esquema.PosiblesRenombres(*base, real) {
		out.Renombres = append(out.Renombres, renombre{x.Opcion(), x.String(), slices.Contains(elegidos, x)})
	}
	// Las tablas primero, como en marga commit.
	slices.SortStableFunc(elegidos, func(a, b esquema.Renombre) int {
		peso := map[bool]int{true: 0, false: 1}
		return peso[a.Clase == esquema.RenombreTabla] - peso[b.Clase == esquema.RenombreTabla]
	})
	gen, err := motor.GenerarConRenombres(m.Motor(), *base, real, elegidos)
	if err != nil {
		return err
	}
	out.Clase = claseDe(gen.Up)
	out.Up, out.Down, out.Avisos = gen.Up, gen.Down, append(out.Avisos, gen.Avisos...)
	out.Riesgo = append(out.Riesgo, riesgo.AnalizarMotor(e.Motor, gen.Up, gen.Down)...)
	return bien(w, out)
}
