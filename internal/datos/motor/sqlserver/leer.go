package sqlserver

// Leer el esquema real de la base actual desde los catálogos sys.*.
//
// Lo que SQL Server guarda hay que normalizarlo para que dos bases con el mismo
// esquema se lean igual (si no, marga drift y marga verificar verían diferencias
// que no existen):
//   - los nombres que SQL Server inventa para las restricciones sin nombre
//     (PK__clientes__3213E83F…) cambian en cada base: se guardan vacíos;
//   - los DEFAULT vienen entre paréntesis de más ("((0))", "(getdate())");
//   - el texto de vistas, funciones, procedimientos y triggers puede traer CRLF.
//
// Los objetos del esquema dbo se nombran sin esquema ("clientes"); los de otros,
// con él ("ventas.pedidos").

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Tablas internas de Marga y objetos que crea SSMS para los diagramas: no forman
// parte del esquema del usuario.
var internas = map[string]bool{
	"marga_history": true, "marga_esquema": true, "marga_scripts": true, "sysdiagrams": true,
	"sp_upgraddiagrams": true, "sp_helpdiagrams": true, "sp_helpdiagramdefinition": true, "sp_creatediagram": true,
	"sp_renamediagram": true, "sp_alterdiagram": true, "sp_dropdiagram": true, "fn_diagramobjects": true,
}

// consultar corre una consulta y llama a f por cada fila.
func consultar(ctx context.Context, q Querier, consulta string, f func(*sql.Rows) error, args ...any) error {
	rows, err := q.QueryContext(ctx, consulta, args...)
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

// Leer obtiene el esquema actual. Funciona dentro de una transacción.
func Leer(ctx context.Context, q Querier) (esquema.Esquema, error) {
	e := esquema.Esquema{Version: esquema.VersionActual, Motor: "sqlserver", Tablas: []esquema.Tabla{},
		Tipos: []esquema.Enum{}, Funciones: []esquema.Funcion{}, Vistas: []esquema.Vista{}, Triggers: []esquema.Trigger{}}

	tablas := map[string]*esquema.Tabla{}
	var orden []string
	tabla := func(n string) *esquema.Tabla { return tablas[n] }

	// 1) Columnas, con su DEFAULT, IDENTITY y expresión (si es calculada)
	err := consultar(ctx, q, `
		SELECT s.name, t.name, c.name, ty.name, SCHEMA_NAME(ty.schema_id), ty.is_user_defined,
		       c.max_length, c.precision, c.scale, c.is_nullable,
		       CAST(COALESCE(cc.definition, N'') AS nvarchar(max)), CAST(COALESCE(cc.is_persisted, 0) AS bit),
		       CAST(COALESCE(dc.definition, N'') AS nvarchar(max)),
		       COALESCE(CAST(ic.seed_value AS nvarchar(40)), N''), COALESCE(CAST(ic.increment_value AS nvarchar(40)), N'')
		FROM sys.tables t
		JOIN sys.schemas s ON s.schema_id = t.schema_id
		JOIN sys.columns c ON c.object_id = t.object_id
		JOIN sys.types ty ON ty.user_type_id = c.user_type_id
		LEFT JOIN sys.computed_columns cc ON cc.object_id = c.object_id AND cc.column_id = c.column_id
		LEFT JOIN sys.default_constraints dc ON dc.parent_object_id = c.object_id AND dc.parent_column_id = c.column_id
		LEFT JOIN sys.identity_columns ic ON ic.object_id = c.object_id AND ic.column_id = c.column_id
		WHERE t.is_ms_shipped = 0
		ORDER BY s.name, t.name, c.column_id`, func(r *sql.Rows) error {
		var esq, tab, nombre, tipo, esqTipo, calculada, defecto, semilla, incremento string
		var definido, nulo, persistida bool
		var largo, precision, escala int
		if err := r.Scan(&esq, &tab, &nombre, &tipo, &esqTipo, &definido, &largo, &precision, &escala, &nulo,
			&calculada, &persistida, &defecto, &semilla, &incremento); err != nil {
			return err
		}
		if esq == "dbo" && internas[tab] {
			return nil
		}
		n := nombreObjeto(esq, tab)
		t, ok := tablas[n]
		if !ok {
			t = &esquema.Tabla{Nombre: n, PK: []string{}, FKs: []esquema.LlaveForanea{}, Indices: []esquema.Indice{}}
			tablas[n] = t
			orden = append(orden, n)
		}
		c := esquema.Columna{Nombre: nombre, Tipo: nombreTipo(tipo, esqTipo, definido, largo, precision, escala), Nulo: nulo}
		if calculada != "" {
			c.Tipo = "AS " + calculada
			if persistida {
				c.Tipo += " PERSISTED"
			}
		} else {
			c.Defecto = sinParentesis(defecto)
			if semilla != "" {
				c.Identidad = "a" // IDENTITY: sin SET IDENTITY_INSERT no se puede escribir un valor a mano
				if semilla != "1" || incremento != "1" {
					c.Identidad = "a:" + semilla + "," + incremento
				}
			}
		}
		t.Columnas = append(t.Columnas, c)
		return nil
	})
	if err != nil {
		return e, err
	}

	// 2) Llave primaria, UNIQUE e índices (de tablas y de vistas indexadas)
	indicesVista := map[string][]esquema.Indice{}
	if err := leerIndices(ctx, q, tabla, indicesVista); err != nil {
		return e, err
	}

	// 3) Llaves foráneas
	if err := leerFKs(ctx, q, tabla); err != nil {
		return e, err
	}

	// 4) CHECK
	err = consultar(ctx, q, `
		SELECT s.name, t.name, cc.name, CAST(cc.definition AS nvarchar(max)), cc.is_system_named
		FROM sys.check_constraints cc
		JOIN sys.tables t ON t.object_id = cc.parent_object_id
		JOIN sys.schemas s ON s.schema_id = t.schema_id
		WHERE t.is_ms_shipped = 0`, func(r *sql.Rows) error {
		var esq, tab, nom, def string
		var sistema bool
		if err := r.Scan(&esq, &tab, &nom, &def, &sistema); err != nil {
			return err
		}
		t := tabla(nombreObjeto(esq, tab))
		if t == nil {
			return nil
		}
		if sistema {
			nom = ""
		}
		t.Checks = append(t.Checks, esquema.Check{Nombre: nom, Definicion: "CHECK " + def})
		return nil
	})
	if err != nil {
		return e, err
	}

	sort.Strings(orden)
	for _, n := range orden {
		t := tablas[n]
		ordenarTabla(t)
		e.Tablas = append(e.Tablas, *t)
	}

	// 5) Funciones, procedimientos, vistas y triggers
	if err := leerModulos(ctx, q, &e, indicesVista); err != nil {
		return e, err
	}
	if err := leerTriggers(ctx, q, &e); err != nil {
		return e, err
	}
	if err := leerExtras(ctx, q, &e); err != nil {
		return e, err
	}
	if err := leerOtros(ctx, q, &e); err != nil {
		return e, err
	}
	return e, nil
}

// ordenarTabla deja índices, llaves y CHECK en un orden que no depende de la base
// (SQL Server los numera en el orden en que se crearon).
func ordenarTabla(t *esquema.Tabla) {
	sort.SliceStable(t.Indices, func(i, j int) bool {
		a, b := t.Indices[i], t.Indices[j]
		if a.Nombre != b.Nombre {
			return a.Nombre < b.Nombre
		}
		return a.Definicion < b.Definicion
	})
	sort.SliceStable(t.FKs, func(i, j int) bool {
		a, b := t.FKs[i], t.FKs[j]
		if a.Nombre != b.Nombre {
			return a.Nombre < b.Nombre
		}
		return strings.Join(a.Columnas, ",")+a.Tabla < strings.Join(b.Columnas, ",")+b.Tabla
	})
	sort.SliceStable(t.Checks, func(i, j int) bool {
		a, b := t.Checks[i], t.Checks[j]
		if a.Nombre != b.Nombre {
			return a.Nombre < b.Nombre
		}
		return a.Definicion < b.Definicion
	})
}

// nombreTipo escribe el tipo como se declara: nvarchar(100), decimal(10,2),
// varchar(max), datetime2 (la precisión 7 es la de siempre y no se escribe)…
func nombreTipo(tipo, esq string, definido bool, largo, precision, escala int) string {
	if definido { // tipo alias del usuario (CREATE TYPE … FROM …)
		return citarTabla(nombreObjeto(esq, tipo))
	}
	switch tipo {
	case "nvarchar", "nchar":
		if largo == -1 {
			return tipo + "(max)"
		}
		return fmt.Sprintf("%s(%d)", tipo, largo/2)
	case "varchar", "char", "varbinary", "binary":
		if largo == -1 {
			return tipo + "(max)"
		}
		return fmt.Sprintf("%s(%d)", tipo, largo)
	case "decimal", "numeric":
		return fmt.Sprintf("%s(%d,%d)", tipo, precision, escala)
	case "datetime2", "time", "datetimeoffset":
		if escala != 7 {
			return fmt.Sprintf("%s(%d)", tipo, escala)
		}
	case "float":
		if precision != 53 {
			return fmt.Sprintf("float(%d)", precision)
		}
	}
	return tipo
}

// sinParentesis quita los paréntesis que SQL Server pone alrededor de un DEFAULT:
// "((0))" → "0", "(getdate())" → "getdate()", "(N'x')" → "N'x'". "((1)+(2))" queda
// "(1)+(2)": solo se quitan los que envuelven toda la expresión.
func sinParentesis(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' && envuelve(s) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// envuelve: el "(" del inicio se cierra con el ")" del final (no antes).
func envuelve(s string) bool {
	nivel := 0
	enCadena := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			enCadena = !enCadena
		case enCadena:
		case c == '(':
			nivel++
		case c == ')':
			nivel--
			if nivel == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return nivel == 0
}

// modulo normaliza el texto de una vista, función, procedimiento o trigger.
func modulo(def string) string {
	return strings.TrimSpace(strings.ReplaceAll(def, "\r\n", "\n"))
}

// ---------------------------------------------------------------- Índices y llaves

func leerIndices(ctx context.Context, q Querier, tabla func(string) *esquema.Tabla, deVistas map[string][]esquema.Indice) error {
	type parte struct {
		col            string
		desc, incluida bool
	}
	type idx struct {
		objeto, nombre, tipo, filtro string
		esVista, unico, pk, uq       bool
		sistema                      bool
		partes                       []parte
	}
	var lista []*idx
	porID := map[string]*idx{}
	err := consultar(ctx, q, `
		SELECT s.name, o.name, RTRIM(o.type), i.index_id, i.name, i.type_desc, i.is_unique, i.is_primary_key,
		       i.is_unique_constraint, CAST(COALESCE(kc.is_system_named, 0) AS bit),
		       CAST(COALESCE(i.filter_definition, N'') AS nvarchar(max)),
		       COALESCE(c.name, N''), COALESCE(ic.is_descending_key, 0), COALESCE(ic.is_included_column, 0)
		FROM sys.indexes i
		JOIN sys.objects o ON o.object_id = i.object_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.key_constraints kc ON kc.parent_object_id = i.object_id AND kc.unique_index_id = i.index_id
		-- En un índice particionado, SQL Server agrega por su cuenta la columna de partición
		-- (key_ordinal 0 y sin INCLUDE): no es parte de lo que se escribió.
		LEFT JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id
		     AND NOT (i.type IN (1, 2) AND ic.partition_ordinal > 0 AND ic.key_ordinal = 0 AND ic.is_included_column = 0)
		LEFT JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
		WHERE o.is_ms_shipped = 0 AND o.type IN ('U', 'V') AND i.type IN (1, 2, 5, 6) AND i.is_hypothetical = 0
		ORDER BY s.name, o.name, i.index_id, ic.is_included_column, ic.key_ordinal, ic.index_column_id`, func(r *sql.Rows) error {
		var esq, obj, tipoObj, nom, tipo, filtro, col string
		var id int
		var unico, pk, uq, sistema, desc, incluida bool
		if err := r.Scan(&esq, &obj, &tipoObj, &id, &nom, &tipo, &unico, &pk, &uq, &sistema, &filtro, &col, &desc, &incluida); err != nil {
			return err
		}
		n := nombreObjeto(esq, obj)
		if tipoObj == "U" && tabla(n) == nil {
			return nil
		}
		k := fmt.Sprintf("%s\x00%d", n, id)
		i, ok := porID[k]
		if !ok {
			i = &idx{objeto: n, nombre: nom, tipo: tipo, filtro: filtro, esVista: tipoObj == "V", unico: unico, pk: pk, uq: uq, sistema: sistema}
			porID[k] = i
			lista = append(lista, i)
		}
		if col != "" {
			i.partes = append(i.partes, parte{col: col, desc: desc, incluida: incluida})
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, i := range lista {
		var claves, incluidas []string
		for _, p := range i.partes {
			if p.incluida {
				incluidas = append(incluidas, citar(p.col))
				continue
			}
			s := citar(p.col)
			if p.desc {
				s += " DESC"
			}
			claves = append(claves, s)
		}
		if i.pk {
			t := tabla(i.objeto)
			for _, p := range i.partes {
				t.PK = append(t.PK, p.col)
			}
			if !i.sistema {
				t.PKNombre = i.nombre
			}
			continue
		}
		agrupado := ""
		if i.tipo == "CLUSTERED" || i.tipo == "CLUSTERED COLUMNSTORE" {
			agrupado = "CLUSTERED "
		}
		var ix esquema.Indice
		switch {
		case i.uq:
			ix = esquema.Indice{Nombre: i.nombre, Unico: true, Restriccion: true,
				Definicion: "UNIQUE " + agrupado + "(" + strings.Join(claves, ", ") + ")"}
			if i.sistema {
				ix.Nombre = ""
			} else {
				ix.Definicion = "CONSTRAINT " + citar(i.nombre) + " " + ix.Definicion
			}
		case strings.HasSuffix(i.tipo, "COLUMNSTORE"):
			def := "CREATE "
			if agrupado == "" {
				def += "NONCLUSTERED "
			} else {
				def += agrupado
			}
			def += "COLUMNSTORE INDEX " + citar(i.nombre) + " ON " + citarTabla(i.objeto)
			if len(claves) > 0 && agrupado == "" {
				def += " (" + strings.Join(claves, ", ") + ")"
			}
			ix = esquema.Indice{Nombre: i.nombre, Definicion: def}
		default:
			def := "CREATE "
			if i.unico {
				def += "UNIQUE "
			}
			def += agrupado + "INDEX " + citar(i.nombre) + " ON " + citarTabla(i.objeto) + " (" + strings.Join(claves, ", ") + ")"
			if len(incluidas) > 0 {
				def += " INCLUDE (" + strings.Join(incluidas, ", ") + ")"
			}
			if i.filtro != "" {
				def += " WHERE " + i.filtro
			}
			ix = esquema.Indice{Nombre: i.nombre, Unico: i.unico, Definicion: def}
		}
		if i.esVista {
			deVistas[i.objeto] = append(deVistas[i.objeto], ix)
		} else {
			t := tabla(i.objeto)
			t.Indices = append(t.Indices, ix)
		}
	}
	return nil
}

// reglaFK: NO_ACTION es lo que SQL Server reporta cuando no se escribió nada, así
// que se deja vacío (como en PostgreSQL).
func reglaFK(r string) string {
	if r == "NO_ACTION" {
		return ""
	}
	return strings.ReplaceAll(r, "_", " ")
}

func leerFKs(ctx context.Context, q Querier, tabla func(string) *esquema.Tabla) error {
	fks := map[int64]*esquema.LlaveForanea{}
	propia := map[int64]string{}
	var ids []int64
	err := consultar(ctx, q, `
		SELECT fk.object_id, ps.name, p.name, fk.name, fk.is_system_named, rs.name, r.name, pc.name, rc.name,
		       fk.delete_referential_action_desc, fk.update_referential_action_desc
		FROM sys.foreign_keys fk
		JOIN sys.tables p ON p.object_id = fk.parent_object_id
		JOIN sys.schemas ps ON ps.schema_id = p.schema_id
		JOIN sys.tables r ON r.object_id = fk.referenced_object_id
		JOIN sys.schemas rs ON rs.schema_id = r.schema_id
		JOIN sys.foreign_key_columns fkc ON fkc.constraint_object_id = fk.object_id
		JOIN sys.columns pc ON pc.object_id = fkc.parent_object_id AND pc.column_id = fkc.parent_column_id
		JOIN sys.columns rc ON rc.object_id = fkc.referenced_object_id AND rc.column_id = fkc.referenced_column_id
		WHERE p.is_ms_shipped = 0
		ORDER BY fk.object_id, fkc.constraint_column_id`, func(r *sql.Rows) error {
		var id int64
		var pEsq, pTab, nom, rEsq, rTab, col, refCol, borrar, actualizar string
		var sistema bool
		if err := r.Scan(&id, &pEsq, &pTab, &nom, &sistema, &rEsq, &rTab, &col, &refCol, &borrar, &actualizar); err != nil {
			return err
		}
		n := nombreObjeto(pEsq, pTab)
		if tabla(n) == nil {
			return nil
		}
		f, ok := fks[id]
		if !ok {
			if sistema {
				nom = ""
			}
			f = &esquema.LlaveForanea{Nombre: nom, Tabla: nombreObjeto(rEsq, rTab), AlBorrar: reglaFK(borrar), AlActualizar: reglaFK(actualizar)}
			fks[id] = f
			propia[id] = n
			ids = append(ids, id)
		}
		f.Columnas = append(f.Columnas, col)
		f.RefColumnas = append(f.RefColumnas, refCol)
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		t := tabla(propia[id])
		t.FKs = append(t.FKs, *fks[id])
	}
	return nil
}

// ---------------------------------------------------------------- Módulos

func leerModulos(ctx context.Context, q Querier, e *esquema.Esquema, indicesVista map[string][]esquema.Indice) error {
	type param struct {
		id                  int
		nombre, tipo        string
		salida, soloLectura bool
	}
	params := map[int64][]param{}
	err := consultar(ctx, q, `
		SELECT p.object_id, p.parameter_id, p.name, ty.name, SCHEMA_NAME(ty.schema_id), ty.is_user_defined,
		       p.max_length, p.precision, p.scale, p.is_output, p.is_readonly
		FROM sys.parameters p
		JOIN sys.types ty ON ty.user_type_id = p.user_type_id
		JOIN sys.objects o ON o.object_id = p.object_id
		WHERE o.is_ms_shipped = 0 AND o.type IN ('FN', 'IF', 'TF', 'P')
		ORDER BY p.object_id, p.parameter_id`, func(r *sql.Rows) error {
		var obj int64
		var p param
		var tipo, esqTipo string
		var definido bool
		var largo, precision, escala int
		if err := r.Scan(&obj, &p.id, &p.nombre, &tipo, &esqTipo, &definido, &largo, &precision, &escala, &p.salida, &p.soloLectura); err != nil {
			return err
		}
		p.tipo = nombreTipo(tipo, esqTipo, definido, largo, precision, escala)
		params[obj] = append(params[obj], p)
		return nil
	})
	if err != nil {
		return err
	}

	type modTexto struct {
		id                int64
		esq, nombre, tipo string
		definicion        sql.NullString
	}
	var mods []modTexto
	err = consultar(ctx, q, `
		SELECT o.object_id, s.name, o.name, RTRIM(o.type), CAST(m.definition AS nvarchar(max))
		FROM sys.objects o
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN sys.sql_modules m ON m.object_id = o.object_id
		WHERE o.is_ms_shipped = 0 AND o.type IN ('FN', 'IF', 'TF', 'P', 'V')
		ORDER BY s.name, o.name`, func(r *sql.Rows) error {
		var m modTexto
		if err := r.Scan(&m.id, &m.esq, &m.nombre, &m.tipo, &m.definicion); err != nil {
			return err
		}
		if m.esq == "dbo" && internas[m.nombre] {
			return nil
		}
		mods = append(mods, m)
		return nil
	})
	if err != nil {
		return err
	}

	claves := map[int64]string{} // object_id → clave del objeto (para las dependencias)
	var funciones []*esquema.Funcion
	var vistas []*esquema.Vista
	porID := map[int64]*[]string{}
	for _, m := range mods {
		n := nombreObjeto(m.esq, m.nombre)
		if !m.definicion.Valid {
			return fmt.Errorf("no se pudo leer la definición de %s: está cifrada (WITH ENCRYPTION) o el usuario necesita el permiso VIEW DEFINITION", n)
		}
		def := modulo(m.definicion.String)
		if m.tipo == "V" {
			v := &esquema.Vista{Nombre: n, Definicion: def, Indices: indicesVista[n]}
			vistas = append(vistas, v)
			claves[m.id] = v.Clave()
			porID[m.id] = &v.Depende
			continue
		}
		f := &esquema.Funcion{Nombre: n, Procedimiento: m.tipo == "P", Definicion: def}
		var tipos, args []string
		for _, p := range params[m.id] {
			if p.id == 0 { // el valor de retorno de una función escalar
				f.Retorno = p.tipo
				continue
			}
			a := p.nombre + " " + p.tipo
			if p.soloLectura {
				a += " READONLY"
			}
			if p.salida {
				a += " OUTPUT"
			}
			args = append(args, a)
			tipos = append(tipos, p.tipo)
		}
		if m.tipo == "IF" || m.tipo == "TF" {
			f.Retorno = "TABLE"
		}
		f.Tipos = strings.Join(tipos, ", ")
		f.Argumentos = strings.Join(args, ", ")
		f.Identidad = f.Argumentos
		funciones = append(funciones, f)
		claves[m.id] = f.Clave()
		porID[m.id] = &f.Depende
	}

	// Qué usa cada módulo: sirve para crearlos y borrarlos en orden.
	if len(porID) > 0 {
		err = consultar(ctx, q, `
			SELECT DISTINCT d.referencing_id, d.referenced_id, RTRIM(ro.type), SCHEMA_NAME(ro.schema_id), ro.name
			FROM sys.sql_expression_dependencies d
			JOIN sys.objects ro ON ro.object_id = d.referenced_id
			WHERE d.referencing_id <> d.referenced_id`, func(r *sql.Rows) error {
			var de, a int64
			var tipo, esq, nombre string
			if err := r.Scan(&de, &a, &tipo, &esq, &nombre); err != nil {
				return err
			}
			dep, ok := porID[de]
			if !ok {
				return nil
			}
			switch {
			case claves[a] != "":
				*dep = append(*dep, claves[a])
			case tipo == "U":
				*dep = append(*dep, esquema.ClaveTabla(nombreObjeto(esq, nombre)))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, f := range funciones {
		sort.Strings(f.Depende)
		e.Funciones = append(e.Funciones, *f)
	}
	for _, v := range vistas {
		sort.Strings(v.Depende)
		e.Vistas = append(e.Vistas, *v)
	}
	return nil
}

func leerTriggers(ctx context.Context, q Querier, e *esquema.Esquema) error {
	return consultar(ctx, q, `
		SELECT ps.name, po.name, tr.name, tr.is_disabled, CAST(m.definition AS nvarchar(max))
		FROM sys.triggers tr
		JOIN sys.objects po ON po.object_id = tr.parent_id
		JOIN sys.schemas ps ON ps.schema_id = po.schema_id
		LEFT JOIN sys.sql_modules m ON m.object_id = tr.object_id
		WHERE tr.parent_class = 1 AND tr.is_ms_shipped = 0
		ORDER BY ps.name, po.name, tr.name`, func(r *sql.Rows) error {
		var esq, tab, nom string
		var desactivado bool
		var def sql.NullString
		if err := r.Scan(&esq, &tab, &nom, &desactivado, &def); err != nil {
			return err
		}
		if esq == "dbo" && internas[tab] {
			return nil
		}
		t := esquema.Trigger{Nombre: nom, Tabla: nombreObjeto(esq, tab), Desactivado: desactivado}
		if !def.Valid {
			return fmt.Errorf("no se pudo leer la definición del trigger %s: está cifrado o el usuario necesita el permiso VIEW DEFINITION", t.Etiqueta())
		}
		t.Definicion = modulo(def.String)
		e.Triggers = append(e.Triggers, t)
		return nil
	})
}
