package postgres

import (
	"slices"
	"strings"

	"github.com/lib/pq"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// El esquema guarda los nombres como están en la base (Clientes, order). Para escribir SQL
// hay que ponerles comillas si las necesitan: sin ellas, PostgreSQL lee Clientes como
// clientes, y order como una palabra reservada.

// Palabras que quote_ident pone entre comillas (PostgreSQL 16).
var reservadas = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`
	all analyse analyze and any array as asc asymmetric authorization between bigint binary bit boolean both
	case cast char character check coalesce collate collation column concurrently constraint create cross
	current_catalog current_date current_role current_schema current_time current_timestamp current_user dec
	decimal default deferrable desc distinct do else end except exists extract false fetch float for foreign
	freeze from full grant greatest group grouping having ilike in initially inner inout int integer intersect
	interval into is isnull join json_array json_arrayagg json_object json_objectagg lateral leading least left
	like limit localtime localtimestamp national natural nchar none normalize not notnull null nullif numeric
	offset on only or order out outer overlaps overlay placing position precision primary real references
	returning right row select session_user setof similar smallint some substring symmetric system_user table
	tablesample then time timestamp to trailing treat trim true union unique user using values varchar variadic
	verbose when where window with xmlattributes xmlconcat xmlelement xmlexists xmlforest xmlnamespaces
	xmlparse xmlpi xmlroot xmlserialize xmltable`) {
		reservadas[p] = true
	}
}

// citarUno pone comillas a un nombre si las necesita. Si ya las trae, lo deja igual.
func citarUno(n string) string {
	if len(n) > 1 && n[0] == '"' && n[len(n)-1] == '"' {
		return n
	}
	simple := n != "" && !reservadas[n]
	for i, r := range n {
		if !(r == '_' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			simple = false
		}
	}
	if simple || n == "" {
		return n
	}
	return pq.QuoteIdentifier(n)
}

// citar es citarUno para "nombre" o "esquema.nombre".
func citar(n string) string {
	if e, t, ok := strings.Cut(n, "."); ok && !strings.HasPrefix(n, "\"") {
		return citarUno(e) + "." + citarUno(t)
	}
	return citarUno(n)
}

func citarLista(ns []string) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = citarUno(n)
	}
	return out
}

// citarClave: "columna:Clientes.id", "funcion:f(integer)", "vista:x"…
func citarClave(k string) string {
	tipo, n, _ := strings.Cut(k, ":")
	switch tipo {
	case "columna":
		i := strings.LastIndex(n, ".")
		return tipo + ":" + citar(n[:max(i, 0)]) + "." + citarUno(n[i+1:])
	case "funcion", "procedimiento":
		f, args, _ := strings.Cut(n, "(")
		return tipo + ":" + citarUno(f) + "(" + args
	}
	return tipo + ":" + citar(n)
}

func citarClaves(ks []string) []string {
	var out []string
	for _, k := range ks {
		out = append(out, citarClave(k))
	}
	return out
}

func citarPermisos(ps []esquema.Permiso) []esquema.Permiso {
	ps = slices.Clone(ps)
	for i := range ps {
		ps[i].Columna = citarUno(ps[i].Columna)
	}
	return ps
}

func citarIndices(is []esquema.Indice) []esquema.Indice {
	is = slices.Clone(is)
	for i := range is {
		is[i].Nombre = citarUno(is[i].Nombre)
	}
	return is
}

// citado devuelve una copia del esquema con todos los nombres listos para escribirse en SQL.
// Los tipos, las expresiones y las definiciones ya vienen así de PostgreSQL.
func citado(e esquema.Esquema) esquema.Esquema {
	e.Tablas, e.Tipos, e.Funciones = slices.Clone(e.Tablas), slices.Clone(e.Tipos), slices.Clone(e.Funciones)
	e.Vistas, e.Triggers = slices.Clone(e.Vistas), slices.Clone(e.Triggers)
	for i := range e.Tablas {
		e.Tablas[i] = tablaCitada(e.Tablas[i])
	}
	for i := range e.Tipos {
		e.Tipos[i].Nombre = citar(e.Tipos[i].Nombre)
	}
	for i := range e.Funciones {
		f := &e.Funciones[i]
		f.Nombre, f.Depende, f.Permisos = citarUno(f.Nombre), citarClaves(f.Depende), citarPermisos(f.Permisos)
	}
	for i := range e.Vistas {
		v := &e.Vistas[i]
		v.Nombre, v.Depende, v.Permisos = citar(v.Nombre), citarClaves(v.Depende), citarPermisos(v.Permisos)
		v.Indices = citarIndices(v.Indices)
	}
	for i := range e.Triggers {
		t := &e.Triggers[i]
		t.Nombre, t.Tabla = citarUno(t.Nombre), citar(t.Tabla)
		if t.Funcion != "" {
			t.Funcion = citarClave(t.Funcion)
		}
	}
	return e
}

func tablaCitada(t esquema.Tabla) esquema.Tabla {
	t.Nombre, t.ParticionDe, t.PKNombre = citar(t.Nombre), citar(t.ParticionDe), citarUno(t.PKNombre)
	t.PK, t.Permisos, t.Indices = citarLista(t.PK), citarPermisos(t.Permisos), citarIndices(t.Indices)
	t.Columnas, t.FKs, t.Checks = slices.Clone(t.Columnas), slices.Clone(t.FKs), slices.Clone(t.Checks)
	for i := range t.Columnas {
		t.Columnas[i].Nombre = citarUno(t.Columnas[i].Nombre)
	}
	for i := range t.FKs {
		f := &t.FKs[i]
		f.Nombre, f.Tabla = citarUno(f.Nombre), citar(f.Tabla)
		f.Columnas, f.RefColumnas = citarLista(f.Columnas), citarLista(f.RefColumnas)
	}
	for i := range t.Checks {
		t.Checks[i].Nombre = citarUno(t.Checks[i].Nombre)
	}
	return t
}

func sinComillas(n string) string {
	if len(n) > 1 && n[0] == '"' && n[len(n)-1] == '"' {
		return strings.ReplaceAll(n[1:len(n)-1], "\"\"", "\"")
	}
	return n
}
