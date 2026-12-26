package mysql

// Leer el esquema real de la base actual (DATABASE()) desde information_schema.
//
// Lo que MySQL guarda hay que normalizarlo para que dos bases con el mismo
// esquema se lean igual (si no, marga drift y marga verificar verían diferencias
// que no existen):
//   - las vistas traen el nombre de la base en cada columna (`tienda`.`clientes`.`id`);
//   - los CHECK y las expresiones traen el charset de la sesión que los creó (_utf8mb4'…');
//   - los DEFAULT literales vienen sin comillas ("sin nombre", "0.00").

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Tablas internas de Marga que no forman parte del esquema del usuario.
var internas = map[string]bool{"marga_history": true, "marga_esquema": true, "marga_scripts": true, tablaRama: true}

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
	e := esquema.Esquema{Version: esquema.VersionActual, Motor: "mysql", Tablas: []esquema.Tabla{},
		Tipos: []esquema.Enum{}, Funciones: []esquema.Funcion{}, Vistas: []esquema.Vista{}, Triggers: []esquema.Trigger{}}

	var base string
	if err := consultar(ctx, q, `SELECT COALESCE(DATABASE(), '')`, func(r *sql.Rows) error { return r.Scan(&base) }); err != nil {
		return e, err
	}
	if base == "" {
		return e, fmt.Errorf("la conexión no tiene una base seleccionada (agrega /<base> a la cadena de conexión)")
	}

	tablas := map[string]*esquema.Tabla{}
	var orden []string
	tabla := func(n string) *esquema.Tabla { return tablas[n] }

	// 1) Columnas de las tablas (no de las vistas), en su orden
	err := consultar(ctx, q, `
		SELECT c.TABLE_NAME, c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE, c.COLUMN_DEFAULT,
		       c.EXTRA, COALESCE(c.GENERATION_EXPRESSION, ''), c.DATA_TYPE, c.COLUMN_COMMENT
		FROM information_schema.COLUMNS c
		JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
		WHERE c.TABLE_SCHEMA = DATABASE() AND t.TABLE_TYPE = 'BASE TABLE'
		ORDER BY c.TABLE_NAME, c.ORDINAL_POSITION`, func(r *sql.Rows) error {
		var tab, nombre, tipo, nulo, extra, generada, dato, comentario string
		var defecto sql.NullString
		if err := r.Scan(&tab, &nombre, &tipo, &nulo, &defecto, &extra, &generada, &dato, &comentario); err != nil {
			return err
		}
		if internas[tab] {
			return nil
		}
		t, ok := tablas[tab]
		if !ok {
			t = &esquema.Tabla{Nombre: tab, PK: []string{}, FKs: []esquema.LlaveForanea{}, Indices: []esquema.Indice{}}
			tablas[tab] = t
			orden = append(orden, tab)
		}
		c := columna(nombre, tipo, nulo == "YES", defecto, extra, generada, dato)
		c.Comentario = comentario
		t.Columnas = append(t.Columnas, c)
		return nil
	})
	if err != nil {
		return e, err
	}

	if err := leerExtrasTablas(ctx, q, tabla); err != nil {
		return e, err
	}

	// 2) Llave primaria e índices (EXPRESSION, para índices funcionales, existe desde la 8.0.13)
	if err := leerIndices(ctx, q, tabla); err != nil {
		return e, err
	}

	// 3) Llaves foráneas
	fks := map[string]*esquema.LlaveForanea{}
	var fkOrden []string
	err = consultar(ctx, q, `
		SELECT k.TABLE_NAME, k.CONSTRAINT_NAME, k.COLUMN_NAME, k.REFERENCED_TABLE_SCHEMA,
		       k.REFERENCED_TABLE_NAME, k.REFERENCED_COLUMN_NAME, r.DELETE_RULE, r.UPDATE_RULE
		FROM information_schema.KEY_COLUMN_USAGE k
		JOIN information_schema.REFERENTIAL_CONSTRAINTS r
		  ON r.CONSTRAINT_SCHEMA = k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME = k.CONSTRAINT_NAME AND r.TABLE_NAME = k.TABLE_NAME
		WHERE k.TABLE_SCHEMA = DATABASE() AND k.REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY k.TABLE_NAME, k.CONSTRAINT_NAME, k.ORDINAL_POSITION`, func(r *sql.Rows) error {
		var tab, nom, col, refEsq, refTab, refCol, borrar, actualizar string
		if err := r.Scan(&tab, &nom, &col, &refEsq, &refTab, &refCol, &borrar, &actualizar); err != nil {
			return err
		}
		if tabla(tab) == nil {
			return nil
		}
		clave := tab + "\x00" + nom
		f, ok := fks[clave]
		if !ok {
			destino := refTab
			if refEsq != base {
				destino = refEsq + "." + refTab
			}
			f = &esquema.LlaveForanea{Nombre: nom, Tabla: destino, AlBorrar: regla(borrar), AlActualizar: regla(actualizar)}
			fks[clave] = f
			fkOrden = append(fkOrden, clave)
		}
		f.Columnas = append(f.Columnas, col)
		f.RefColumnas = append(f.RefColumnas, refCol)
		return nil
	})
	if err != nil {
		return e, err
	}
	for _, k := range fkOrden {
		tab, _, _ := strings.Cut(k, "\x00")
		tablas[tab].FKs = append(tablas[tab].FKs, *fks[k])
	}

	// 4) CHECK (MySQL 8.0.16+; antes se aceptaban pero se ignoraban)
	if err := leerChecks(ctx, q, tabla); err != nil {
		return e, err
	}

	sort.Strings(orden)
	for _, n := range orden {
		e.Tablas = append(e.Tablas, *tablas[n])
	}

	// 5) Funciones, procedimientos, vistas y triggers
	if err := leerRutinas(ctx, q, &e); err != nil {
		return e, err
	}
	if err := leerVistas(ctx, q, base, &e); err != nil {
		return e, err
	}
	if err := leerTriggers(ctx, q, &e); err != nil {
		return e, err
	}
	if err := leerPermisos(ctx, q, &e); err != nil {
		return e, err
	}
	return e, nil
}

// regla: ON DELETE / ON UPDATE. NO ACTION es lo que MySQL reporta cuando no se
// escribió nada, así que se deja vacío (como en PostgreSQL).
func regla(r string) string {
	if r == "NO ACTION" {
		return ""
	}
	return r
}

var (
	reOnUpdate   = regexp.MustCompile(`(?i)on update (\S+)`)
	reIntroducir = regexp.MustCompile(`_(utf8mb4|utf8mb3|utf8|latin1|ascii|ucs2|utf16|utf16le|utf32|cp1252)'`)
	reFechaHora  = regexp.MustCompile(`(?i)^(current_timestamp|now|localtime|localtimestamp)(\(\d*\))?$`)
)

// sinCharset quita los prefijos de charset (_utf8mb4'x' → 'x'): dependen de la
// sesión que creó el objeto, no del esquema. Los \' de information_schema
// también se vuelven comillas normales.
func sinCharset(s string) string {
	s = strings.ReplaceAll(s, `\'`, `'`)
	return reIntroducir.ReplaceAllString(s, "'")
}

// columna arma una Columna a partir de information_schema.COLUMNS.
func columna(nombre, tipo string, nulo bool, defecto sql.NullString, extra, generada, dato string) esquema.Columna {
	c := esquema.Columna{Nombre: nombre, Tipo: tipo, Nulo: nulo}
	ex := strings.ToLower(extra)
	if strings.Contains(ex, "auto_increment") {
		c.Identidad = "d" // como GENERATED BY DEFAULT: se puede escribir un valor a mano
	}
	if generada != "" {
		modo := "VIRTUAL"
		if strings.Contains(ex, "stored") {
			modo = "STORED"
		}
		expr := sinCharset(generada)
		if !(strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")")) {
			expr = "(" + expr + ")"
		}
		c.Tipo += " GENERATED ALWAYS AS " + expr + " " + modo
		return c
	}
	if defecto.Valid {
		c.Defecto = literal(defecto.String, strings.Contains(ex, "default_generated"), dato)
	}
	if m := reOnUpdate.FindStringSubmatch(extra); m != nil {
		if c.Defecto == "" {
			c.Defecto = "NULL"
		}
		c.Defecto += " ON UPDATE " + strings.ToUpper(m[1])
	}
	return c
}

// literal escribe un DEFAULT como va en el DDL.
func literal(v string, expresion bool, dato string) string {
	if expresion {
		if reFechaHora.MatchString(v) {
			return strings.ToUpper(v)
		}
		return "(" + sinCharset(v) + ")"
	}
	switch dato {
	case "tinyint", "smallint", "mediumint", "int", "integer", "bigint", "decimal", "numeric", "float", "double", "real":
		if _, err := strconv.ParseFloat(v, 64); err == nil {
			return v
		}
	case "bit":
		return v // b'1'
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(v) + "'"
}

// ---------------------------------------------------------------- Índices y CHECK

func leerIndices(ctx context.Context, q Querier, tabla func(string) *esquema.Tabla) error {
	type parte struct {
		col, expr, orden string
		sub              sql.NullInt64
	}
	type idx struct {
		tabla, nombre, tipo string
		unico               bool
		partes              []parte
	}
	var lista []*idx
	porNombre := map[string]*idx{}
	leer := func(conExpresion bool) error {
		lista, porNombre = nil, map[string]*idx{}
		expr := "''"
		if conExpresion {
			expr = "COALESCE(EXPRESSION, '')"
		}
		return consultar(ctx, q, `
			SELECT TABLE_NAME, INDEX_NAME, NON_UNIQUE, COALESCE(COLUMN_NAME, ''), `+expr+`,
			       SUB_PART, COALESCE(COLLATION, 'A'), INDEX_TYPE
			FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA = DATABASE()
			ORDER BY TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX`, func(r *sql.Rows) error {
			var tab, nom, col, ex, orden, tipo string
			var noUnico int
			var sub sql.NullInt64
			if err := r.Scan(&tab, &nom, &noUnico, &col, &ex, &sub, &orden, &tipo); err != nil {
				return err
			}
			if tabla(tab) == nil {
				return nil
			}
			k := tab + "\x00" + nom
			i, ok := porNombre[k]
			if !ok {
				i = &idx{tabla: tab, nombre: nom, tipo: tipo, unico: noUnico == 0}
				porNombre[k] = i
				lista = append(lista, i)
			}
			i.partes = append(i.partes, parte{col: col, expr: ex, orden: orden, sub: sub})
			return nil
		})
	}
	if err := leer(true); err != nil {
		if err := leer(false); err != nil { // MySQL < 8.0.13 o MariaDB: sin EXPRESSION
			return err
		}
	}
	for _, i := range lista {
		t := tabla(i.tabla)
		if i.nombre == "PRIMARY" {
			for _, p := range i.partes {
				t.PK = append(t.PK, p.col)
			}
			t.PKNombre = "PRIMARY"
			continue
		}
		var cols []string
		for _, p := range i.partes {
			s := citar(p.col)
			if p.expr != "" {
				s = "(" + sinCharset(p.expr) + ")"
			} else if p.sub.Valid {
				s += fmt.Sprintf("(%d)", p.sub.Int64)
			}
			if p.orden == "D" {
				s += " DESC"
			}
			cols = append(cols, s)
		}
		tipo := ""
		switch {
		case i.tipo == "FULLTEXT":
			tipo = "FULLTEXT "
		case i.tipo == "SPATIAL":
			tipo = "SPATIAL "
		case i.unico:
			tipo = "UNIQUE "
		}
		t.Indices = append(t.Indices, esquema.Indice{
			Nombre: i.nombre, Unico: i.unico,
			Definicion: fmt.Sprintf("CREATE %sINDEX %s ON %s (%s)", tipo, citar(i.nombre), citarTabla(i.tabla), strings.Join(cols, ", ")),
		})
	}
	return nil
}

func leerChecks(ctx context.Context, q Querier, tabla func(string) *esquema.Tabla) error {
	leer := func(conEnforced bool) error {
		enf := "'YES'"
		if conEnforced {
			enf = "tc.ENFORCED"
		}
		return consultar(ctx, q, `
			SELECT tc.TABLE_NAME, cc.CONSTRAINT_NAME, cc.CHECK_CLAUSE, `+enf+`
			FROM information_schema.TABLE_CONSTRAINTS tc
			JOIN information_schema.CHECK_CONSTRAINTS cc
			  ON cc.CONSTRAINT_SCHEMA = tc.CONSTRAINT_SCHEMA AND cc.CONSTRAINT_NAME = tc.CONSTRAINT_NAME
			WHERE tc.TABLE_SCHEMA = DATABASE() AND tc.CONSTRAINT_TYPE = 'CHECK'
			ORDER BY tc.TABLE_NAME, cc.CONSTRAINT_NAME`, func(r *sql.Rows) error {
			var tab, nom, clausula, enforced string
			if err := r.Scan(&tab, &nom, &clausula, &enforced); err != nil {
				return err
			}
			t := tabla(tab)
			if t == nil {
				return nil
			}
			def := "CHECK " + sinCharset(clausula)
			if !strings.HasPrefix(clausula, "(") {
				def = "CHECK (" + sinCharset(clausula) + ")"
			}
			if enforced == "NO" {
				def += " NOT ENFORCED"
			}
			t.Checks = append(t.Checks, esquema.Check{Nombre: nom, Definicion: def})
			return nil
		})
	}
	if err := leer(true); err != nil {
		// Sin ENFORCED (MariaDB) o sin CHECK_CONSTRAINTS (MySQL < 8.0.16): sin CHECK.
		if err := leer(false); err != nil {
			return nil
		}
	}
	return nil
}

// ---------------------------------------------------------------- Rutinas

var reDefiner = regexp.MustCompile("(?i)^CREATE\\s+DEFINER\\s*=\\s*(`[^`]*`|'[^']*'|[^@\\s]+)@(`[^`]*`|'[^']*'|\\S+)\\s+")

// sinPuntoYComa: MySQL guarda el cuerpo con el ";" final si la sentencia no era
// la última del script; no es parte de la definición.
func sinPuntoYComa(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), ";"))
}

// sinDefiner quita "DEFINER=`root`@`localhost`": depende del usuario que creó el
// objeto, y en otro servidor ese usuario puede no existir.
func sinDefiner(s string) string { return reDefiner.ReplaceAllString(strings.TrimSpace(s), "CREATE ") }

func leerRutinas(ctx context.Context, q Querier, e *esquema.Esquema) error {
	type param struct{ modo, nombre, tipo string }
	params := map[string][]param{}
	err := consultar(ctx, q, `
		SELECT SPECIFIC_NAME, ROUTINE_TYPE, COALESCE(PARAMETER_MODE, ''), COALESCE(PARAMETER_NAME, ''), DTD_IDENTIFIER
		FROM information_schema.PARAMETERS
		WHERE SPECIFIC_SCHEMA = DATABASE() AND ORDINAL_POSITION > 0
		ORDER BY SPECIFIC_NAME, ROUTINE_TYPE, ORDINAL_POSITION`, func(r *sql.Rows) error {
		var nom, tipoRutina string
		var p param
		if err := r.Scan(&nom, &tipoRutina, &p.modo, &p.nombre, &p.tipo); err != nil {
			return err
		}
		k := tipoRutina + ":" + nom
		params[k] = append(params[k], p)
		return nil
	})
	if err != nil {
		return err
	}

	var rutinas []esquema.Funcion
	err = consultar(ctx, q, `
		SELECT ROUTINE_NAME, ROUTINE_TYPE, COALESCE(DTD_IDENTIFIER, ''), SECURITY_TYPE
		FROM information_schema.ROUTINES
		WHERE ROUTINE_SCHEMA = DATABASE()
		ORDER BY ROUTINE_NAME, ROUTINE_TYPE`, func(r *sql.Rows) error {
		var f esquema.Funcion
		var tipoRutina, seguridad string
		if err := r.Scan(&f.Nombre, &tipoRutina, &f.Retorno, &seguridad); err != nil {
			return err
		}
		f.Procedimiento = tipoRutina == "PROCEDURE"
		f.SecurityDefiner = seguridad == "DEFINER"
		var tipos, args []string
		for _, p := range params[tipoRutina+":"+f.Nombre] {
			a := citar(p.nombre) + " " + p.tipo
			if f.Procedimiento {
				a = p.modo + " " + a
			}
			args = append(args, a)
			if p.modo == "" || p.modo == "IN" {
				tipos = append(tipos, p.tipo)
			}
		}
		f.Tipos = strings.Join(tipos, ", ")
		f.Argumentos = strings.Join(args, ", ")
		f.Identidad = f.Argumentos
		rutinas = append(rutinas, f)
		return nil
	})
	if err != nil {
		return err
	}

	// La definición completa sale de SHOW CREATE (information_schema solo da el cuerpo).
	for i := range rutinas {
		f := &rutinas[i]
		orden := "SHOW CREATE FUNCTION "
		if f.Procedimiento {
			orden = "SHOW CREATE PROCEDURE "
		}
		rows, err := q.QueryContext(ctx, orden+"`"+strings.ReplaceAll(f.Nombre, "`", "``")+"`")
		if err != nil {
			return err
		}
		cols, _ := rows.Columns()
		if rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for j := range vals {
				ptrs[j] = &vals[j]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return err
			}
			// Columnas: nombre, sql_mode, "Create Function"/"Create Procedure", …
			if len(vals) > 2 && vals[2].Valid {
				f.Definicion = sinPuntoYComa(sinDefiner(vals[2].String))
			}
		}
		rows.Close()
		if f.Definicion == "" {
			return fmt.Errorf("no se pudo leer la definición de %s: el usuario necesita ser su dueño o tener el permiso SHOW_ROUTINE", f.Firma())
		}
		e.Funciones = append(e.Funciones, *f)
	}
	return nil
}

// ---------------------------------------------------------------- Vistas

func leerVistas(ctx context.Context, q Querier, base string, e *esquema.Esquema) error {
	prefijo := "`" + strings.ReplaceAll(base, "`", "``") + "`."
	err := consultar(ctx, q, `
		SELECT TABLE_NAME, VIEW_DEFINITION, CHECK_OPTION, SECURITY_TYPE
		FROM information_schema.VIEWS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME`, func(r *sql.Rows) error {
		var v esquema.Vista
		var revision, seguridad string
		if err := r.Scan(&v.Nombre, &v.Definicion, &revision, &seguridad); err != nil {
			return err
		}
		if v.Definicion == "" {
			return fmt.Errorf("no se pudo leer la definición de la vista %s: el usuario necesita el permiso SHOW VIEW", v.Nombre)
		}
		v.Definicion = sinCharset(strings.ReplaceAll(v.Definicion, prefijo, ""))
		var op []string
		if seguridad == "INVOKER" {
			op = append(op, "security=invoker")
		}
		if revision != "NONE" && revision != "" {
			op = append(op, "check_option="+strings.ToLower(revision))
		}
		v.Opciones = strings.Join(op, ",")
		e.Vistas = append(e.Vistas, v)
		return nil
	})
	if err != nil || len(e.Vistas) == 0 {
		return err
	}
	// Qué tablas y vistas usa cada vista (MySQL 8.0.13+). Sirve para crearlas en orden.
	esVista := map[string]bool{}
	for _, v := range e.Vistas {
		esVista[v.Nombre] = true
	}
	deps := map[string][]string{}
	_ = consultar(ctx, q, `
		SELECT VIEW_NAME, TABLE_NAME FROM information_schema.VIEW_TABLE_USAGE
		WHERE VIEW_SCHEMA = DATABASE() AND TABLE_SCHEMA = DATABASE()
		ORDER BY VIEW_NAME, TABLE_NAME`, func(r *sql.Rows) error {
		var v, t string
		if err := r.Scan(&v, &t); err != nil {
			return err
		}
		if esVista[t] {
			deps[v] = append(deps[v], "vista:"+t)
		} else {
			deps[v] = append(deps[v], esquema.ClaveTabla(t))
		}
		return nil
	}) // sin la tabla (MySQL antiguo o MariaDB) se crean por nombre
	for i := range e.Vistas {
		e.Vistas[i].Depende = deps[e.Vistas[i].Nombre]
	}
	return nil
}

// ---------------------------------------------------------------- Triggers

func leerTriggers(ctx context.Context, q Querier, e *esquema.Esquema) error {
	anterior := map[string]string{} // tabla+momento+evento → trigger anterior (para FOLLOWS)
	return consultar(ctx, q, `
		SELECT TRIGGER_NAME, EVENT_OBJECT_TABLE, ACTION_TIMING, EVENT_MANIPULATION, ACTION_STATEMENT, ACTION_ORDER
		FROM information_schema.TRIGGERS
		WHERE TRIGGER_SCHEMA = DATABASE()
		ORDER BY EVENT_OBJECT_TABLE, ACTION_TIMING, EVENT_MANIPULATION, ACTION_ORDER`, func(r *sql.Rows) error {
		var t esquema.Trigger
		var momento, evento, cuerpo string
		var orden int
		if err := r.Scan(&t.Nombre, &t.Tabla, &momento, &evento, &cuerpo, &orden); err != nil {
			return err
		}
		if internas[t.Tabla] {
			return nil
		}
		t.Definicion = fmt.Sprintf("CREATE TRIGGER %s %s %s ON %s FOR EACH ROW", citar(t.Nombre), momento, evento, citar(t.Tabla))
		// Si hay varios triggers para el mismo momento y evento, el orden importa.
		k := t.Tabla + "\x00" + momento + "\x00" + evento
		if prev, ok := anterior[k]; ok && orden > 1 {
			t.Definicion += " FOLLOWS " + citar(prev)
		}
		anterior[k] = t.Nombre
		t.Definicion += " " + sinPuntoYComa(cuerpo)
		e.Triggers = append(e.Triggers, t)
		return nil
	})
}
