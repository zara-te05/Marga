package mysql

// Generar escribe el SQL de una migración de MySQL comparando dos esquemas: el que
// dejó Marga (línea base) y el que tiene ahora la base de desarrollo.
//
// El orden evita los errores típicos de MySQL:
//
//  1. quitar triggers, vistas y rutinas que cambian o desaparecen;
//  2. quitar llaves foráneas (también las de columnas que cambian de tipo: MySQL
//     no deja cambiar una columna que está en una llave foránea), CHECK e índices;
//  3. borrar tablas;
//  4. crear tablas (con sus índices: una columna AUTO_INCREMENT necesita índice
//     desde que nace), columnas, llave primaria, índices y CHECK;
//  5. poner las llaves foráneas;
//  6. crear rutinas, vistas (las internas primero) y triggers.
//
// El DOWN es el mismo algoritmo al revés. No detecta renombres (los ve como borrar
// + crear). MySQL no tiene CREATE OR REPLACE para funciones ni triggers, así que
// los que cambian se borran y se vuelven a crear.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Generar produce el UP (antes → despues) y el DOWN (despues → antes).
func Generar(antes, despues esquema.Esquema) esquema.Cambios {
	up, avisos := sentencias(antes, despues)
	down, _ := sentencias(despues, antes)
	return esquema.Cambios{Up: unir(up), Down: unir(down), Avisos: avisos}
}

func unir(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return strings.Join(s, "\n") + "\n"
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

func quitarFK(tabla string, f esquema.LlaveForanea) string {
	return fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s;", citar(tabla), citar(f.Nombre))
}

func ponerFK(tabla string, f esquema.LlaveForanea) string {
	return fmt.Sprintf("ALTER TABLE %s ADD %s;", citar(tabla), defFK(f))
}

// columnasConTipoNuevo: "tabla.columna" de las columnas que existen en los dos
// esquemas pero cambian de tipo.
func columnasConTipoNuevo(a, b esquema.Esquema) map[string]bool {
	out := map[string]bool{}
	for _, ta := range a.Tablas {
		tb := b.Buscar(ta.Nombre)
		if tb == nil {
			continue
		}
		tipos := map[string]string{}
		for _, c := range tb.Columnas {
			tipos[c.Nombre] = c.Tipo
		}
		for _, c := range ta.Columnas {
			if t, ok := tipos[c.Nombre]; ok && t != c.Tipo {
				out[ta.Nombre+"."+c.Nombre] = true
			}
		}
	}
	return out
}

// fkTocada: la llave usa (de su lado o del referenciado) una columna que cambia de tipo.
func fkTocada(tabla string, f esquema.LlaveForanea, cambian map[string]bool) bool {
	for _, c := range f.Columnas {
		if cambian[tabla+"."+c] {
			return true
		}
	}
	for _, c := range f.RefColumnas {
		if cambian[f.Tabla+"."+c] {
			return true
		}
	}
	return false
}

func sentencias(a, b esquema.Esquema) ([]string, []string) {
	var (
		quitarTriggers, quitarVistas, quitarRutinas []string
		quitarFKs, quitarChecks, quitarIdx, borrar  []string
		crear, columnas, pks, ponerIdx, ponerChecks []string
		ponerFKs, crearRutinas, crearVistas         []string
		crearTriggers, avisos                       []string
	)
	cambian := columnasConTipoNuevo(a, b)

	// ---- Tablas que desaparecen o cambian
	var borradas []string
	for _, n := range nombresOrdenados(a) {
		ta, tb := a.Buscar(n), b.Buscar(n)
		if tb == nil {
			borradas = append(borradas, citar(n))
			avisos = append(avisos, fmt.Sprintf("Se borra la tabla %s y todos sus datos. Si la renombraste, usa RENAME TABLE.", n))
			// Sus llaves foráneas primero: otra tabla que se borra puede ser su destino.
			for _, f := range ta.FKs {
				quitarFKs = append(quitarFKs, quitarFK(n, f))
			}
			continue
		}
		fkB := map[string]bool{}
		for _, f := range tb.FKs {
			fkB[claveFK(f)] = true
		}
		for _, f := range ta.FKs {
			if !fkB[claveFK(f)] || fkTocada(n, f, cambian) {
				quitarFKs = append(quitarFKs, quitarFK(n, f))
			}
		}
		chkB := map[string]string{}
		for _, c := range tb.Checks {
			chkB[c.Nombre] = c.Definicion
		}
		for _, c := range ta.Checks {
			if def, ok := chkB[c.Nombre]; !ok || def != c.Definicion {
				quitarChecks = append(quitarChecks, fmt.Sprintf("ALTER TABLE %s DROP CHECK %s;", citar(n), citar(c.Nombre)))
			}
		}
		idxB := map[string]string{}
		for _, i := range tb.Indices {
			idxB[i.Nombre] = i.Definicion
		}
		for _, i := range ta.Indices {
			if def, ok := idxB[i.Nombre]; !ok || def != i.Definicion {
				quitarIdx = append(quitarIdx, fmt.Sprintf("DROP INDEX %s ON %s;", citar(i.Nombre), citar(n)))
			}
		}
	}
	if len(borradas) > 0 {
		borrar = append(borrar, "DROP TABLE "+strings.Join(borradas, ", ")+";")
	}

	// ---- Tablas nuevas y cambios en las que siguen
	for _, n := range nombresOrdenados(b) {
		ta, tb := a.Buscar(n), b.Buscar(n)
		if ta == nil {
			crear = append(crear, crearTabla(*tb, false))
			for _, f := range tb.FKs {
				ponerFKs = append(ponerFKs, ponerFK(n, f))
			}
			continue
		}
		cols, avs := cambiosColumnas(*ta, *tb)
		columnas = append(columnas, cols...)
		avisos = append(avisos, avs...)

		if strings.Join(ta.PK, ",") != strings.Join(tb.PK, ",") {
			if len(ta.PK) > 0 {
				pks = append(pks, fmt.Sprintf("ALTER TABLE %s DROP PRIMARY KEY;", citar(n)))
			}
			if len(tb.PK) > 0 {
				pks = append(pks, fmt.Sprintf("ALTER TABLE %s ADD PRIMARY KEY (%s);", citar(n), citarLista(tb.PK)))
			}
			for _, c := range tb.Columnas {
				if c.Identidad != "" {
					avisos = append(avisos, fmt.Sprintf("La llave primaria de %s cambia y %s.%s es AUTO_INCREMENT: MySQL exige que siga teniendo un índice; revisa el orden de las sentencias.", n, n, c.Nombre))
				}
			}
		}
		idxA := map[string]string{}
		for _, i := range ta.Indices {
			idxA[i.Nombre] = i.Definicion
		}
		for _, i := range tb.Indices {
			if def, ok := idxA[i.Nombre]; !ok || def != i.Definicion {
				ponerIdx = append(ponerIdx, i.Definicion+";")
			}
		}
		chkA := map[string]string{}
		for _, c := range ta.Checks {
			chkA[c.Nombre] = c.Definicion
		}
		for _, c := range tb.Checks {
			if def, ok := chkA[c.Nombre]; !ok || def != c.Definicion {
				ponerChecks = append(ponerChecks, fmt.Sprintf("ALTER TABLE %s ADD %s;", citar(n), defCheck(c)))
			}
		}
		fkA := map[string]bool{}
		for _, f := range ta.FKs {
			fkA[claveFK(f)] = true
		}
		for _, f := range tb.FKs {
			if !fkA[claveFK(f)] || fkTocada(n, f, cambian) {
				ponerFKs = append(ponerFKs, ponerFK(n, f))
			}
		}
	}

	// ---- Rutinas: las que cambian se borran y se crean de nuevo
	for _, fa := range a.Funciones {
		fb := b.BuscarFuncion(fa.Clave())
		if fb == nil || fb.Definicion != fa.Definicion {
			quitarRutinas = append(quitarRutinas, dropRutina(fa))
		}
	}
	for _, fb := range b.Funciones {
		fa := a.BuscarFuncion(fb.Clave())
		if fa == nil || fa.Definicion != fb.Definicion {
			crearRutinas = append(crearRutinas, strings.TrimRight(DDLFuncion(fb), "\n"))
		}
	}

	// ---- Vistas
	for _, va := range a.Vistas {
		vb := b.BuscarVista(va.Nombre)
		if vb == nil || !esquema.MismaVista(va, *vb) {
			quitarVistas = append(quitarVistas, "DROP VIEW IF EXISTS "+citar(va.Nombre)+";")
		}
	}
	var nuevas []esquema.Vista
	for _, vb := range b.Vistas {
		va := a.BuscarVista(vb.Nombre)
		if va == nil || !esquema.MismaVista(*va, vb) {
			nuevas = append(nuevas, vb)
		}
	}
	for _, v := range ordenarVistas(nuevas) {
		crearVistas = append(crearVistas, strings.TrimRight(crearVista(v), "\n"))
	}

	// ---- Triggers (MySQL los borra solo cuando se borra su tabla)
	borradaEnB := map[string]bool{}
	for _, t := range a.Tablas {
		if b.Buscar(t.Nombre) == nil {
			borradaEnB[t.Nombre] = true
		}
	}
	for _, ta := range a.Triggers {
		tb := b.BuscarTrigger(ta.Etiqueta())
		if (tb == nil || !esquema.MismoTrigger(ta, *tb)) && !borradaEnB[ta.Tabla] {
			quitarTriggers = append(quitarTriggers, "DROP TRIGGER IF EXISTS "+citar(ta.Nombre)+";")
		}
	}
	for _, tb := range b.Triggers { // ya vienen en el orden en que se ejecutan
		ta := a.BuscarTrigger(tb.Etiqueta())
		if ta == nil || !esquema.MismoTrigger(*ta, tb) {
			crearTriggers = append(crearTriggers, strings.TrimRight(DDLTrigger(tb), "\n"))
		}
	}

	x := planificarExtras(a, b)
	avisos = append(avisos, x.avisos...)

	var todo []string
	for _, grupo := range [][]string{
		x.quitar, quitarTriggers, quitarVistas, quitarRutinas,
		quitarFKs, quitarChecks, quitarIdx, borrar,
		crear, columnas, pks, ponerIdx, x.particionar, ponerChecks, ponerFKs,
		crearRutinas, crearVistas, crearTriggers, x.finales,
	} {
		todo = append(todo, grupo...)
	}
	return todo, avisos
}

func dropRutina(f esquema.Funcion) string {
	if f.Procedimiento {
		return "DROP PROCEDURE IF EXISTS " + citar(f.Nombre) + ";"
	}
	return "DROP FUNCTION IF EXISTS " + citar(f.Nombre) + ";"
}

// ordenarVistas: primero las que no usan otras vistas de la lista (por nombre).
func ordenarVistas(vs []esquema.Vista) []esquema.Vista {
	sort.Slice(vs, func(i, j int) bool { return vs[i].Nombre < vs[j].Nombre })
	pendiente := map[string]bool{}
	for _, v := range vs {
		pendiente[v.Nombre] = true
	}
	var out []esquema.Vista
	for len(out) < len(vs) {
		avanzo := false
		for _, v := range vs {
			if !pendiente[v.Nombre] {
				continue
			}
			listo := true
			for _, d := range v.Depende {
				if n, ok := strings.CutPrefix(d, "vista:"); ok && n != v.Nombre && pendiente[n] {
					listo = false
				}
			}
			if listo {
				out = append(out, v)
				pendiente[v.Nombre] = false
				avanzo = true
			}
		}
		if !avanzo { // ciclo (no debería pasar): el resto en orden alfabético
			for _, v := range vs {
				if pendiente[v.Nombre] {
					out = append(out, v)
					pendiente[v.Nombre] = false
				}
			}
		}
	}
	return out
}

// cambiosColumnas: ADD, MODIFY y DROP COLUMN. MODIFY lleva la definición completa
// (tipo, NULL, DEFAULT, AUTO_INCREMENT): en MySQL no se cambia solo una parte.
func cambiosColumnas(ta, tb esquema.Tabla) ([]string, []string) {
	var out, avisos []string
	n := citar(ta.Nombre)
	colA := map[string]esquema.Columna{}
	for _, c := range ta.Columnas {
		colA[c.Nombre] = c
	}
	enB := map[string]bool{}
	for i, c := range tb.Columnas {
		enB[c.Nombre] = true
		// Posición: la columna queda en el mismo lugar que en el esquema de destino.
		pos := " FIRST"
		if i > 0 {
			pos = " AFTER " + citar(tb.Columnas[i-1].Nombre)
		}
		ca, existia := colA[c.Nombre]
		if !existia {
			out = append(out, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s%s;", n, defColumna(c), pos))
			if !c.Nulo && c.Defecto == "" && c.Identidad == "" && !strings.Contains(c.Tipo, " GENERATED ") {
				avisos = append(avisos, fmt.Sprintf("%s.%s es NOT NULL sin DEFAULT: en otros entornos las filas que ya existen quedarán con el valor vacío del tipo (0, '') o fallará en modo estricto.", ta.Nombre, c.Nombre))
			}
			continue
		}
		if ca == c {
			continue
		}
		out = append(out, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s;", n, defColumna(c)))
		if ca.Tipo != c.Tipo {
			avisos = append(avisos, fmt.Sprintf("Cambio de tipo en %s.%s (%s → %s): revisa que los datos existentes se puedan convertir.", ta.Nombre, c.Nombre, ca.Tipo, c.Tipo))
		}
		if ca.Nulo && !c.Nulo {
			avisos = append(avisos, fmt.Sprintf("%s.%s pasa a NOT NULL: fallará si hay filas con NULL en otros entornos.", ta.Nombre, c.Nombre))
		}
	}
	for _, c := range ta.Columnas {
		if !enB[c.Nombre] {
			out = append(out, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", n, citar(c.Nombre)))
			avisos = append(avisos, fmt.Sprintf("Se borra la columna %s.%s y sus datos. Si la renombraste, usa RENAME COLUMN.", ta.Nombre, c.Nombre))
		}
	}
	return out, avisos
}
