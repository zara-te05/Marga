package esquema

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Clases de renombre.
const (
	RenombreTabla   = "tabla"
	RenombreColumna = "columna"
	RenombreValor   = "valor" // un valor de un tipo ENUM (PostgreSQL)
)

// Renombre dice que algo cambió de nombre: sin esto, comparar dos esquemas solo ve
// que uno desaparece y otro aparece, y la migración borraría los datos.
type Renombre struct {
	Clase string
	// Padre: la tabla de la columna (con su nombre nuevo, si también se renombra) o el tipo del valor.
	Padre string
	De, A string
}

func (r Renombre) String() string {
	if r.Clase == RenombreTabla {
		return fmt.Sprintf("tabla %s → %s", r.De, r.A)
	}
	return fmt.Sprintf("%s %s.%s → %s", r.Clase, r.Padre, r.De, r.A)
}

// Opcion es el renombre como se escribe en marga commit --renombrar.
func (r Renombre) Opcion() string {
	switch r.Clase {
	case RenombreTabla:
		return r.De + "=" + r.A
	case RenombreValor:
		return "tipo:" + r.Padre + "." + r.De + "=" + r.A
	}
	return r.Padre + "." + r.De + "=" + r.A
}

// LeerRenombre entiende lo que se escribe en --renombrar, usando los dos esquemas
// para saber si "ventas.pedidos=…" es una tabla con su esquema o una columna:
//
//	clientes.tel=telefono          columna
//	clientes=personas              tabla
//	tipo:estado.nuevo=creado       valor de un ENUM
func LeerRenombre(s string, antes, despues Esquema) (Renombre, error) {
	de, a, ok := strings.Cut(s, "=")
	de, a = strings.TrimSpace(de), strings.TrimSpace(a)
	if !ok || de == "" || a == "" {
		return Renombre{}, fmt.Errorf("no entiendo el renombre %q: se escribe tabla.columna=nuevo_nombre", s)
	}
	if t, esTipo := strings.CutPrefix(de, "tipo:"); esTipo {
		// El valor puede llevar puntos: se busca el tipo que sea prefijo.
		for _, tipo := range antes.Tipos {
			v, es := strings.CutPrefix(t, tipo.Nombre+".")
			if !es || !slices.Contains(tipo.Valores, v) {
				continue
			}
			nuevo := despues.BuscarTipo(tipo.Nombre)
			if nuevo == nil || !slices.Contains(nuevo.Valores, a) || slices.Contains(nuevo.Valores, v) || slices.Contains(tipo.Valores, a) {
				return Renombre{}, fmt.Errorf("el tipo %s no cambió de %q a %q", tipo.Nombre, v, a)
			}
			return Renombre{Clase: RenombreValor, Padre: tipo.Nombre, De: v, A: a}, nil
		}
		return Renombre{}, fmt.Errorf("no existía el valor %q", t)
	}
	if antes.Buscar(de) != nil {
		if despues.Buscar(de) != nil || despues.Buscar(a) == nil || antes.Buscar(a) != nil {
			return Renombre{}, fmt.Errorf("la tabla %s no se renombró a %s: para eso %s ya no debe existir y %s debe ser nueva", de, a, de, a)
		}
		return Renombre{Clase: RenombreTabla, De: de, A: a}, nil
	}
	i := strings.LastIndex(de, ".")
	if i < 0 {
		return Renombre{}, fmt.Errorf("no existía la tabla %s", de)
	}
	tabla, col := de[:i], de[i+1:]
	a = strings.TrimPrefix(a, tabla+".")
	ta, td := antes.Buscar(tabla), despues.Buscar(tabla)
	if td == nil {
		return Renombre{}, fmt.Errorf("no existe la tabla %s", tabla)
	}
	if ta != nil && (!ta.tiene(col) || ta.tiene(a)) || td.tiene(col) || !td.tiene(a) {
		return Renombre{}, fmt.Errorf("la columna %s.%s no se renombró a %s: para eso %s ya no debe existir y %s debe ser nueva", tabla, col, a, col, a)
	}
	return Renombre{Clase: RenombreColumna, Padre: tabla, De: col, A: a}, nil
}

func (t Tabla) tiene(col string) bool {
	return slices.ContainsFunc(t.Columnas, func(c Columna) bool { return c.Nombre == col })
}

// PosiblesRenombres busca parejas "desaparece una, aparece otra igual". Es solo una
// sospecha (quien cambió la base es quien sabe): nunca se aplica sin confirmarla.
// Una pareja ambigua (dos columnas del mismo tipo que desaparecen) no se propone.
func PosiblesRenombres(antes, despues Esquema) []Renombre {
	var out []Renombre
	var viejas, nuevas []Tabla
	for _, t := range antes.Tablas {
		d := despues.Buscar(t.Nombre)
		if d == nil {
			viejas = append(viejas, t)
			continue
		}
		var quitadas, puestas []Columna
		for _, c := range t.Columnas {
			if !d.tiene(c.Nombre) {
				quitadas = append(quitadas, c)
			}
		}
		for _, c := range d.Columnas {
			if !t.tiene(c.Nombre) {
				puestas = append(puestas, c)
			}
		}
		parejas(quitadas, puestas, func(a, b Columna) bool {
			a.Nombre, b.Nombre, a.Comentario, b.Comentario = "", "", "", ""
			return a == b
		}, func(a, b Columna) {
			out = append(out, Renombre{Clase: RenombreColumna, Padre: t.Nombre, De: a.Nombre, A: b.Nombre})
		})
	}
	for _, t := range despues.Tablas {
		if antes.Buscar(t.Nombre) == nil {
			nuevas = append(nuevas, t)
		}
	}
	parejas(viejas, nuevas, func(a, b Tabla) bool {
		return a.ParticionDe == "" && b.ParticionDe == "" && slices.EqualFunc(a.Columnas, b.Columnas, func(x, y Columna) bool { return x.Nombre == y.Nombre && x.Tipo == y.Tipo && x.Nulo == y.Nulo })
	}, func(a, b Tabla) {
		out = append(out, Renombre{Clase: RenombreTabla, De: a.Nombre, A: b.Nombre})
	})
	for _, t := range antes.Tipos {
		d := despues.BuscarTipo(t.Nombre)
		if d == nil || len(d.Valores) != len(t.Valores) {
			continue
		}
		// Mismo número de valores y uno solo distinto, en la misma posición.
		dif := -1
		for i := range t.Valores {
			if t.Valores[i] != d.Valores[i] {
				if dif >= 0 {
					dif = -2
					break
				}
				dif = i
			}
		}
		if dif >= 0 {
			out = append(out, Renombre{Clase: RenombreValor, Padre: t.Nombre, De: t.Valores[dif], A: d.Valores[dif]})
		}
	}
	return out
}

// parejas llama a f con cada par (a, b) iguales que no tenga otro candidato.
func parejas[T any](as, bs []T, igual func(a, b T) bool, f func(a, b T)) {
	for _, a := range as {
		var con []T
		for _, b := range bs {
			if igual(a, b) {
				con = append(con, b)
			}
		}
		if len(con) != 1 {
			continue
		}
		n := 0
		for _, otra := range as {
			if igual(otra, con[0]) {
				n++
			}
		}
		if n == 1 {
			f(a, con[0])
		}
	}
}

// Renombrar devuelve el esquema como queda después de los renombres. Cambia los
// nombres en columnas, llaves, índices y CHECK, que el motor actualiza solo. Las
// vistas, funciones y triggers conservan su texto anterior: si usaban el nombre viejo
// serán distintos a los del destino y la migración los vuelve a crear.
func Renombrar(e Esquema, rs []Renombre) Esquema {
	tablas := make([]Tabla, len(e.Tablas))
	for i, t := range e.Tablas {
		t.Columnas, t.PK = slices.Clone(t.Columnas), slices.Clone(t.PK)
		t.FKs, t.Indices, t.Checks = slices.Clone(t.FKs), slices.Clone(t.Indices), slices.Clone(t.Checks)
		for j := range t.FKs {
			t.FKs[j].Columnas, t.FKs[j].RefColumnas = slices.Clone(t.FKs[j].Columnas), slices.Clone(t.FKs[j].RefColumnas)
		}
		t.Politicas, t.Permisos = slices.Clone(t.Politicas), slices.Clone(t.Permisos)
		tablas[i] = t
	}
	e.Tablas = tablas
	e.Triggers, e.Tipos = slices.Clone(e.Triggers), slices.Clone(e.Tipos)
	for _, r := range rs {
		switch r.Clase {
		case RenombreTabla:
			e.renombrarTabla(r)
		case RenombreColumna:
			e.renombrarColumna(r)
		case RenombreValor:
			e.renombrarValor(r)
		}
	}
	return e
}

func (e *Esquema) renombrarTabla(r Renombre) {
	re := reNombre(r.De)
	for i := range e.Tablas {
		t := &e.Tablas[i]
		for j := range t.FKs {
			if t.FKs[j].Tabla == r.De {
				t.FKs[j].Tabla = r.A
			}
		}
		if t.ParticionDe == r.De {
			t.ParticionDe = r.A
		}
		if t.Nombre != r.De {
			continue
		}
		t.Nombre = r.A
		for j := range t.Indices {
			t.Indices[j].Definicion = cambiarTablaDeIndice(t.Indices[j].Definicion, r.De, r.A, re)
		}
	}
	for i := range e.Triggers {
		if e.Triggers[i].Tabla == r.De {
			e.Triggers[i].Tabla = r.A
		}
	}
}

// cambiarTablaDeIndice cambia solo la tabla que va después de ON (el nombre del
// índice y sus columnas pueden llamarse igual que la tabla).
func cambiarTablaDeIndice(def, de, a string, re *regexp.Regexp) string {
	antes, resto, ok := strings.Cut(def, " ON ")
	if !ok {
		return def
	}
	i := strings.Index(resto, "(")
	if i < 0 {
		return def
	}
	return antes + " ON " + re.ReplaceAllString(resto[:i], "${1}"+escaparReemplazo(a)+"${2}") + resto[i:]
}

func (e *Esquema) renombrarColumna(r Renombre) {
	re := reNombre(r.De)
	cambiar := func(s string) string { return reemplazarNombre(s, re, r.A) }
	lista := func(xs []string) {
		for i := range xs {
			if xs[i] == r.De {
				xs[i] = r.A
			}
		}
	}
	for i := range e.Tablas {
		t := &e.Tablas[i]
		for j := range t.FKs {
			if t.FKs[j].Tabla == r.Padre {
				lista(t.FKs[j].RefColumnas)
			}
		}
		if t.Nombre != r.Padre {
			continue
		}
		lista(t.PK)
		for j := range t.Columnas {
			if t.Columnas[j].Nombre == r.De {
				t.Columnas[j].Nombre = r.A
			}
		}
		for j := range t.FKs {
			lista(t.FKs[j].Columnas)
		}
		for j := range t.Indices {
			d := t.Indices[j].Definicion
			if k := strings.Index(d, "("); k >= 0 {
				t.Indices[j].Definicion = d[:k] + cambiar(d[k:])
			}
		}
		for j := range t.Checks {
			t.Checks[j].Definicion = cambiar(t.Checks[j].Definicion)
		}
		if k := strings.Index(t.Particion, "("); k >= 0 { // la llave de partición
			t.Particion = t.Particion[:k] + cambiar(t.Particion[k:])
		}
		for j := range t.Politicas {
			t.Politicas[j].Usando, t.Politicas[j].Revisando = cambiar(t.Politicas[j].Usando), cambiar(t.Politicas[j].Revisando)
		}
		for j := range t.Permisos {
			if t.Permisos[j].Columna == r.De {
				t.Permisos[j].Columna = r.A
			}
		}
	}
}

func (e *Esquema) renombrarValor(r Renombre) {
	for i := range e.Tipos {
		if e.Tipos[i].Nombre != r.Padre {
			continue
		}
		vs := slices.Clone(e.Tipos[i].Valores)
		for j := range vs {
			if vs[j] == r.De {
				vs[j] = r.A
			}
		}
		e.Tipos[i].Valores = vs
	}
	lit := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'::" + r.Padre }
	re := regexp.MustCompile(regexp.QuoteMeta(lit(r.De)) + `($|[^A-Za-z0-9_$.])`)
	cambiar := func(s string) string { return re.ReplaceAllString(s, escaparReemplazo(lit(r.A))+"${1}") }
	for i := range e.Tablas {
		t := &e.Tablas[i]
		for j := range t.Columnas {
			t.Columnas[j].Defecto = cambiar(t.Columnas[j].Defecto)
		}
		for j := range t.Indices {
			t.Indices[j].Definicion = cambiar(t.Indices[j].Definicion)
		}
		for j := range t.Checks {
			t.Checks[j].Definicion = cambiar(t.Checks[j].Definicion)
		}
	}
}

// Invertir da los renombres de regreso, para el DOWN: al revés y en orden inverso.
// La tabla de una columna es la que tiene en ese momento.
func Invertir(rs []Renombre) []Renombre {
	out := make([]Renombre, 0, len(rs))
	for i := len(rs) - 1; i >= 0; i-- {
		r := rs[i]
		r.De, r.A = r.A, r.De
		out = append(out, r)
	}
	return out
}

func escaparReemplazo(s string) string { return strings.ReplaceAll(s, "$", "$$") }

// reNombre encuentra un identificador completo (no "tel" dentro de "telefono").
func reNombre(n string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(n) + `($|[^A-Za-z0-9_$])`)
}

// reemplazarNombre cambia un identificador fuera de las cadenas '…'. Se repite porque
// dos apariciones seguidas ("a,a") comparten el separador.
func reemplazarNombre(s string, re *regexp.Regexp, a string) string {
	partes := strings.Split(s, "'")
	for i := 0; i < len(partes); i += 2 {
		for range 2 {
			partes[i] = re.ReplaceAllString(partes[i], "${1}"+escaparReemplazo(a)+"${2}")
		}
	}
	return strings.Join(partes, "'")
}

// Menciona indica si un texto SQL usa el identificador, sin distinguir mayúsculas.
func Menciona(sql, nombre string) bool {
	return reNombre(strings.ToLower(nombre)).MatchString(strings.ToLower(sql))
}
