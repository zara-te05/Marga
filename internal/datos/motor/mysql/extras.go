package mysql

// Comentarios, particiones y permisos. (MySQL no tiene dominios ni seguridad por filas.)

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func texto(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`, "\n", `\n`, "\r", `\r`).Replace(s) + "'"
}

// ---------------------------------------------------------------- Lectura

var (
	reParticiones = regexp.MustCompile(`(?s)/\*!\d+ (PARTITION BY .*?)\s*\*/\s*$`)
	reEspacios    = regexp.MustCompile(`\s+`)
)

// particiones saca la cláusula PARTITION BY de un SHOW CREATE TABLE, en una sola línea y sin
// el motor de cada partición (es el de la tabla).
func particiones(ddl string) string {
	m := reParticiones.FindStringSubmatch(ddl)
	if m == nil {
		return ""
	}
	s := strings.ReplaceAll(m[1], " ENGINE = InnoDB", "")
	return strings.ReplaceAll(reEspacios.ReplaceAllString(s, " "), " (PARTITION ", "\n(PARTITION ")
}

func leerExtrasTablas(ctx context.Context, q Querier, tabla func(string) *esquema.Tabla) error {
	var particionadas []string
	err := consultar(ctx, q, `
		SELECT TABLE_NAME, COALESCE(TABLE_COMMENT, ''), COALESCE(CREATE_OPTIONS, '') LIKE '%partitioned%'
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME`, func(r *sql.Rows) error {
		var nombre, com string
		var part bool
		if err := r.Scan(&nombre, &com, &part); err != nil {
			return err
		}
		if t := tabla(nombre); t != nil {
			t.Comentario = com
			if part {
				particionadas = append(particionadas, nombre)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, n := range particionadas {
		err := consultar(ctx, q, "SHOW CREATE TABLE "+comillas(n), func(r *sql.Rows) error {
			var nombre, ddl string
			if err := r.Scan(&nombre, &ddl); err != nil {
				return err
			}
			tabla(n).Particion = particiones(ddl)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// leerPermisos: los dados sobre una tabla, una vista o sus columnas. Los de toda la base o
// todo el servidor no son parte del esquema. Los demás usuarios solo se ven si quien se
// conecta puede leer la base mysql (root puede).
func leerPermisos(ctx context.Context, q Querier, e *esquema.Esquema) error {
	donde := map[string]*[]esquema.Permiso{}
	for i := range e.Tablas {
		donde[e.Tablas[i].Nombre] = &e.Tablas[i].Permisos
	}
	for i := range e.Vistas {
		donde[e.Vistas[i].Nombre] = &e.Vistas[i].Permisos
	}
	err := consultar(ctx, q, `
		SELECT TABLE_NAME, '', GRANTEE, PRIVILEGE_TYPE, IS_GRANTABLE = 'YES' FROM information_schema.TABLE_PRIVILEGES
		WHERE TABLE_SCHEMA = DATABASE() AND PRIVILEGE_TYPE <> 'USAGE'
		UNION ALL
		SELECT TABLE_NAME, COLUMN_NAME, GRANTEE, PRIVILEGE_TYPE, IS_GRANTABLE = 'YES' FROM information_schema.COLUMN_PRIVILEGES
		WHERE TABLE_SCHEMA = DATABASE()`, func(r *sql.Rows) error {
		var tab string
		var p esquema.Permiso
		if err := r.Scan(&tab, &p.Columna, &p.Rol, &p.Privilegio, &p.Otorgable); err != nil {
			return err
		}
		if ps := donde[tab]; ps != nil {
			*ps = append(*ps, p)
		}
		return nil
	})
	for _, ps := range donde {
		esquema.OrdenarPermisos(*ps)
	}
	return err
}

// ---------------------------------------------------------------- DDL

// DDLDominio: MySQL no tiene dominios.
func (Dialecto) DDLDominio(esquema.Dominio) string { return "" }

// cambiarPermisos escribe los REVOKE y GRANT para pasar de `a` a `d`.
func cambiarPermisos(tabla string, a, d []esquema.Permiso) []string {
	quitar, dar := esquema.PermisosEntre(a, d)
	type grupo struct {
		rol       string
		otorgable bool
	}
	juntar := func(ps []esquema.Permiso) ([]grupo, map[grupo]string) {
		var orden []grupo
		cols, privs := map[grupo]map[string][]string{}, map[grupo][]string{}
		for _, p := range ps {
			g := grupo{p.Rol, p.Otorgable}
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
		out := map[grupo]string{}
		for _, g := range orden {
			var l []string
			for _, k := range privs[g] {
				if strings.HasSuffix(k, "(") {
					k += citarLista(cols[g][k]) + ")"
				}
				l = append(l, k)
			}
			out[g] = strings.Join(l, ", ")
		}
		return orden, out
	}
	var out []string
	orden, privs := juntar(quitar)
	for _, g := range orden {
		out = append(out, fmt.Sprintf("REVOKE %s ON %s FROM %s;", privs[g], citar(tabla), g.rol))
		sigue := false
		for _, p := range d {
			sigue = sigue || p.Rol == g.rol && p.Otorgable
		}
		if g.otorgable && !sigue {
			out = append(out, fmt.Sprintf("REVOKE GRANT OPTION ON %s FROM %s;", citar(tabla), g.rol))
		}
	}
	orden, privs = juntar(dar)
	for _, g := range orden {
		s := fmt.Sprintf("GRANT %s ON %s TO %s", privs[g], citar(tabla), g.rol)
		if g.otorgable {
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
	quitar, particionar, finales []string
	avisos                       []string
}

func planificarExtras(a, b esquema.Esquema) extras {
	var x extras
	roles := map[string]bool{}
	var orden []string
	permisos := func(tabla string, pa, pb []esquema.Permiso) {
		_, dar := esquema.PermisosEntre(pa, pb)
		for _, p := range dar {
			if !roles[p.Rol] {
				roles[p.Rol] = true
				orden = append(orden, p.Rol)
			}
		}
		x.finales = append(x.finales, cambiarPermisos(tabla, pa, pb)...)
	}
	// MySQL no quita los permisos al borrar una tabla: otra con el mismo nombre los heredaría.
	for _, ta := range a.Tablas {
		if b.Buscar(ta.Nombre) == nil {
			x.quitar = append(x.quitar, cambiarPermisos(ta.Nombre, ta.Permisos, nil)...)
		}
	}
	for _, va := range a.Vistas {
		if b.BuscarVista(va.Nombre) == nil {
			x.quitar = append(x.quitar, cambiarPermisos(va.Nombre, va.Permisos, nil)...)
		}
	}
	for _, n := range nombresOrdenados(b) {
		tb := b.Buscar(n)
		ta := a.Buscar(n)
		if ta == nil {
			permisos(n, nil, tb.Permisos)
			continue
		}
		if ta.Particion != tb.Particion {
			if tb.Particion == "" {
				x.quitar = append(x.quitar, "ALTER TABLE "+citar(n)+" REMOVE PARTITIONING;")
			} else {
				x.particionar = append(x.particionar, "ALTER TABLE "+citar(n)+" "+tb.Particion+";")
			}
			x.avisos = append(x.avisos, fmt.Sprintf("Cambian las particiones de %s: MySQL reescribe la tabla completa y falla si alguna fila no cabe en las nuevas.", n))
		}
		if ta.Comentario != tb.Comentario {
			x.finales = append(x.finales, "ALTER TABLE "+citar(n)+" COMMENT = "+texto(tb.Comentario)+";")
		}
		permisos(n, ta.Permisos, tb.Permisos)
	}
	for _, vb := range b.Vistas {
		va := a.BuscarVista(vb.Nombre)
		if va == nil {
			va = &esquema.Vista{}
		}
		permisos(vb.Nombre, va.Permisos, vb.Permisos)
	}
	if len(orden) > 0 {
		x.avisos = append(x.avisos, "La migración da permisos a "+strings.Join(orden, ", ")+": esos usuarios o roles deben existir en cada entorno (Marga no los crea).")
	}
	return x
}

// olvidarPermisos quita los permisos sobre las tablas de una base que se va a borrar:
// MySQL los conserva aunque la base ya no exista. Si no se puede, no pasa nada.
func olvidarPermisos(ctx context.Context, db *sql.DB, base string) {
	var quitar []string
	_ = consultar(ctx, db, `
		SELECT DISTINCT TABLE_NAME, GRANTEE FROM information_schema.TABLE_PRIVILEGES WHERE TABLE_SCHEMA = ?
		UNION SELECT DISTINCT TABLE_NAME, GRANTEE FROM information_schema.COLUMN_PRIVILEGES WHERE TABLE_SCHEMA = ?`, func(r *sql.Rows) error {
		var t, g string
		if err := r.Scan(&t, &g); err != nil {
			return err
		}
		o := comillas(base) + "." + comillas(t)
		quitar = append(quitar, "REVOKE GRANT OPTION ON "+o+" FROM "+g, "REVOKE ALL PRIVILEGES ON "+o+" FROM "+g)
		return nil
	}, base, base)
	for _, s := range quitar {
		_, _ = db.ExecContext(ctx, s)
	}
}

// DDLOtro: hoy solo SQL Server tiene objetos de estos.
func (Dialecto) DDLOtro(esquema.Otro) string { return "" }
