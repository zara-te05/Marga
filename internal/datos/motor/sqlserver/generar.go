package sqlserver

// Generar escribe el SQL de una migración de SQL Server comparando dos esquemas: el
// que dejó Marga (línea base) y el que tiene ahora la base de desarrollo.
//
// El orden evita los errores típicos de SQL Server:
//
//  1. quitar triggers, vistas, funciones y procedimientos que cambian o
//     desaparecen (y los que dependen de ellos, por si usan SCHEMABINDING);
//  2. quitar llaves foráneas, CHECK, índices, UNIQUE y llaves primarias que
//     cambian, o que usan una columna que cambia (ALTER COLUMN falla si un índice,
//     una llave o un DEFAULT depende de la columna);
//  3. quitar los DEFAULT de las columnas que cambian o se borran, y las columnas;
//  4. borrar tablas;
//  5. crear esquemas, tablas, columnas; ALTER COLUMN; DEFAULT; llaves primarias,
//     índices, UNIQUE, CHECK y llaves foráneas;
//  6. crear funciones, procedimientos y vistas (en orden de dependencias) y triggers.
//
// Las restricciones sin nombre (y todos los DEFAULT) tienen en cada base un nombre
// distinto que SQL Server inventó, así que para quitarlas se busca su nombre en el
// catálogo por tabla y columnas y se borra con SQL dinámico.
//
// El DOWN es el mismo algoritmo al revés. No detecta renombres (los ve como borrar
// + crear; para eso está sp_rename).

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Generar produce el UP (antes → despues) y el DOWN (despues → antes).
func Generar(antes, despues esquema.Esquema) esquema.Cambios {
	up, avisos := (&generador{}).sentencias(antes, despues)
	down, _ := (&generador{}).sentencias(despues, antes)
	return esquema.Cambios{Up: unir(up), Down: unir(down), Avisos: avisos}
}

var reGoRepetido = regexp.MustCompile(`(?m)^GO\n(?:GO\n)+`)

// unir junta las sentencias y limpia los GO de sobra (dos módulos seguidos dejan
// "GO\nGO", y el primero no necesita uno antes).
func unir(s []string) string {
	if len(s) == 0 {
		return ""
	}
	t := strings.Join(s, "\n") + "\n"
	t = reGoRepetido.ReplaceAllString(t, "GO\n")
	return strings.TrimPrefix(t, "GO\n")
}

type generador struct{ n int }

// quitarDinamico borra con SQL dinámico las restricciones de `tabla` que devuelve
// `desde` (un FROM … WHERE … sobre un catálogo con columna name).
func (g *generador) quitarDinamico(tabla, desde string) string {
	g.n++
	v := fmt.Sprintf("@marga%d", g.n)
	alter := strings.ReplaceAll("ALTER TABLE "+citarTabla(tabla)+" DROP CONSTRAINT ", "'", "''")
	return fmt.Sprintf("DECLARE %s nvarchar(max) = N'';\nSELECT %s = %s + N'%s' + QUOTENAME(name) + N';' %s;\nEXEC sp_executesql %s;", v, v, v, alter, desde, v)
}

func objeto(tabla string) string { return "OBJECT_ID(" + texto(citarTabla(tabla)) + ")" }

func (g *generador) quitarDefault(tabla, col string) string {
	return g.quitarDinamico(tabla, fmt.Sprintf("FROM sys.default_constraints WHERE parent_object_id = %s AND parent_column_id = COLUMNPROPERTY(%s, %s, 'ColumnId')",
		objeto(tabla), objeto(tabla), texto(col)))
}

func (g *generador) quitarPK(t esquema.Tabla) string {
	if t.PKNombre != "" {
		return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;", citarTabla(t.Nombre), citar(t.PKNombre))
	}
	return g.quitarDinamico(t.Nombre, "FROM sys.key_constraints WHERE type = 'PK' AND parent_object_id = "+objeto(t.Nombre))
}

func (g *generador) quitarFK(tabla string, f esquema.LlaveForanea) string {
	if f.Nombre != "" {
		return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;", citarTabla(tabla), citar(f.Nombre))
	}
	return g.quitarDinamico(tabla, fmt.Sprintf(`FROM sys.foreign_keys fk WHERE fk.is_system_named = 1 AND fk.parent_object_id = %s AND fk.referenced_object_id = %s
  AND (SELECT STRING_AGG(c.name, N',') WITHIN GROUP (ORDER BY fkc.constraint_column_id) FROM sys.foreign_key_columns fkc
       JOIN sys.columns c ON c.object_id = fkc.parent_object_id AND c.column_id = fkc.parent_column_id
       WHERE fkc.constraint_object_id = fk.object_id) = %s`, objeto(tabla), objeto(f.Tabla), texto(strings.Join(f.Columnas, ","))))
}

func (g *generador) quitarCheck(tabla string, c esquema.Check) string {
	if c.Nombre != "" {
		return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;", citarTabla(tabla), citar(c.Nombre))
	}
	return g.quitarDinamico(tabla, fmt.Sprintf("FROM sys.check_constraints WHERE is_system_named = 1 AND parent_object_id = %s AND definition = %s",
		objeto(tabla), texto(strings.TrimPrefix(c.Definicion, "CHECK "))))
}

func (g *generador) quitarIndice(tabla string, i esquema.Indice) string {
	switch {
	case !i.Restriccion:
		return fmt.Sprintf("DROP INDEX %s ON %s;", citar(i.Nombre), citarTabla(tabla))
	case i.Nombre != "":
		return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT %s;", citarTabla(tabla), citar(i.Nombre))
	}
	return g.quitarDinamico(tabla, fmt.Sprintf(`FROM sys.key_constraints kc WHERE kc.type = 'UQ' AND kc.is_system_named = 1 AND kc.parent_object_id = %s
  AND (SELECT STRING_AGG(c.name, N',') WITHIN GROUP (ORDER BY ic.key_ordinal) FROM sys.index_columns ic
       JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
       WHERE ic.object_id = kc.parent_object_id AND ic.index_id = kc.unique_index_id) = %s`,
		objeto(tabla), texto(strings.Join(columnasDe(i.Definicion), ","))))
}

func ponerIndice(tabla string, i esquema.Indice) string {
	if i.Restriccion {
		return fmt.Sprintf("ALTER TABLE %s ADD %s;", citarTabla(tabla), i.Definicion)
	}
	return i.Definicion + ";"
}

// ---------------------------------------------------------------- Columnas que usan

var reIdent = regexp.MustCompile(`\[(?:[^\]]|\]\])+\]|[A-Za-z_@#][A-Za-z0-9_@#$]*`)

// identificadores: los nombres que aparecen en una definición, sin corchetes y en
// minúsculas (SQL Server no distingue mayúsculas en los nombres, por lo general).
func identificadores(def string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reIdent.FindAllString(def, -1) {
		if strings.HasPrefix(m, "[") {
			m = strings.ReplaceAll(m[1:len(m)-1], "]]", "]")
		}
		out[strings.ToLower(m)] = true
	}
	return out
}

// columnasDe: las columnas de "UNIQUE (a, [b c] DESC)".
func columnasDe(def string) []string {
	i, j := strings.IndexByte(def, '('), strings.LastIndexByte(def, ')')
	if i < 0 || j < i {
		return nil
	}
	var out []string
	for _, p := range strings.Split(def[i+1:j], ",") {
		p = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(p), " DESC"))
		if strings.HasPrefix(p, "[") && strings.HasSuffix(p, "]") {
			p = strings.ReplaceAll(p[1:len(p)-1], "]]", "]")
		}
		out = append(out, p)
	}
	return out
}

func usaColumna(def, tabla string, cambian map[string]bool) bool {
	for id := range identificadores(def) {
		if cambian[strings.ToLower(tabla+"."+id)] {
			return true
		}
	}
	return false
}

func fkTocada(tabla string, f esquema.LlaveForanea, cambian, pkCae map[string]bool) bool {
	if pkCae[f.Tabla] {
		return true // la llave primaria a la que apunta se quita y se vuelve a poner
	}
	for _, c := range f.Columnas {
		if cambian[strings.ToLower(tabla+"."+c)] {
			return true
		}
	}
	for _, c := range f.RefColumnas {
		if cambian[strings.ToLower(f.Tabla+"."+c)] {
			return true
		}
	}
	return false
}

// alterada: la columna existe en los dos y cambia su tipo o su NULL (ALTER COLUMN),
// o es calculada y cambia (hay que borrarla y crearla otra vez).
func alterada(ca, cb esquema.Columna) bool { return ca.Tipo != cb.Tipo || ca.Nulo != cb.Nulo }

func tieneColumna(t esquema.Tabla, nombre string) bool {
	for _, c := range t.Columnas {
		if c.Nombre == nombre {
			return true
		}
	}
	return false
}

func claveFK(f esquema.LlaveForanea) string {
	return f.Nombre + "|" + strings.Join(f.Columnas, ",") + "|" + f.Tabla + "|" + strings.Join(f.RefColumnas, ",") + "|" + f.AlBorrar + "|" + f.AlActualizar
}

func nombresOrdenados(e esquema.Esquema) []string {
	out := make([]string, 0, len(e.Tablas))
	for _, t := range e.Tablas {
		out = append(out, t.Nombre)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- Diferencias

func (g *generador) sentencias(a, b esquema.Esquema) ([]string, []string) {
	var (
		quitarTriggers, quitarModulos, quitarFKs, quitarChecks []string
		quitarIdx, quitarPKs, quitarDefaults, quitarColumnas   []string
		quitarCalculadas                                       []string
		borrar, esquemas, crear, columnas, alterar             []string
		ponerDefaults, ponerPKs, ponerIdx, ponerChecks         []string
		ponerFKs, crearModulos, crearTriggers, avisos          []string
	)

	// Columnas que cambian (tabla.columna, en minúsculas), columnas calculadas que
	// hay que borrar y volver a crear, y tablas cuya llave primaria se rehace.
	cambian, recrear, pkCae := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, ta := range a.Tablas {
		tb := b.Buscar(ta.Nombre)
		if tb == nil {
			continue
		}
		cols := map[string]esquema.Columna{}
		for _, c := range tb.Columnas {
			cols[c.Nombre] = c
		}
		for _, c := range ta.Columnas {
			cb, ok := cols[c.Nombre]
			if !ok || !alterada(c, cb) {
				continue
			}
			k := strings.ToLower(ta.Nombre + "." + c.Nombre)
			cambian[k] = true
			if esCalculada(c) || esCalculada(cb) {
				recrear[k] = true
			}
		}
	}
	// Una columna calculada que usa una columna que cambia también se rehace: si no,
	// SQL Server no deja hacer el ALTER COLUMN (y lo mismo con las que usan a esa).
	for otra := true; otra; {
		otra = false
		for _, ta := range a.Tablas {
			tb := b.Buscar(ta.Nombre)
			if tb == nil {
				continue
			}
			for _, c := range ta.Columnas {
				k := strings.ToLower(ta.Nombre + "." + c.Nombre)
				if esCalculada(c) && !recrear[k] && tieneColumna(*tb, c.Nombre) && usaColumna(strings.TrimPrefix(c.Tipo, "AS "), ta.Nombre, cambian) {
					recrear[k], cambian[k], otra = true, true, true
				}
			}
		}
	}
	for _, ta := range a.Tablas {
		tb := b.Buscar(ta.Nombre)
		if tb == nil {
			continue
		}
		if strings.Join(ta.PK, ",") != strings.Join(tb.PK, ",") {
			pkCae[ta.Nombre] = true
		}
		for _, c := range ta.PK {
			if cambian[strings.ToLower(ta.Nombre+"."+c)] {
				pkCae[ta.Nombre] = true
			}
		}
	}

	// ---- Tablas que desaparecen o cambian
	var borradas []string
	tocadas := map[string]bool{} // tablas con columnas que cambian o se borran
	for _, n := range nombresOrdenados(a) {
		ta, tb := a.Buscar(n), b.Buscar(n)
		if tb == nil {
			borradas = append(borradas, citarTabla(n))
			avisos = append(avisos, fmt.Sprintf("Se borra la tabla %s y todos sus datos. Si la renombraste, usa sp_rename.", n))
			// Sus llaves foráneas primero: otra tabla que se borra puede ser su destino.
			for _, f := range ta.FKs {
				quitarFKs = append(quitarFKs, g.quitarFK(n, f))
			}
			continue
		}
		fkB := map[string]bool{}
		for _, f := range tb.FKs {
			fkB[claveFK(f)] = true
		}
		for _, f := range ta.FKs {
			if !fkB[claveFK(f)] || fkTocada(n, f, cambian, pkCae) {
				quitarFKs = append(quitarFKs, g.quitarFK(n, f))
			}
		}
		chkB := map[string]bool{}
		for _, c := range tb.Checks {
			chkB[c.Clave()+"|"+c.Definicion] = true
		}
		for _, c := range ta.Checks {
			if !chkB[c.Clave()+"|"+c.Definicion] || usaColumna(c.Definicion, n, cambian) {
				quitarChecks = append(quitarChecks, g.quitarCheck(n, c))
			}
		}
		idxB := map[string]bool{}
		for _, i := range tb.Indices {
			idxB[i.Clave()+"|"+i.Definicion] = true
		}
		for _, i := range ta.Indices {
			if !idxB[i.Clave()+"|"+i.Definicion] || usaColumna(i.Definicion, n, cambian) {
				quitarIdx = append(quitarIdx, g.quitarIndice(n, i))
			}
		}
		if pkCae[n] && len(ta.PK) > 0 {
			quitarPKs = append(quitarPKs, g.quitarPK(*ta))
		}

		// Columnas que se borran, o cuyo DEFAULT hay que quitar antes de cambiarlas.
		colB := map[string]esquema.Columna{}
		for _, c := range tb.Columnas {
			colB[c.Nombre] = c
		}
		for _, c := range ta.Columnas {
			cb, sigue := colB[c.Nombre]
			rehacer := sigue && recrear[strings.ToLower(n+"."+c.Nombre)]
			if c.Defecto != "" && (!sigue || rehacer || cb.Defecto != c.Defecto || alterada(c, cb)) {
				quitarDefaults = append(quitarDefaults, g.quitarDefault(n, c.Nombre))
			}
			if !sigue || rehacer {
				// Las calculadas primero: pueden usar otra columna que también se borra.
				s := fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", citarTabla(n), citar(c.Nombre))
				if esCalculada(c) {
					quitarCalculadas = append(quitarCalculadas, s)
				} else {
					quitarColumnas = append(quitarColumnas, s)
				}
			}
			if !sigue || alterada(c, cb) {
				tocadas[esquema.ClaveTabla(n)] = true
			}
			if !sigue {
				avisos = append(avisos, fmt.Sprintf("Se borra la columna %s.%s y sus datos. Si la renombraste, usa sp_rename.", n, c.Nombre))
			}
		}
	}
	if len(borradas) > 0 {
		borrar = append(borrar, "DROP TABLE "+strings.Join(borradas, ", ")+";")
	}

	// ---- Esquemas que se necesitan (SQL Server no los crea solo)
	for _, e := range esquemasNuevos(a, b) {
		esquemas = append(esquemas, fmt.Sprintf("IF SCHEMA_ID(%s) IS NULL EXEC(%s);", texto(e), texto("CREATE SCHEMA "+citar(e))))
	}

	// ---- Tablas nuevas y cambios en las que siguen
	for _, n := range nombresOrdenados(b) {
		ta, tb := a.Buscar(n), b.Buscar(n)
		if ta == nil {
			crear = append(crear, crearTabla(*tb, false))
			for _, i := range tb.Indices {
				if !i.Restriccion {
					ponerIdx = append(ponerIdx, ponerIndice(n, i))
				}
			}
			for _, f := range tb.FKs {
				ponerFKs = append(ponerFKs, fmt.Sprintf("ALTER TABLE %s ADD %s;", citarTabla(n), defFK(f)))
			}
			continue
		}
		cols, alt, defs, avs := cambiosColumnas(*ta, *tb, recrear)
		columnas = append(columnas, cols...)
		alterar = append(alterar, alt...)
		ponerDefaults = append(ponerDefaults, defs...)
		avisos = append(avisos, avs...)

		if pkCae[n] && len(tb.PK) > 0 {
			ponerPKs = append(ponerPKs, fmt.Sprintf("ALTER TABLE %s ADD %s;", citarTabla(n), defPK(*tb)))
		}
		idxA := map[string]bool{}
		for _, i := range ta.Indices {
			idxA[i.Clave()+"|"+i.Definicion] = true
		}
		for _, i := range tb.Indices {
			if !idxA[i.Clave()+"|"+i.Definicion] || usaColumna(i.Definicion, n, cambian) {
				ponerIdx = append(ponerIdx, ponerIndice(n, i))
			}
		}
		chkA := map[string]bool{}
		for _, c := range ta.Checks {
			chkA[c.Clave()+"|"+c.Definicion] = true
		}
		for _, c := range tb.Checks {
			if !chkA[c.Clave()+"|"+c.Definicion] || usaColumna(c.Definicion, n, cambian) {
				ponerChecks = append(ponerChecks, fmt.Sprintf("ALTER TABLE %s ADD %s;", citarTabla(n), defCheck(c)))
			}
		}
		fkA := map[string]bool{}
		for _, f := range ta.FKs {
			fkA[claveFK(f)] = true
		}
		for _, f := range tb.FKs {
			if !fkA[claveFK(f)] || fkTocada(n, f, cambian, pkCae) {
				ponerFKs = append(ponerFKs, fmt.Sprintf("ALTER TABLE %s ADD %s;", citarTabla(n), defFK(f)))
			}
		}
	}

	// ---- Funciones, procedimientos y vistas
	quitar, crearM := modulosQueCambian(a, b, tocadas, tiposTablaQueCambian(a, b))
	for i := len(quitar) - 1; i >= 0; i-- { // primero lo que depende de otros
		quitarModulos = append(quitarModulos, quitar[i].quitar)
	}
	rehechas := map[string]bool{}
	rehechos := map[string]bool{}
	for _, m := range quitar {
		rehechos[m.clave] = true
		if m.vista != nil {
			rehechas[m.vista.Nombre] = true
		}
	}
	for _, m := range crearM {
		crearModulos = append(crearModulos, m.crear)
	}

	// ---- Triggers (se van solos con su tabla o su vista)
	borradaEnB := map[string]bool{}
	for _, t := range a.Tablas {
		if b.Buscar(t.Nombre) == nil {
			borradaEnB[t.Nombre] = true
		}
	}
	for _, ta := range a.Triggers {
		tb := b.BuscarTrigger(ta.Etiqueta())
		if (tb == nil || !esquema.MismoTrigger(ta, *tb)) && !borradaEnB[ta.Tabla] && !rehechas[ta.Tabla] {
			quitarTriggers = append(quitarTriggers, "DROP TRIGGER IF EXISTS "+citarTabla(mismoEsquema(ta.Tabla, ta.Nombre))+";")
		}
	}
	for _, tb := range b.Triggers {
		ta := a.BuscarTrigger(tb.Etiqueta())
		if ta == nil || !esquema.MismoTrigger(*ta, tb) || rehechas[tb.Tabla] {
			s := lote(tb.Definicion)
			if tb.Desactivado {
				s += "\n" + desactivarTrigger(tb)
			}
			crearTriggers = append(crearTriggers, s)
		}
	}

	// SQL Server resuelve las columnas de un CHECK al compilar el lote: si usa una
	// columna que este mismo script agrega, falla con "Invalid column name". Por eso los
	// CHECK van en un lote aparte (los índices y las llaves no tienen ese problema).
	if len(ponerChecks) > 0 {
		ponerChecks = append([]string{"GO"}, ponerChecks...)
	}

	x := planificarExtras(a, b, rehechos, recrear)
	avisos = append(avisos, x.avisos...)
	y := planificarOtros(a, b, tocadas, rehechos)
	avisos = append(avisos, y.avisos...)

	var todo []string
	for _, grupo := range [][]string{
		y.quitarPoliticas, quitarTriggers, quitarModulos, y.quitarTiposTabla, quitarFKs, quitarChecks, quitarIdx, quitarPKs, quitarDefaults,
		quitarCalculadas, quitarColumnas, borrar,
		esquemas, x.crearTipos, y.antesDeTablas, crear, alterar, columnas, ponerDefaults, ponerPKs, ponerIdx, ponerChecks, ponerFKs,
		y.despuesDeTablas, crearModulos, crearTriggers, y.borrar, x.borrarTipos, y.ponerPoliticas, x.finales,
	} {
		todo = append(todo, grupo...)
	}
	return todo, avisos
}

// cambiosColumnas: ADD, ALTER COLUMN y DEFAULT de una tabla que sigue existiendo.
// (Los DROP COLUMN y los DEFAULT que se quitan van antes, en sentencias; los ADD,
// después de los ALTER COLUMN, porque una columna calculada nueva puede usar una
// columna que cambia.) recrear: las columnas calculadas que se borran y se crean otra vez.
func cambiosColumnas(ta, tb esquema.Tabla, recrear map[string]bool) (agregar, alterar, defaults, avisos []string) {
	n := citarTabla(ta.Nombre)
	colA := map[string]esquema.Columna{}
	for _, c := range ta.Columnas {
		colA[c.Nombre] = c
	}
	for _, c := range tb.Columnas {
		ca, existia := colA[c.Nombre]
		rehacer := existia && recrear[strings.ToLower(ta.Nombre+"."+c.Nombre)]
		if !existia || rehacer {
			agregar = append(agregar, fmt.Sprintf("ALTER TABLE %s ADD %s;", n, defColumna(c)))
			if !existia && !c.Nulo && c.Defecto == "" && c.Identidad == "" && !esCalculada(c) {
				avisos = append(avisos, fmt.Sprintf("%s.%s es NOT NULL sin DEFAULT: fallará en los entornos donde la tabla ya tenga filas.", ta.Nombre, c.Nombre))
			}
			if rehacer {
				avisos = append(avisos, fmt.Sprintf("La columna calculada %s.%s se borra y se vuelve a crear (queda al final de la tabla).", ta.Nombre, c.Nombre))
			}
			continue
		}
		if ca == c {
			continue
		}
		if ca.Identidad != c.Identidad {
			alterar = append(alterar, fmt.Sprintf("-- marga: SQL Server no puede cambiar el IDENTITY de %s.%s con ALTER COLUMN; hazlo a mano (columna nueva, copiar datos, sp_rename).", ta.Nombre, c.Nombre))
			avisos = append(avisos, fmt.Sprintf("El IDENTITY de %s.%s cambia y SQL Server no lo permite con ALTER COLUMN: hay que hacerlo a mano.", ta.Nombre, c.Nombre))
		}
		if alterada(ca, c) {
			alterar = append(alterar, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s %s;", n, citar(c.Nombre), tipoAlter(c)))
			if ca.Tipo != c.Tipo {
				avisos = append(avisos, fmt.Sprintf("Cambio de tipo en %s.%s (%s → %s): revisa que los datos existentes se puedan convertir.", ta.Nombre, c.Nombre, ca.Tipo, c.Tipo))
			}
			if ca.Nulo && !c.Nulo {
				avisos = append(avisos, fmt.Sprintf("%s.%s pasa a NOT NULL: fallará si hay filas con NULL en otros entornos.", ta.Nombre, c.Nombre))
			}
		}
		if c.Defecto != "" && (c.Defecto != ca.Defecto || alterada(ca, c)) {
			defaults = append(defaults, fmt.Sprintf("ALTER TABLE %s ADD DEFAULT %s FOR %s;", n, c.Defecto, citar(c.Nombre)))
		}
	}
	return
}

// esquemasNuevos: los esquemas (fuera de dbo) que usan los objetos de b y ningún
// objeto de a. No se borran en el DOWN: pueden tener otras cosas que Marga no ve.
func esquemasNuevos(a, b esquema.Esquema) []string {
	usados := func(e esquema.Esquema) map[string]bool {
		m := map[string]bool{}
		for _, t := range e.Tablas {
			m[esquemaDe(t.Nombre)] = true
		}
		for _, v := range e.Vistas {
			m[esquemaDe(v.Nombre)] = true
		}
		for _, f := range e.Funciones {
			m[esquemaDe(f.Nombre)] = true
		}
		return m
	}
	ya, nuevos := usados(a), usados(b)
	var out []string
	for e := range nuevos {
		if e != "dbo" && !ya[e] {
			out = append(out, e)
		}
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- Módulos

// mod es una función, un procedimiento o una vista, con lo que hace falta para
// ordenarlos por dependencias.
type mod struct {
	clave   string
	depende []string
	quitar  string
	crear   string
	vista   *esquema.Vista
}

func modulos(e esquema.Esquema) map[string]mod {
	out := map[string]mod{}
	for _, f := range e.Funciones {
		quitar := "DROP FUNCTION IF EXISTS " + citarTabla(f.Nombre) + ";"
		if f.Procedimiento {
			quitar = "DROP PROCEDURE IF EXISTS " + citarTabla(f.Nombre) + ";"
		}
		out[f.Clave()] = mod{clave: f.Clave(), depende: f.Depende, quitar: quitar, crear: lote(f.Definicion)}
	}
	for i := range e.Vistas {
		v := e.Vistas[i]
		crear := lote(v.Definicion)
		for _, ix := range v.Indices {
			crear += "\n" + ix.Definicion + ";"
		}
		out[v.Clave()] = mod{clave: v.Clave(), depende: v.Depende, quitar: "DROP VIEW IF EXISTS " + citarTabla(v.Nombre) + ";", crear: crear, vista: &v}
	}
	return out
}

func mismoModulo(a, b esquema.Esquema, clave string) bool {
	if fa := a.BuscarFuncion(clave); fa != nil {
		fb := b.BuscarFuncion(clave)
		return fb != nil && fa.Definicion == fb.Definicion
	}
	n := strings.TrimPrefix(clave, "vista:")
	va, vb := a.BuscarVista(n), b.BuscarVista(n)
	return va != nil && vb != nil && esquema.MismaVista(*va, *vb)
}

// modulosQueCambian: los de a que hay que quitar (en orden de creación: el que
// llama va después del llamado) y los de b que hay que crear (en el mismo orden).
// Si uno se rehace, también los que dependen de él; y los que usan una tabla con
// columnas que cambian o se borran (`tocadas`). Con SCHEMABINDING, SQL Server no
// deja cambiar lo que usan mientras existan.
func modulosQueCambian(a, b esquema.Esquema, tocadas, tiposTabla map[string]bool) (quitar, crear []mod) {
	ma, mb := modulos(a), modulos(b)
	rehacer := map[string]bool{}
	for k, m := range ma {
		if !mismoModulo(a, b, k) {
			rehacer[k] = true
			continue
		}
		for _, d := range m.depende {
			if tocadas[d] {
				rehacer[k] = true
			}
		}
		for n := range tiposTabla {
			if esquema.Menciona(m.crear, n[strings.LastIndex(n, ".")+1:]) {
				rehacer[k] = true
			}
		}
	}
	for cambio := true; cambio; {
		cambio = false
		for k, m := range ma {
			if rehacer[k] {
				continue
			}
			for _, d := range m.depende {
				if rehacer[d] {
					rehacer[k], cambio = true, true
					break
				}
			}
		}
	}
	var qa, cb []mod
	for k := range rehacer {
		qa = append(qa, ma[k])
		if m, ok := mb[k]; ok {
			cb = append(cb, m)
		}
	}
	for k, m := range mb {
		if _, existia := ma[k]; !existia {
			cb = append(cb, m)
		}
	}
	return ordenarModulos(qa), ordenarModulos(cb)
}

// ordenarModulos: primero los que no usan otros de la lista (y por clave, para que
// la salida sea estable).
func ordenarModulos(ms []mod) []mod {
	sort.Slice(ms, func(i, j int) bool { return ms[i].clave < ms[j].clave })
	pendiente := map[string]bool{}
	for _, m := range ms {
		pendiente[m.clave] = true
	}
	var out []mod
	for len(out) < len(ms) {
		avanzo := false
		for _, m := range ms {
			if !pendiente[m.clave] {
				continue
			}
			listo := true
			for _, d := range m.depende {
				if d != m.clave && pendiente[d] {
					listo = false
				}
			}
			if listo {
				out = append(out, m)
				pendiente[m.clave] = false
				avanzo = true
			}
		}
		if !avanzo { // ciclo (no debería pasar): el resto en orden de clave
			for _, m := range ms {
				if pendiente[m.clave] {
					out = append(out, m)
					pendiente[m.clave] = false
				}
			}
		}
	}
	return out
}
