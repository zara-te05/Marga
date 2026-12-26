package sqlserver

// Comentarios (la propiedad MS_Description, la misma que muestra SSMS), permisos dados a
// roles de la base y tipos alias (CREATE TYPE … FROM …, los "dominios" de SQL Server).
//
// Los permisos dados directamente a un usuario no se siguen: los usuarios son de cada base y
// no existen en las demás. Las SECURITY POLICY y las funciones de partición tampoco.

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// ---------------------------------------------------------------- Lectura

func leerExtras(ctx context.Context, q Querier, e *esquema.Esquema) error {
	tablas, vistas := map[string]*esquema.Tabla{}, map[string]*esquema.Vista{}
	permisos := map[string]*[]esquema.Permiso{}
	for i := range e.Tablas {
		tablas[e.Tablas[i].Nombre] = &e.Tablas[i]
		permisos[e.Tablas[i].Nombre] = &e.Tablas[i].Permisos
	}
	for i := range e.Vistas {
		vistas[e.Vistas[i].Nombre] = &e.Vistas[i]
		permisos[e.Vistas[i].Nombre] = &e.Vistas[i].Permisos
	}
	for i := range e.Funciones {
		permisos[e.Funciones[i].Nombre] = &e.Funciones[i].Permisos
	}
	err := consultar(ctx, q, `
		SELECT s.name, o.name, COALESCE(c.name, N''), CONVERT(nvarchar(max), p.value)
		FROM sys.extended_properties p
		JOIN sys.objects o ON o.object_id = p.major_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.columns c ON c.object_id = p.major_id AND c.column_id = p.minor_id AND p.minor_id > 0
		WHERE p.class = 1 AND p.name = N'MS_Description' AND o.type IN ('U', 'V') AND p.value IS NOT NULL`, func(r *sql.Rows) error {
		var esq, obj, col, com string
		if err := r.Scan(&esq, &obj, &col, &com); err != nil {
			return err
		}
		n := nombreObjeto(esq, obj)
		if v := vistas[n]; v != nil && col == "" {
			v.Comentario = com
		}
		if t := tablas[n]; t != nil {
			if col == "" {
				t.Comentario = com
			}
			for i := range t.Columnas {
				if col != "" && t.Columnas[i].Nombre == col {
					t.Columnas[i].Comentario = com
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = consultar(ctx, q, `
		SELECT s.name, o.name, COALESCE(c.name, N''), r.name, p.permission_name, RTRIM(p.state)
		FROM sys.database_permissions p
		JOIN sys.objects o ON o.object_id = p.major_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		JOIN sys.database_principals r ON r.principal_id = p.grantee_principal_id
		LEFT JOIN sys.columns c ON c.object_id = p.major_id AND c.column_id = p.minor_id AND p.minor_id > 0
		WHERE p.class = 1 AND p.state IN ('G', 'W', 'D') AND r.type = 'R' AND o.is_ms_shipped = 0`, func(r *sql.Rows) error {
		var esq, obj, estado string
		var p esquema.Permiso
		if err := r.Scan(&esq, &obj, &p.Columna, &p.Rol, &p.Privilegio, &estado); err != nil {
			return err
		}
		p.Otorgable, p.Denegado = estado == "W", estado == "D"
		if ps := permisos[nombreObjeto(esq, obj)]; ps != nil {
			*ps = append(*ps, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, ps := range permisos {
		esquema.OrdenarPermisos(*ps)
	}
	return consultar(ctx, q, `
		SELECT SCHEMA_NAME(t.schema_id), t.name, b.name, t.max_length, t.precision, t.scale, t.is_nullable
		FROM sys.types t
		JOIN sys.types b ON b.user_type_id = t.system_type_id
		WHERE t.is_user_defined = 1 AND t.is_table_type = 0 AND t.is_assembly_type = 0
		ORDER BY 1, 2`, func(r *sql.Rows) error {
		var esq, nombre, base string
		var largo, precision, escala int
		var nulo bool
		if err := r.Scan(&esq, &nombre, &base, &largo, &precision, &escala, &nulo); err != nil {
			return err
		}
		e.Dominios = append(e.Dominios, esquema.Dominio{Nombre: nombreObjeto(esq, nombre),
			Base: nombreTipo(base, "", false, largo, precision, escala), NoNulo: !nulo})
		return nil
	})
}

// ---------------------------------------------------------------- DDL

func (Dialecto) DDLDominio(d esquema.Dominio) string { return crearDominio(d) + "\n" }

func crearDominio(d esquema.Dominio) string {
	s := "CREATE TYPE " + citarTabla(d.Nombre) + " FROM " + d.Base
	if d.NoNulo {
		s += " NOT NULL"
	}
	return s + ";"
}

// comentar agrega, cambia o quita el MS_Description de una tabla, una vista o una columna.
func comentar(tipo, objeto, columna, antes, despues string) []string {
	if antes == despues {
		return nil
	}
	nombre := objeto[strings.LastIndex(objeto, ".")+1:]
	donde := fmt.Sprintf("@level0type = N'SCHEMA', @level0name = %s, @level1type = N'%s', @level1name = %s", texto(esquemaDe(objeto)), tipo, texto(nombre))
	if columna != "" {
		donde += ", @level2type = N'COLUMN', @level2name = " + texto(columna)
	}
	proc, valor := "sp_updateextendedproperty", " @value = "+texto(despues)+","
	switch {
	case antes == "":
		proc = "sp_addextendedproperty"
	case despues == "":
		proc, valor = "sp_dropextendedproperty", ""
	}
	return []string{fmt.Sprintf("EXEC sys.%s @name = N'MS_Description',%s %s;", proc, valor, donde)}
}

func cambiarPermisos(objeto string, a, d []esquema.Permiso) []string {
	quitar, dar := esquema.PermisosEntre(a, d)
	var out []string
	sobre := func(p esquema.Permiso) string {
		s := p.Privilegio + " ON OBJECT::" + citar(esquemaDe(objeto)) + "." + citar(objeto[strings.LastIndex(objeto, ".")+1:])
		if p.Columna != "" {
			s += " (" + citar(p.Columna) + ")"
		}
		return s
	}
	for _, p := range quitar {
		s := "REVOKE " + sobre(p) + " FROM " + citar(p.Rol)
		if p.Otorgable {
			s += " CASCADE"
		}
		out = append(out, s+";")
	}
	for _, p := range dar {
		s := "GRANT "
		if p.Denegado {
			s = "DENY "
		}
		s += sobre(p) + " TO " + citar(p.Rol)
		if p.Otorgable {
			s += " WITH GRANT OPTION"
		}
		out = append(out, s+";")
	}
	return out
}

func lineas(ss []string) string {
	if len(ss) == 0 {
		return ""
	}
	return strings.Join(ss, "\n") + "\n"
}

// ---------------------------------------------------------------- Generar

type extras struct {
	crearTipos, borrarTipos, finales, avisos []string
}

// planificarExtras: rehechos son las claves de las vistas, funciones y procedimientos que se
// borran y se vuelven a crear (pierden permisos y comentario); recrear, las columnas
// calculadas que se rehacen ("tabla.columna" en minúsculas).
func planificarExtras(a, b esquema.Esquema, rehechos, recrear map[string]bool) extras {
	var x extras
	for _, db := range b.Dominios {
		da := a.BuscarDominio(db.Nombre)
		switch {
		case da == nil:
			x.crearTipos = append(x.crearTipos, crearDominio(db))
		case da.Base != db.Base || da.NoNulo != db.NoNulo:
			x.crearTipos = append(x.crearTipos, fmt.Sprintf("-- marga: cambia a mano el tipo %s (%s → %s)", db.Nombre, da.Base, db.Base))
			x.avisos = append(x.avisos, fmt.Sprintf("SQL Server no permite cambiar el tipo alias %s: crea uno nuevo y cambia las columnas con ALTER COLUMN.", db.Nombre))
		}
	}
	for _, da := range a.Dominios {
		if b.BuscarDominio(da.Nombre) == nil {
			x.borrarTipos = append(x.borrarTipos, "DROP TYPE "+citarTabla(da.Nombre)+";")
		}
	}
	roles := map[string]bool{}
	var sentencias []string
	permisos := func(objeto string, pa, pb []esquema.Permiso) {
		_, dar := esquema.PermisosEntre(pa, pb)
		for _, p := range dar {
			if p.Rol != "public" && !strings.HasPrefix(p.Rol, "db_") {
				roles[p.Rol] = true
			}
		}
		sentencias = append(sentencias, cambiarPermisos(objeto, pa, pb)...)
	}
	for _, n := range nombresOrdenados(b) {
		tb := b.Buscar(n)
		ta := a.Buscar(n)
		if ta == nil {
			ta = &esquema.Tabla{Nombre: n}
		}
		var pa []esquema.Permiso // los de una columna que se borra se van con ella
		for _, p := range ta.Permisos {
			if p.Columna == "" || tieneColumna(*tb, p.Columna) && !recrear[strings.ToLower(n+"."+p.Columna)] {
				pa = append(pa, p)
			}
		}
		permisos(n, pa, tb.Permisos)
		sentencias = append(sentencias, comentar("TABLE", n, "", ta.Comentario, tb.Comentario)...)
		antes := map[string]string{}
		for _, c := range ta.Columnas {
			if !recrear[strings.ToLower(n+"."+c.Nombre)] {
				antes[c.Nombre] = c.Comentario
			}
		}
		for _, c := range tb.Columnas {
			sentencias = append(sentencias, comentar("TABLE", n, c.Nombre, antes[c.Nombre], c.Comentario)...)
		}
	}
	for _, vb := range b.Vistas {
		va := a.BuscarVista(vb.Nombre)
		if va == nil || rehechos[vb.Clave()] {
			va = &esquema.Vista{}
		}
		permisos(vb.Nombre, va.Permisos, vb.Permisos)
		sentencias = append(sentencias, comentar("VIEW", vb.Nombre, "", va.Comentario, vb.Comentario)...)
	}
	for _, fb := range b.Funciones {
		fa := a.BuscarFuncion(fb.Clave())
		if fa == nil || rehechos[fb.Clave()] {
			fa = &esquema.Funcion{}
		}
		permisos(fb.Nombre, fa.Permisos, fb.Permisos)
	}
	var nombres []string
	for r := range roles {
		nombres = append(nombres, r)
	}
	sort.Strings(nombres)
	for _, r := range nombres {
		// Los roles son de cada base: si falta, se crea (vacío; sus miembros se agregan en cada entorno).
		x.finales = append(x.finales, fmt.Sprintf("IF DATABASE_PRINCIPAL_ID(%s) IS NULL EXEC(%s);", texto(r), texto("CREATE ROLE "+citar(r))))
	}
	x.finales = append(x.finales, sentencias...)
	if len(x.finales) > 0 {
		x.finales = append([]string{"GO"}, x.finales...)
	}
	if len(x.crearTipos) > 0 {
		x.crearTipos = append(x.crearTipos, "GO")
	}
	return x
}
