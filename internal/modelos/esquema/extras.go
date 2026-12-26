package esquema

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Comentarios, permisos, seguridad por filas, particiones y dominios (formato 3).

// Dominio es un tipo con reglas propias: CREATE DOMAIN en PostgreSQL, o un tipo alias
// (CREATE TYPE … FROM …) en SQL Server.
type Dominio struct {
	Nombre     string   `json:"nombre"`
	Base       string   `json:"base"` // "text", "numeric(10,2)"
	NoNulo     bool     `json:"no_nulo,omitempty"`
	Defecto    string   `json:"defecto,omitempty"`
	Checks     []Check  `json:"checks,omitempty"`
	Comentario string   `json:"comentario,omitempty"`
	Depende    []string `json:"depende,omitempty"`
}

// Clave: los dominios comparten espacio de nombres con los ENUM.
func (d Dominio) Clave() string { return "tipo:" + d.Nombre }

func (e Esquema) BuscarDominio(nombre string) *Dominio {
	for i := range e.Dominios {
		if e.Dominios[i].Nombre == nombre {
			return &e.Dominios[i]
		}
	}
	return nil
}

// Politica es una política de seguridad por filas (CREATE POLICY).
type Politica struct {
	Nombre      string   `json:"nombre"`
	Restrictiva bool     `json:"restrictiva,omitempty"`
	Comando     string   `json:"comando"` // ALL, SELECT, INSERT, UPDATE, DELETE
	Roles       []string `json:"roles"`   // "PUBLIC" es cualquiera
	Usando      string   `json:"usando,omitempty"`
	Revisando   string   `json:"revisando,omitempty"` // WITH CHECK
}

func (p Politica) igual(o Politica) bool {
	return p.Nombre == o.Nombre && p.Restrictiva == o.Restrictiva && p.Comando == o.Comando &&
		p.Usando == o.Usando && p.Revisando == o.Revisando && slices.Equal(p.Roles, o.Roles)
}

// Permiso es un privilegio de un rol sobre un objeto (GRANT). Los del dueño no se guardan.
type Permiso struct {
	Rol        string `json:"rol"` // como se escribe en GRANT; "PUBLIC" es cualquiera
	Privilegio string `json:"privilegio"`
	Columna    string `json:"columna,omitempty"`
	// Secuencia: el permiso es sobre la secuencia de una columna serial o identidad de la tabla.
	Secuencia string `json:"secuencia,omitempty"`
	Otorgable bool   `json:"otorgable,omitempty"` // WITH GRANT OPTION
	Denegado  bool   `json:"denegado,omitempty"`  // DENY (SQL Server)
}

func (p Permiso) describir(objeto string) string {
	if p.Secuencia != "" {
		objeto = p.Secuencia
	}
	if p.Columna != "" {
		objeto += "." + p.Columna
	}
	s := fmt.Sprintf("permiso %s en %s para %s", p.Privilegio, objeto, p.Rol)
	if p.Otorgable {
		s += " (y puede darlo a otros)"
	}
	if p.Denegado {
		s = strings.Replace(s, "permiso", "negación de", 1)
	}
	return s
}

// OrdenarPermisos los deja en un orden que no depende de la base.
func OrdenarPermisos(ps []Permiso) {
	sort.Slice(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		ka := []string{a.Secuencia, a.Rol, a.Columna, a.Privilegio}
		kb := []string{b.Secuencia, b.Rol, b.Columna, b.Privilegio}
		if c := slices.Compare(ka, kb); c != 0 {
			return c < 0
		}
		return !a.Denegado && b.Denegado
	})
}

// PermisosEntre dice cuáles hay que quitar y cuáles dar para pasar de `a` a `d`.
func PermisosEntre(a, d []Permiso) (quitar, dar []Permiso) {
	for _, p := range a {
		if !slices.Contains(d, p) {
			quitar = append(quitar, p)
		}
	}
	for _, p := range d {
		if !slices.Contains(a, p) {
			dar = append(dar, p)
		}
	}
	return
}

func compararPermisos(objeto string, a, d []Permiso) []string {
	var out []string
	quitar, dar := PermisosEntre(a, d)
	for _, p := range dar {
		out = append(out, "+ "+p.describir(objeto))
	}
	for _, p := range quitar {
		out = append(out, "- "+p.describir(objeto))
	}
	return out
}

func compararComentario(objeto, a, d string) []string {
	switch {
	case a == d:
		return nil
	case a == "":
		return []string{fmt.Sprintf("+ comentario en %s: %q", objeto, d)}
	case d == "":
		return []string{"- comentario en " + objeto}
	}
	return []string{fmt.Sprintf("~ comentario en %s: %q", objeto, d)}
}

// compararExtras: lo del formato 3 de una tabla. nueva: la tabla no existía (sus
// particiones ya se dicen al anunciarla).
func compararExtras(a, d Tabla, nueva bool) []string {
	var out []string
	t := d.Nombre
	if !nueva {
		switch {
		case a.ParticionDe == "" && d.ParticionDe != "":
			out = append(out, fmt.Sprintf("~ tabla %s: ahora es una partición de %s (%s)", t, d.ParticionDe, d.Limites))
		case a.ParticionDe != "" && d.ParticionDe == "":
			out = append(out, fmt.Sprintf("~ tabla %s: ya no es una partición de %s", t, a.ParticionDe))
		case a.ParticionDe != d.ParticionDe || a.Limites != d.Limites:
			out = append(out, fmt.Sprintf("~ partición %s: %s %s → %s %s", t, a.ParticionDe, a.Limites, d.ParticionDe, d.Limites))
		}
		if a.Particion != d.Particion {
			out = append(out, fmt.Sprintf("~ particiones de %s: %s → %s", t, oNada(a.Particion), oNada(d.Particion)))
		}
	}
	out = append(out, compararComentario("tabla "+t, a.Comentario, d.Comentario)...)
	colA := map[string]string{}
	for _, c := range a.Columnas {
		colA[c.Nombre] = c.Comentario
	}
	for _, c := range d.Columnas {
		out = append(out, compararComentario(t+"."+c.Nombre, colA[c.Nombre], c.Comentario)...)
	}
	if a.RLS != d.RLS {
		out = append(out, fmt.Sprintf("~ seguridad por filas de %s: %s", t, map[bool]string{true: "activada", false: "desactivada"}[d.RLS]))
	}
	if a.RLSForzada != d.RLSForzada {
		out = append(out, fmt.Sprintf("~ seguridad por filas de %s: %s al dueño", t, map[bool]string{true: "ahora se aplica", false: "ya no se aplica"}[d.RLSForzada]))
	}
	for _, p := range d.Politicas {
		pa := a.politica(p.Nombre)
		switch {
		case pa == nil:
			out = append(out, fmt.Sprintf("+ política %s en %s", p.Nombre, t))
		case !pa.igual(p):
			out = append(out, fmt.Sprintf("~ política %s en %s: cambió su definición", p.Nombre, t))
		}
	}
	for _, p := range a.Politicas {
		if d.politica(p.Nombre) == nil {
			out = append(out, fmt.Sprintf("- política %s en %s", p.Nombre, t))
		}
	}
	return append(out, compararPermisos(t, a.Permisos, d.Permisos)...)
}

func oNada(s string) string {
	if s == "" {
		return "(sin particiones)"
	}
	return s
}

func (t Tabla) politica(nombre string) *Politica {
	for i := range t.Politicas {
		if t.Politicas[i].Nombre == nombre {
			return &t.Politicas[i]
		}
	}
	return nil
}

// MismaPolitica: la tabla tiene la misma política, con la misma definición.
func (t Tabla) MismaPolitica(p Politica) bool {
	o := t.politica(p.Nombre)
	return o != nil && o.igual(p)
}

func compararDominios(a, d Esquema) []string {
	var out []string
	for _, dd := range d.Dominios {
		da := a.BuscarDominio(dd.Nombre)
		if da == nil {
			out = append(out, fmt.Sprintf("+ dominio %s (%s)", dd.Nombre, dd.Base))
			da = &Dominio{Nombre: dd.Nombre}
		} else {
			if da.Base != dd.Base {
				out = append(out, fmt.Sprintf("~ dominio %s: tipo %s → %s", dd.Nombre, da.Base, dd.Base))
			}
			if da.NoNulo != dd.NoNulo {
				out = append(out, fmt.Sprintf("~ dominio %s: %s", dd.Nombre, map[bool]string{true: "ahora es NOT NULL", false: "ahora acepta NULL"}[dd.NoNulo]))
			}
			if da.Defecto != dd.Defecto {
				out = append(out, fmt.Sprintf("~ dominio %s: default %q → %q", dd.Nombre, da.Defecto, dd.Defecto))
			}
			if !slices.Equal(da.Checks, dd.Checks) {
				out = append(out, fmt.Sprintf("~ dominio %s: cambiaron sus CHECK", dd.Nombre))
			}
		}
		out = append(out, compararComentario("dominio "+dd.Nombre, da.Comentario, dd.Comentario)...)
	}
	for _, da := range a.Dominios {
		if d.BuscarDominio(da.Nombre) == nil {
			out = append(out, "- dominio "+da.Nombre)
		}
	}
	return out
}

// completar3 toma de `actual` lo que el formato 2 no guardaba.
func completar3(viejo, actual Esquema) (Esquema, []string) {
	if viejo.Version >= 3 {
		return viejo, nil
	}
	var nuevos []string
	e := viejo
	e.Version = 3
	e.Tablas = make([]Tabla, 0, len(viejo.Tablas))
	for _, t := range viejo.Tablas {
		a := actual.Buscar(t.Nombre)
		if a == nil {
			e.Tablas = append(e.Tablas, t)
			continue
		}
		if a.ParticionDe != "" {
			// Antes se guardaba como una tabla suelta, con copias de las columnas e índices.
			nuevos = append(nuevos, "partición "+t.Nombre)
			e.Tablas = append(e.Tablas, *a)
			continue
		}
		coms := map[string]string{}
		for _, c := range a.Columnas {
			coms[c.Nombre] = c.Comentario
		}
		t.Columnas = slices.Clone(t.Columnas)
		for i := range t.Columnas {
			t.Columnas[i].Comentario = coms[t.Columnas[i].Nombre]
		}
		t.Comentario, t.Particion, t.RLS, t.RLSForzada = a.Comentario, a.Particion, a.RLS, a.RLSForzada
		t.Politicas, t.Permisos = a.Politicas, a.Permisos
		if a.Particion != "" {
			t.Indices = a.Indices // su definición decía "ON ONLY"
		}
		if x := compararExtras(Tabla{Nombre: t.Nombre}, *a, true); len(x) > 0 {
			nuevos = append(nuevos, fmt.Sprintf("comentarios, permisos o políticas de %s", t.Nombre))
		}
		e.Tablas = append(e.Tablas, t)
	}
	e.Dominios = slices.Clone(actual.Dominios)
	for _, d := range e.Dominios {
		nuevos = append(nuevos, "dominio "+d.Nombre)
	}
	e.Funciones, e.Vistas = slices.Clone(viejo.Funciones), slices.Clone(viejo.Vistas)
	for i := range e.Funciones {
		if a := actual.BuscarFuncion(e.Funciones[i].Clave()); a != nil {
			e.Funciones[i].Comentario, e.Funciones[i].Permisos = a.Comentario, a.Permisos
		}
	}
	for i := range e.Vistas {
		if a := actual.BuscarVista(e.Vistas[i].Nombre); a != nil {
			e.Vistas[i].Comentario, e.Vistas[i].Permisos = a.Comentario, a.Permisos
		}
	}
	return e, nuevos
}
