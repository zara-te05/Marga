package postgres

// Comentarios, permisos (GRANT), seguridad por filas (RLS), particiones y dominios.

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/lib/pq"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func consultar(ctx context.Context, q Querier, consulta string, f func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, consulta)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ---------------------------------------------------------------- Lectura

// leerExtrasTablas completa las tablas con sus comentarios, particiones y seguridad por filas.
// Una partición no guarda columnas: son las de la tabla de la que forma parte.
func leerExtrasTablas(ctx context.Context, q Querier, tablas map[string]*esquema.Tabla) error {
	err := consultar(ctx, q, `
		SELECT n.nspname, c.relname, coalesce(obj_description(c.oid, 'pg_class'), ''), c.relrowsecurity, c.relforcerowsecurity,
		       CASE WHEN c.relkind = 'p' THEN pg_get_partkeydef(c.oid) ELSE '' END,
		       coalesce(pn.nspname, ''), coalesce(pc.relname, ''),
		       CASE WHEN c.relispartition THEN pg_get_expr(c.relpartbound, c.oid) ELSE '' END
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_inherits h ON h.inhrelid = c.oid AND c.relispartition
		LEFT JOIN pg_class pc ON pc.oid = h.inhparent
		LEFT JOIN pg_namespace pn ON pn.oid = pc.relnamespace
		WHERE c.relkind IN ('r', 'p') AND `+filtroEsquemas, func(r *sql.Rows) error {
		var esq, tab, com, llave, pEsq, pTab, limites string
		var rls, forzada bool
		if err := r.Scan(&esq, &tab, &com, &rls, &forzada, &llave, &pEsq, &pTab, &limites); err != nil {
			return err
		}
		t := tablas[nombreTabla(esq, tab)]
		if t == nil {
			return nil
		}
		t.Comentario, t.RLS, t.RLSForzada = com, rls, forzada
		if llave != "" {
			t.Particion = "PARTITION BY " + llave
		}
		if pTab != "" {
			t.ParticionDe, t.Limites, t.Columnas = nombreTabla(pEsq, pTab), limites, []esquema.Columna{}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return consultar(ctx, q, `
		SELECT n.nspname, c.relname, quote_ident(p.polname), NOT p.polpermissive, p.polcmd::text,
		       ARRAY(SELECT CASE WHEN x.o = 0 THEN 'PUBLIC' ELSE quote_ident(pg_get_userbyid(x.o)::text) END FROM unnest(p.polroles) x(o) ORDER BY 1),
		       coalesce(pg_get_expr(p.polqual, p.polrelid), ''), coalesce(pg_get_expr(p.polwithcheck, p.polrelid), '')
		FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE `+filtroEsquemas+` ORDER BY 1, 2, 3`, func(r *sql.Rows) error {
		var esq, tab, cmd string
		var p esquema.Politica
		var roles pq.StringArray
		if err := r.Scan(&esq, &tab, &p.Nombre, &p.Restrictiva, &cmd, &roles, &p.Usando, &p.Revisando); err != nil {
			return err
		}
		p.Comando = map[string]string{"*": "ALL", "r": "SELECT", "a": "INSERT", "w": "UPDATE", "d": "DELETE"}[cmd]
		p.Roles = []string(roles)
		if t := tablas[nombreTabla(esq, tab)]; t != nil {
			t.Politicas = append(t.Politicas, p)
		}
		return nil
	})
}

// Los permisos del dueño no se guardan: cambian de un servidor a otro. Donde nadie ha dado ni
// quitado permisos (relacl vacío) valen los de fábrica; por eso acldefault: una función,
// por ejemplo, la puede ejecutar cualquiera (PUBLIC).
const rolDePermiso = `CASE WHEN g.grantee = 0 THEN 'PUBLIC' ELSE quote_ident(pg_get_userbyid(g.grantee)::text) END, g.privilege_type, g.is_grantable`

func leerPermisos(ctx context.Context, q Querier, e *esquema.Esquema) error {
	tablas, vistas := map[string]*esquema.Tabla{}, map[string]*esquema.Vista{}
	for i := range e.Tablas {
		tablas[e.Tablas[i].Nombre] = &e.Tablas[i]
	}
	for i := range e.Vistas {
		vistas[e.Vistas[i].Nombre] = &e.Vistas[i]
	}
	poner := func(nombre string, p esquema.Permiso) {
		if t := tablas[nombre]; t != nil {
			t.Permisos = append(t.Permisos, p)
		} else if v := vistas[nombre]; v != nil {
			v.Permisos = append(v.Permisos, p)
		}
	}
	err := consultar(ctx, q, `
		SELECT n.nspname, c.relname, '', '', `+rolDePermiso+`
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace, LATERAL aclexplode(c.relacl) g
		WHERE c.relkind IN ('r', 'p', 'v', 'm') AND g.grantee <> c.relowner AND `+filtroEsquemas+`
		UNION ALL
		SELECT n.nspname, c.relname, a.attname::text, '', `+rolDePermiso+`
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped, LATERAL aclexplode(a.attacl) g
		WHERE c.relkind IN ('r', 'p', 'v', 'm') AND g.grantee <> c.relowner AND `+filtroEsquemas+`
		UNION ALL
		SELECT n.nspname, c.relname, '',
		       CASE WHEN sn.nspname = 'public' THEN '' ELSE quote_ident(sn.nspname) || '.' END || quote_ident(s.relname), `+rolDePermiso+`
		FROM pg_class s JOIN pg_namespace sn ON sn.oid = s.relnamespace
		JOIN pg_depend d ON d.classid = 'pg_class'::regclass AND d.objid = s.oid AND d.refclassid = 'pg_class'::regclass AND d.deptype IN ('a', 'i')
		JOIN pg_class c ON c.oid = d.refobjid JOIN pg_namespace n ON n.oid = c.relnamespace, LATERAL aclexplode(s.relacl) g
		WHERE s.relkind = 'S' AND g.grantee <> s.relowner AND `+filtroEsquemas, func(r *sql.Rows) error {
		var esq, tab string
		var p esquema.Permiso
		if err := r.Scan(&esq, &tab, &p.Columna, &p.Secuencia, &p.Rol, &p.Privilegio, &p.Otorgable); err != nil {
			return err
		}
		poner(nombreTabla(esq, tab), p)
		return nil
	})
	if err != nil {
		return err
	}
	funciones := map[string]*esquema.Funcion{}
	for i := range e.Funciones {
		funciones[e.Funciones[i].Firma()] = &e.Funciones[i]
	}
	err = consultar(ctx, q, `
		SELECT p.proname || '(' || oidvectortypes(p.proargtypes) || ')', `+rolDePermiso+`
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace,
		     LATERAL aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) g
		WHERE n.nspname = 'public' AND p.prokind IN ('f', 'p') AND g.grantee <> p.proowner`, func(r *sql.Rows) error {
		var firma string
		var p esquema.Permiso
		if err := r.Scan(&firma, &p.Rol, &p.Privilegio, &p.Otorgable); err != nil {
			return err
		}
		if f := funciones[firma]; f != nil {
			f.Permisos = append(f.Permisos, p)
		}
		return nil
	})
	for i := range e.Tablas {
		esquema.OrdenarPermisos(e.Tablas[i].Permisos)
	}
	for i := range e.Vistas {
		esquema.OrdenarPermisos(e.Vistas[i].Permisos)
	}
	for i := range e.Funciones {
		esquema.OrdenarPermisos(e.Funciones[i].Permisos)
	}
	return err
}

// leerDominios los lee y anota su oid en `claves` (para saber quién los usa).
func leerDominios(ctx context.Context, q Querier, e *esquema.Esquema, anotar func(oid uint32, clave string)) error {
	donde := map[uint32]int{}
	err := consultar(ctx, q, `
		SELECT t.oid, quote_ident(t.typname), format_type(t.typbasetype, t.typtypmod), t.typnotnull, coalesce(t.typdefault, ''),
		       coalesce(obj_description(t.oid, 'pg_type'), '')
		FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE t.typtype = 'd' AND n.nspname = 'public' AND `+fmt.Sprintf(noDeExtension, "pg_type", "t.oid")+`
		ORDER BY t.typname`, func(r *sql.Rows) error {
		var oid uint32
		var d esquema.Dominio
		if err := r.Scan(&oid, &d.Nombre, &d.Base, &d.NoNulo, &d.Defecto, &d.Comentario); err != nil {
			return err
		}
		donde[oid] = len(e.Dominios)
		anotar(oid, d.Clave())
		e.Dominios = append(e.Dominios, d)
		return nil
	})
	if err != nil || len(e.Dominios) == 0 {
		return err
	}
	return consultar(ctx, q, `SELECT contypid, quote_ident(conname), pg_get_constraintdef(oid) FROM pg_constraint
		WHERE contypid <> 0 AND contype = 'c' ORDER BY contypid, conname`, func(r *sql.Rows) error {
		var oid uint32
		var c esquema.Check
		if err := r.Scan(&oid, &c.Nombre, &c.Definicion); err != nil {
			return err
		}
		if i, ok := donde[oid]; ok {
			e.Dominios[i].Checks = append(e.Dominios[i].Checks, c)
		}
		return nil
	})
}

// ---------------------------------------------------------------- DDL

func (Dialecto) DDLDominio(d esquema.Dominio) string { return DDLDominio(d) }

func DDLDominio(d esquema.Dominio) string {
	return crearDominio(d) + "\n" + lineas(comentar("DOMAIN "+d.Nombre, "", d.Comentario))
}

func crearDominio(d esquema.Dominio) string {
	s := "CREATE DOMAIN " + d.Nombre + " AS " + d.Base
	if d.Defecto != "" {
		s += " DEFAULT " + d.Defecto
	}
	if d.NoNulo {
		s += " NOT NULL"
	}
	for _, c := range d.Checks {
		s += "\n    CONSTRAINT " + c.Nombre + " " + c.Definicion
	}
	return s + ";"
}

func lineas(ss []string) string {
	if len(ss) == 0 {
		return ""
	}
	return strings.Join(ss, "\n") + "\n"
}

func comentar(objeto, antes, despues string) []string {
	if antes == despues {
		return nil
	}
	v := "NULL"
	if despues != "" {
		v = strings.TrimSpace(pq.QuoteLiteral(despues))
	}
	return []string{"COMMENT ON " + objeto + " IS " + v + ";"}
}

func crearPolitica(tabla string, p esquema.Politica) string {
	s := fmt.Sprintf("CREATE POLICY %s ON %s", p.Nombre, tabla)
	if p.Restrictiva {
		s += " AS RESTRICTIVE"
	}
	if p.Comando != "ALL" {
		s += " FOR " + p.Comando
	}
	s += " TO " + strings.Join(p.Roles, ", ")
	if p.Usando != "" {
		s += " USING (" + p.Usando + ")"
	}
	if p.Revisando != "" {
		s += " WITH CHECK (" + p.Revisando + ")"
	}
	return s + ";"
}

// cambiarPermisos escribe los GRANT y REVOKE para pasar de `a` a `d`, juntando los
// privilegios que van al mismo rol.
func cambiarPermisos(objeto string, a, d []esquema.Permiso) []string {
	escribir := func(ps []esquema.Permiso, forma string) []string {
		type grupo struct {
			secuencia, rol string
			otorgable      bool
		}
		var orden []grupo
		cols := map[grupo]map[string][]string{}
		privs := map[grupo][]string{}
		for _, p := range ps {
			g := grupo{p.Secuencia, p.Rol, p.Otorgable}
			if cols[g] == nil {
				cols[g] = map[string][]string{}
				orden = append(orden, g)
			}
			k := p.Privilegio
			if p.Columna != "" {
				k += " ("
			}
			if _, ya := cols[g][k]; !ya {
				privs[g] = append(privs[g], k)
			}
			cols[g][k] = append(cols[g][k], p.Columna)
		}
		var out []string
		for _, g := range orden {
			var l []string
			for _, k := range privs[g] {
				if strings.HasSuffix(k, "(") {
					k += strings.Join(cols[g][k], ", ") + ")"
				}
				l = append(l, k)
			}
			o := objeto
			if g.secuencia != "" {
				o = "SEQUENCE " + g.secuencia
			}
			s := fmt.Sprintf(forma, strings.Join(l, ", "), o, g.rol)
			if g.otorgable && strings.HasPrefix(s, "GRANT") {
				s += " WITH GRANT OPTION"
			}
			out = append(out, s+";")
		}
		return out
	}
	quitar, dar := esquema.PermisosEntre(a, d)
	return append(escribir(quitar, "REVOKE %s ON %s FROM %s"), escribir(dar, "GRANT %s ON %s TO %s")...)
}

// ---------------------------------------------------------------- Generar

func esParticion(t esquema.Tabla) bool { return t.ParticionDe != "" }

// cambiaDeSer: la tabla se separa de una tabla particionada, o se une a una. Sus columnas,
// llaves e índices la acompañan: no se comparan.
func cambiaDeSer(a, b esquema.Tabla) bool { return esParticion(a) != esParticion(b) }

func crearParticion(t esquema.Tabla) string {
	s := fmt.Sprintf("CREATE TABLE %s PARTITION OF %s %s", t.Nombre, t.ParticionDe, t.Limites)
	if t.Particion != "" {
		s += " " + t.Particion
	}
	return s + ";"
}

// profundidad: cuántas tablas particionadas tiene arriba (una partición puede tener particiones).
func profundidad(e esquema.Esquema, t esquema.Tabla) int {
	n := 0
	for t.ParticionDe != "" && n < 50 {
		p := e.Buscar(t.ParticionDe)
		if p == nil {
			break
		}
		t = *p
		n++
	}
	return n
}

// columnasAlCambiar completa las columnas de la partición (que se guarda sin ellas) con las
// de su tabla, para comparar una tabla que se separa o se une con la que era.
func columnasAlCambiar(a, b esquema.Esquema, ta, tb esquema.Tabla) (esquema.Tabla, esquema.Tabla) {
	completar := func(e esquema.Esquema, t, otra esquema.Tabla) esquema.Tabla {
		raiz := t
		for raiz.ParticionDe != "" {
			p := e.Buscar(raiz.ParticionDe)
			if p == nil {
				return t
			}
			raiz = *p
		}
		identidad := map[string]string{}
		for _, c := range otra.Columnas {
			identidad[c.Nombre] = c.Identidad
		}
		t.Columnas = sinComentarios(raiz.Columnas)
		for i, c := range t.Columnas {
			t.Columnas[i].Identidad = identidad[c.Nombre] // la partición no siempre la hereda
		}
		return t
	}
	if esParticion(ta) {
		return completar(a, ta, tb), tb
	}
	return ta, completar(b, tb, ta)
}

type extras struct {
	quitarPoliticas, separar, unir            []string
	quitarChecksDom, crearDominios, dominiosF []string
	cambiarDominios, borrarDominios           []string
	finales                                   []string // políticas, RLS, permisos y comentarios
	avisos                                    []string
}

// planificarExtras: las políticas se quitan al principio y se ponen al final, porque pueden
// usar columnas, funciones, vistas u otras tablas que cambian.
func planificarExtras(a, b esquema.Esquema, tocado map[string]bool) extras {
	var x extras
	recreados := enumsRecreados(a, b)
	usaTocado := func(p esquema.Politica) bool {
		texto := p.Usando + " " + p.Revisando
		if mencionaEnum(texto, recreados) {
			return true
		}
		for k := range tocado {
			_, n, _ := strings.Cut(k, ":")
			if strings.HasPrefix(k, "columna:") {
				n = n[strings.LastIndex(n, ".")+1:]
			}
			n, _, _ = strings.Cut(n, "(")
			if reMenciona(strings.Trim(n, `"`)).MatchString(texto) {
				return true
			}
		}
		return false
	}
	for _, ta := range a.Tablas {
		if b.Buscar(ta.Nombre) != nil {
			continue
		}
		for _, p := range ta.Politicas { // se van con su tabla, salvo que estorben para borrar otra cosa
			if usaTocado(p) {
				x.quitarPoliticas = append(x.quitarPoliticas, fmt.Sprintf("DROP POLICY %s ON %s;", p.Nombre, ta.Nombre))
			}
		}
	}
	roles := map[string]bool{}
	anotarRoles := func(ps []esquema.Permiso) {
		for _, p := range ps {
			if p.Rol != "PUBLIC" {
				roles[p.Rol] = true
			}
		}
	}
	permisos := func(objeto string, pa, pb []esquema.Permiso) {
		_, dar := esquema.PermisosEntre(pa, pb)
		anotarRoles(dar)
		x.finales = append(x.finales, cambiarPermisos(objeto, pa, pb)...)
	}

	// Particiones que se separan o se unen.
	for _, n := range nombresOrdenados(b) {
		ta, tb := a.Buscar(n), b.Buscar(n)
		if ta == nil || ta.ParticionDe == tb.ParticionDe && ta.Limites == tb.Limites {
			continue
		}
		if esParticion(*ta) {
			x.separar = append(x.separar, fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s;", ta.ParticionDe, n))
		}
		if esParticion(*tb) {
			x.unir = append(x.unir, fmt.Sprintf("ALTER TABLE %s ATTACH PARTITION %s %s;", tb.ParticionDe, n, tb.Limites))
			x.avisos = append(x.avisos, fmt.Sprintf("%s se une a %s: PostgreSQL revisa todas sus filas y falla si alguna no cabe en %s.", n, tb.ParticionDe, tb.Limites))
		}
	}

	// Dominios.
	usaFuncion := func(d esquema.Dominio) bool {
		for _, c := range d.Checks {
			for _, f := range b.Funciones {
				if reMenciona(f.Nombre).MatchString(c.Definicion) {
					return true
				}
			}
		}
		return false
	}
	conFuncion := map[string]bool{} // van después de las funciones; y los que se basan en ellos
	for _, db := range ordenDominios(b.Dominios) {
		da := a.BuscarDominio(db.Nombre)
		if da == nil {
			if usaFuncion(db) || conFuncion[db.Base] {
				conFuncion[db.Nombre] = true
				x.dominiosF = append(x.dominiosF, crearDominio(db))
			} else {
				x.crearDominios = append(x.crearDominios, crearDominio(db))
			}
			da = &esquema.Dominio{}
		} else {
			alter := func(f string, v ...any) {
				x.cambiarDominios = append(x.cambiarDominios, "ALTER DOMAIN "+db.Nombre+" "+fmt.Sprintf(f, v...)+";")
			}
			if da.Base != db.Base {
				x.cambiarDominios = append(x.cambiarDominios, fmt.Sprintf("-- marga: cambia a mano el tipo del dominio %s (%s → %s)", db.Nombre, da.Base, db.Base))
				x.avisos = append(x.avisos, fmt.Sprintf("PostgreSQL no permite cambiar el tipo del dominio %s (%s → %s): crea un dominio nuevo y convierte las columnas.", db.Nombre, da.Base, db.Base))
			}
			if da.Defecto != db.Defecto {
				if db.Defecto == "" {
					alter("DROP DEFAULT")
				} else {
					alter("SET DEFAULT %s", db.Defecto)
				}
			}
			for _, c := range da.Checks {
				if !tieneCheck(db.Checks, c) || usaFuncionTocada(c.Definicion, tocado) {
					x.quitarChecksDom = append(x.quitarChecksDom, fmt.Sprintf("ALTER DOMAIN %s DROP CONSTRAINT %s;", db.Nombre, c.Nombre))
				}
			}
			for _, c := range db.Checks {
				if !tieneCheck(da.Checks, c) || usaFuncionTocada(c.Definicion, tocado) {
					alter("ADD CONSTRAINT %s %s", c.Nombre, c.Definicion)
					x.avisos = append(x.avisos, fmt.Sprintf("El dominio %s tiene una regla nueva (%s): falla si algún dato existente no la cumple.", db.Nombre, c.Nombre))
				}
			}
			if da.NoNulo != db.NoNulo {
				alter("%s", map[bool]string{true: "SET NOT NULL", false: "DROP NOT NULL"}[db.NoNulo])
			}
		}
		x.finales = append(x.finales, comentar("DOMAIN "+db.Nombre, da.Comentario, db.Comentario)...)
	}
	viejos := ordenDominios(a.Dominios)
	for i := len(viejos) - 1; i >= 0; i-- {
		if b.BuscarDominio(viejos[i].Nombre) == nil {
			for _, c := range viejos[i].Checks {
				if usaFuncionTocada(c.Definicion, tocado) {
					x.quitarChecksDom = append(x.quitarChecksDom, fmt.Sprintf("ALTER DOMAIN %s DROP CONSTRAINT %s;", viejos[i].Nombre, c.Nombre))
				}
			}
			x.borrarDominios = append(x.borrarDominios, "DROP DOMAIN "+viejos[i].Nombre+";")
		}
	}

	// Tablas: políticas, seguridad por filas, permisos y comentarios.
	for _, n := range nombresOrdenados(b) {
		tb := *b.Buscar(n)
		ta := esquema.Tabla{Nombre: n}
		if t := a.Buscar(n); t != nil {
			ta = *t
			if ta.Particion != tb.Particion {
				x.cambiarDominios = append(x.cambiarDominios, fmt.Sprintf("-- marga: cambia a mano las particiones de %s (PostgreSQL no puede particionar una tabla que ya existe)", n))
				x.avisos = append(x.avisos, fmt.Sprintf("Las particiones de %s cambian y PostgreSQL no lo permite en una tabla que ya existe: crea una tabla nueva, copia los datos y renómbrala.", n))
			}
		}
		rehechas := map[string]bool{}
		for _, p := range ta.Politicas {
			if !tb.MismaPolitica(p) || usaTocado(p) {
				rehechas[p.Nombre] = true
				x.quitarPoliticas = append(x.quitarPoliticas, fmt.Sprintf("DROP POLICY %s ON %s;", p.Nombre, n))
			}
		}
		for _, p := range tb.Politicas {
			if !ta.MismaPolitica(p) || rehechas[p.Nombre] {
				x.finales = append(x.finales, crearPolitica(n, p))
				for _, r := range p.Roles {
					if r != "PUBLIC" {
						roles[r] = true
					}
				}
			}
		}
		if ta.RLS != tb.RLS {
			x.finales = append(x.finales, fmt.Sprintf("ALTER TABLE %s %s ROW LEVEL SECURITY;", n, map[bool]string{true: "ENABLE", false: "DISABLE"}[tb.RLS]))
		}
		if ta.RLSForzada != tb.RLSForzada {
			x.finales = append(x.finales, fmt.Sprintf("ALTER TABLE %s %s ROW LEVEL SECURITY;", n, map[bool]string{true: "FORCE", false: "NO FORCE"}[tb.RLSForzada]))
		}
		// Los permisos de una columna que se borra se van con ella.
		var pa []esquema.Permiso
		for _, p := range ta.Permisos {
			if p.Columna == "" || esParticion(tb) || tieneColumna(tb, p.Columna) {
				pa = append(pa, p)
			}
		}
		permisos(n, pa, tb.Permisos)
		x.finales = append(x.finales, comentar("TABLE "+n, ta.Comentario, tb.Comentario)...)
		if !cambiaDeSer(ta, tb) || a.Buscar(n) == nil {
			antes := map[string]string{}
			for _, c := range ta.Columnas {
				antes[c.Nombre] = c.Comentario
			}
			for _, c := range tb.Columnas {
				x.finales = append(x.finales, comentar("COLUMN "+n+"."+c.Nombre, antes[c.Nombre], c.Comentario)...)
			}
		}
	}
	// Vistas y funciones: las que se recrean pierden permisos y comentario, y se les devuelven.
	for _, vb := range b.Vistas {
		va := a.BuscarVista(vb.Nombre)
		if va == nil || tocado[vb.Clave()] {
			va = &esquema.Vista{}
		}
		permisos(vb.Nombre, va.Permisos, vb.Permisos)
		tipo := map[bool]string{true: "MATERIALIZED VIEW ", false: "VIEW "}[vb.Materializada]
		x.finales = append(x.finales, comentar(tipo+vb.Nombre, va.Comentario, vb.Comentario)...)
	}
	for _, fb := range b.Funciones {
		fa := a.BuscarFuncion(fb.Clave())
		if fa == nil || tocado[fb.Clave()] {
			fa = &esquema.Funcion{Permisos: []esquema.Permiso{{Rol: "PUBLIC", Privilegio: "EXECUTE"}}}
			if b.Version < 3 { // un esquema de antes no dice qué permisos tiene
				fa.Permisos = nil
			}
		}
		o := map[bool]string{true: "PROCEDURE ", false: "FUNCTION "}[fb.Procedimiento] + fb.Nombre + "(" + fb.Identidad + ")"
		permisos(o, fa.Permisos, fb.Permisos)
		x.finales = append(x.finales, comentar(o, fa.Comentario, fb.Comentario)...)
	}
	if len(roles) > 0 {
		var l []string
		for r := range roles {
			l = append(l, r)
		}
		sort.Strings(l)
		x.avisos = append(x.avisos, "La migración da permisos a "+strings.Join(l, ", ")+": esos roles deben existir en cada entorno (Marga no crea roles).")
	}
	return x
}

func tieneColumna(t esquema.Tabla, col string) bool {
	for _, c := range t.Columnas {
		if c.Nombre == col {
			return true
		}
	}
	return false
}

func tieneCheck(cs []esquema.Check, c esquema.Check) bool {
	for _, x := range cs {
		if x == c {
			return true
		}
	}
	return false
}

// ordenDominios: un dominio puede tener como base otro dominio, que va antes.
func ordenDominios(ds []esquema.Dominio) []esquema.Dominio {
	por := map[string]esquema.Dominio{}
	for _, d := range ds {
		por[d.Nombre] = d
	}
	var out []esquema.Dominio
	visto := map[string]bool{}
	var visitar func(d esquema.Dominio)
	visitar = func(d esquema.Dominio) {
		if visto[d.Nombre] {
			return
		}
		visto[d.Nombre] = true
		if base, ok := por[strings.TrimSuffix(d.Base, "[]")]; ok {
			visitar(base)
		}
		out = append(out, d)
	}
	for _, d := range ds {
		visitar(d)
	}
	return out
}

// DDLOtro: hoy solo SQL Server tiene objetos de estos.
func (Dialecto) DDLOtro(esquema.Otro) string { return "" }
