// Package esquema describe el esquema de una base de datos sin atarse a un motor:
// tablas, columnas, llaves, índices, CHECK, tipos ENUM, funciones, vistas y
// triggers; y cómo se comparan dos esquemas (drift). Leerlo de una base real y
// convertirlo en SQL es trabajo de cada motor (internal/datos/motor).
package esquema

import (
	"fmt"
	"sort"
	"strings"
)

type Columna struct {
	Nombre  string `json:"nombre"`
	Tipo    string `json:"tipo"`
	Nulo    bool   `json:"nulo"`
	Defecto string `json:"defecto,omitempty"`
	// Identidad: "a" = GENERATED ALWAYS AS IDENTITY, "d" = BY DEFAULT, "" = no es identidad.
	Identidad  string `json:"identidad,omitempty"`
	Comentario string `json:"comentario,omitempty"`
}

type Indice struct {
	Nombre     string `json:"nombre"`
	Unico      bool   `json:"unico"`
	Definicion string `json:"definicion"`
	// Restriccion: el índice pertenece a una restricción UNIQUE (no se borra con DROP INDEX).
	Restriccion bool `json:"restriccion,omitempty"`
}

// Clave identifica el índice dentro de su tabla: su nombre o, si no tiene (una
// restricción UNIQUE a la que SQL Server le inventó el nombre), su definición.
func (i Indice) Clave() string {
	if i.Nombre != "" {
		return i.Nombre
	}
	return "~" + i.Definicion
}

type LlaveForanea struct {
	Nombre      string   `json:"nombre"`
	Columnas    []string `json:"columnas"`
	Tabla       string   `json:"tabla"`
	RefColumnas []string `json:"ref_columnas"`
	AlBorrar    string   `json:"al_borrar,omitempty"`
	// AlActualizar: ON UPDATE (lo usa MySQL; PostgreSQL lo deja vacío).
	AlActualizar string `json:"al_actualizar,omitempty"`
}

type Tabla struct {
	Nombre   string         `json:"nombre"`
	Columnas []Columna      `json:"columnas"`
	PK       []string       `json:"pk"`
	PKNombre string         `json:"pk_nombre,omitempty"`
	FKs      []LlaveForanea `json:"fks"`
	Indices  []Indice       `json:"indices"`
	Checks   []Check        `json:"checks,omitempty"`

	Comentario string `json:"comentario,omitempty"`
	// Particion: "PARTITION BY RANGE (fecha)" (PostgreSQL) o la cláusula completa con sus
	// particiones (MySQL). En SQL Server, "ON esquema_de_particion (columna)".
	Particion string `json:"particion,omitempty"`
	// ParticionDe y Limites: esta tabla es una partición de otra (PostgreSQL). Sus columnas,
	// llaves e índices heredados no se guardan: son los de la tabla de la que forma parte.
	ParticionDe string `json:"particion_de,omitempty"`
	Limites     string `json:"limites,omitempty"` // "FOR VALUES FROM ('2026-01-01') TO ('2027-01-01')" o "DEFAULT"
	// Seguridad por filas (RLS, PostgreSQL).
	RLS        bool       `json:"rls,omitempty"`
	RLSForzada bool       `json:"rls_forzada,omitempty"` // también se aplica al dueño de la tabla
	Politicas  []Politica `json:"politicas,omitempty"`
	Permisos   []Permiso  `json:"permisos,omitempty"`
}

// Check es una restricción CHECK de una tabla.
type Check struct {
	Nombre     string `json:"nombre"`
	Definicion string `json:"definicion"` // "CHECK ((total >= (0)::numeric))", como lo da pg_get_constraintdef
}

// Clave identifica el CHECK dentro de su tabla: su nombre o, si no tiene (SQL
// Server le inventó uno distinto en cada base), su definición.
func (c Check) Clave() string {
	if c.Nombre != "" {
		return c.Nombre
	}
	return "~" + c.Definicion
}

// etiqueta: el nombre para mostrar ("sin nombre" si no tiene).
func etiqueta(nombre string) string {
	if nombre == "" {
		return "(sin nombre)"
	}
	return nombre
}

// VersionActual es la versión del formato JSON del esquema.
// 1 (o 0, sin el campo): solo tablas. 2: también CHECK, funciones, vistas, triggers y ENUM.
// 3: comentarios, permisos, seguridad por filas, particiones y dominios.
// 4: secuencias, sinónimos, tipos de tabla, particiones y políticas de SQL Server (Otros).
const VersionActual = 4

type Esquema struct {
	Version   int       `json:"version"`
	Motor     string    `json:"motor"`
	Tablas    []Tabla   `json:"tablas"`
	Tipos     []Enum    `json:"tipos"`
	Dominios  []Dominio `json:"dominios,omitempty"`
	Funciones []Funcion `json:"funciones"`
	Vistas    []Vista   `json:"vistas"`
	Triggers  []Trigger `json:"triggers"`
	Otros     []Otro    `json:"otros,omitempty"`
}

func (e Esquema) Buscar(nombre string) *Tabla {
	for i := range e.Tablas {
		if e.Tablas[i].Nombre == nombre {
			return &e.Tablas[i]
		}
	}
	return nil
}

// ---------------------------------------------------------------- Comparación

// Comparar describe en español qué cambió de `antes` a `despues`.
func Comparar(antes, despues Esquema) []string {
	var out []string
	nombres := map[string]bool{}
	for _, t := range antes.Tablas {
		nombres[t.Nombre] = true
	}
	for _, t := range despues.Tablas {
		nombres[t.Nombre] = true
	}
	orden := make([]string, 0, len(nombres))
	for n := range nombres {
		orden = append(orden, n)
	}
	sort.Strings(orden)

	for _, n := range orden {
		a, d := antes.Buscar(n), despues.Buscar(n)
		switch {
		case a == nil:
			if d.ParticionDe != "" {
				out = append(out, fmt.Sprintf("+ partición %s de %s (%s)", n, d.ParticionDe, d.Limites))
			} else {
				out = append(out, fmt.Sprintf("+ tabla %s (%d columnas)", n, len(d.Columnas)))
			}
			out = append(out, compararExtras(Tabla{Nombre: n}, *d, true)...)
			continue
		case d == nil:
			out = append(out, "- tabla "+n)
			continue
		}
		// Una tabla que se vuelve partición (o deja de serlo) conserva sus columnas e índices.
		if a.ParticionDe == "" && d.ParticionDe == "" || a.ParticionDe != "" && d.ParticionDe != "" {
			out = append(out, compararTabla(*a, *d)...)
		}
		out = append(out, compararExtras(*a, *d, false)...)
	}
	out = append(out, compararObjetos(antes, despues)...)
	return out
}

func compararTabla(a, d Tabla) []string {
	var out []string
	t := a.Nombre
	colA := map[string]Columna{}
	for _, c := range a.Columnas {
		colA[c.Nombre] = c
	}
	colD := map[string]bool{}
	for _, c := range d.Columnas {
		colD[c.Nombre] = true
		ca, ok := colA[c.Nombre]
		if !ok {
			out = append(out, fmt.Sprintf("+ columna %s.%s %s", t, c.Nombre, c.Tipo))
			continue
		}
		if ca.Tipo != c.Tipo {
			out = append(out, fmt.Sprintf("~ columna %s.%s: tipo %s → %s", t, c.Nombre, ca.Tipo, c.Tipo))
		}
		if ca.Nulo != c.Nulo {
			if c.Nulo {
				out = append(out, fmt.Sprintf("~ columna %s.%s: ahora acepta NULL", t, c.Nombre))
			} else {
				out = append(out, fmt.Sprintf("~ columna %s.%s: ahora es NOT NULL", t, c.Nombre))
			}
		}
		if ca.Identidad != c.Identidad {
			out = append(out, fmt.Sprintf("~ columna %s.%s: identidad cambió", t, c.Nombre))
		}
		if ca.Defecto != c.Defecto {
			out = append(out, fmt.Sprintf("~ columna %s.%s: default %q → %q", t, c.Nombre, ca.Defecto, c.Defecto))
		}
	}
	for _, c := range a.Columnas {
		if !colD[c.Nombre] {
			out = append(out, fmt.Sprintf("- columna %s.%s", t, c.Nombre))
		}
	}
	if strings.Join(a.PK, ",") != strings.Join(d.PK, ",") {
		out = append(out, fmt.Sprintf("~ llave primaria de %s: (%s) → (%s)", t, strings.Join(a.PK, ", "), strings.Join(d.PK, ", ")))
	}

	fkClave := func(f LlaveForanea) string {
		return strings.Join(f.Columnas, ",") + "→" + f.Tabla + "(" + strings.Join(f.RefColumnas, ",") + ") " + f.AlBorrar + " " + f.AlActualizar
	}
	fkA, fkD := map[string]LlaveForanea{}, map[string]LlaveForanea{}
	for _, f := range a.FKs {
		fkA[fkClave(f)] = f
	}
	for _, f := range d.FKs {
		fkD[fkClave(f)] = f
	}
	var fks []string
	for k, f := range fkD {
		if _, ok := fkA[k]; !ok {
			fks = append(fks, fmt.Sprintf("+ llave foránea %s(%s) → %s", t, strings.Join(f.Columnas, ", "), f.Tabla))
		}
	}
	for k, f := range fkA {
		if _, ok := fkD[k]; !ok {
			fks = append(fks, fmt.Sprintf("- llave foránea %s(%s) → %s", t, strings.Join(f.Columnas, ", "), f.Tabla))
		}
	}
	sort.Strings(fks) // los mapas no tienen orden: así la salida es estable
	out = append(out, fks...)

	idxA := map[string]string{}
	for _, i := range a.Indices {
		idxA[i.Clave()] = i.Definicion
	}
	idxD := map[string]bool{}
	for _, i := range d.Indices {
		idxD[i.Clave()] = true
		def, ok := idxA[i.Clave()]
		switch {
		case !ok && i.Nombre == "":
			out = append(out, fmt.Sprintf("+ %s en %s", i.Definicion, t))
		case !ok:
			out = append(out, fmt.Sprintf("+ índice %s en %s", i.Nombre, t))
		case def != i.Definicion:
			out = append(out, fmt.Sprintf("~ índice %s en %s cambió", i.Nombre, t))
		}
	}
	for _, i := range a.Indices {
		if !idxD[i.Clave()] {
			if i.Nombre == "" {
				out = append(out, fmt.Sprintf("- %s en %s", i.Definicion, t))
			} else {
				out = append(out, fmt.Sprintf("- índice %s en %s", i.Nombre, t))
			}
		}
	}

	chkA := map[string]string{}
	for _, c := range a.Checks {
		chkA[c.Clave()] = c.Definicion
	}
	chkD := map[string]bool{}
	for _, c := range d.Checks {
		chkD[c.Clave()] = true
		def, ok := chkA[c.Clave()]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("+ check %s en %s: %s", etiqueta(c.Nombre), t, c.Definicion))
		case def != c.Definicion:
			out = append(out, fmt.Sprintf("~ check %s en %s: %s → %s", c.Nombre, t, def, c.Definicion))
		}
	}
	for _, c := range a.Checks {
		if !chkD[c.Clave()] {
			if c.Nombre == "" {
				out = append(out, fmt.Sprintf("- check %s en %s: %s", etiqueta(c.Nombre), t, c.Definicion))
			} else {
				out = append(out, fmt.Sprintf("- check %s en %s", c.Nombre, t))
			}
		}
	}
	return out
}
