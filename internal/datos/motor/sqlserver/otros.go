package sqlserver

// Secuencias, sinónimos, tipos de tabla, particiones y seguridad por filas (SECURITY POLICY).
// Todos se guardan como esquema.Otro: su nombre y lo que va después de CREATE … nombre.

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// ---------------------------------------------------------------- Lectura

func leerOtros(ctx context.Context, q Querier, e *esquema.Esquema) error {
	for _, leer := range []func(context.Context, Querier, *esquema.Esquema) error{
		leerFuncionesParticion, leerTablasParticionadas, leerSecuencias, leerSinonimos, leerTiposTabla, leerPoliticas,
	} {
		if err := leer(ctx, q, e); err != nil {
			return err
		}
	}
	sort.Slice(e.Otros, func(i, j int) bool { return e.Otros[i].Clave() < e.Otros[j].Clave() })
	return nil
}

func leerSecuencias(ctx context.Context, q Querier, e *esquema.Esquema) error {
	return consultar(ctx, q, `
		SELECT SCHEMA_NAME(s.schema_id), s.name, ty.name, SCHEMA_NAME(ty.schema_id), ty.is_user_defined, s.precision,
		       CONVERT(nvarchar(40), s.start_value), CONVERT(nvarchar(40), s.increment),
		       CONVERT(nvarchar(40), s.minimum_value), CONVERT(nvarchar(40), s.maximum_value),
		       s.is_cycling, s.is_cached, COALESCE(s.cache_size, 0)
		FROM sys.sequences s JOIN sys.types ty ON ty.user_type_id = s.user_type_id
		WHERE s.is_ms_shipped = 0`, func(r *sql.Rows) error {
		var esq, nombre, tipo, esqTipo, inicio, paso, minimo, maximo string
		var definido, ciclo, conCache bool
		var precision, cache int
		if err := r.Scan(&esq, &nombre, &tipo, &esqTipo, &definido, &precision, &inicio, &paso, &minimo, &maximo, &ciclo, &conCache, &cache); err != nil {
			return err
		}
		d := fmt.Sprintf("AS %s START WITH %s INCREMENT BY %s MINVALUE %s MAXVALUE %s",
			nombreTipo(tipo, esqTipo, definido, 0, precision, 0), inicio, paso, minimo, maximo)
		if ciclo {
			d += " CYCLE"
		} else {
			d += " NO CYCLE"
		}
		switch {
		case !conCache:
			d += " NO CACHE"
		case cache > 0:
			d += fmt.Sprintf(" CACHE %d", cache)
		default:
			d += " CACHE"
		}
		e.Otros = append(e.Otros, esquema.Otro{Tipo: esquema.OtroSecuencia, Nombre: nombreObjeto(esq, nombre), Definicion: d})
		return nil
	})
}

func leerSinonimos(ctx context.Context, q Querier, e *esquema.Esquema) error {
	return consultar(ctx, q, `SELECT SCHEMA_NAME(schema_id), name, base_object_name FROM sys.synonyms WHERE is_ms_shipped = 0`, func(r *sql.Rows) error {
		var esq, nombre, destino string
		if err := r.Scan(&esq, &nombre, &destino); err != nil {
			return err
		}
		e.Otros = append(e.Otros, esquema.Otro{Tipo: esquema.OtroSinonimo, Nombre: nombreObjeto(esq, nombre), Definicion: "FOR " + destino})
		return nil
	})
}

// leerTiposTabla: CREATE TYPE … AS TABLE (los que se pasan como parámetro a un procedimiento).
func leerTiposTabla(ctx context.Context, q Querier, e *esquema.Esquema) error {
	type tipo struct {
		nombre  string
		memoria bool
		partes  []string
	}
	tipos := map[int64]*tipo{}
	var ids []int64
	err := consultar(ctx, q, `
		SELECT tt.type_table_object_id, SCHEMA_NAME(tt.schema_id), tt.name, tt.is_memory_optimized,
		       c.name, ty.name, SCHEMA_NAME(ty.schema_id), ty.is_user_defined, c.max_length, c.precision, c.scale, c.is_nullable,
		       CAST(COALESCE(cc.definition, N'') AS nvarchar(max)), CAST(COALESCE(cc.is_persisted, 0) AS bit),
		       CAST(COALESCE(dc.definition, N'') AS nvarchar(max)),
		       COALESCE(CAST(ic.seed_value AS nvarchar(40)), N''), COALESCE(CAST(ic.increment_value AS nvarchar(40)), N'')
		FROM sys.table_types tt
		JOIN sys.columns c ON c.object_id = tt.type_table_object_id
		JOIN sys.types ty ON ty.user_type_id = c.user_type_id
		LEFT JOIN sys.computed_columns cc ON cc.object_id = c.object_id AND cc.column_id = c.column_id
		LEFT JOIN sys.default_constraints dc ON dc.object_id = c.default_object_id
		LEFT JOIN sys.identity_columns ic ON ic.object_id = c.object_id AND ic.column_id = c.column_id
		WHERE tt.is_user_defined = 1
		ORDER BY tt.type_table_object_id, c.column_id`, func(r *sql.Rows) error {
		var id int64
		var esq, nombre, col, base, esqTipo, calculada, defecto, semilla, incremento string
		var memoria, definido, nulo, persistida bool
		var largo, precision, escala int
		if err := r.Scan(&id, &esq, &nombre, &memoria, &col, &base, &esqTipo, &definido, &largo, &precision, &escala, &nulo,
			&calculada, &persistida, &defecto, &semilla, &incremento); err != nil {
			return err
		}
		t := tipos[id]
		if t == nil {
			t = &tipo{nombre: nombreObjeto(esq, nombre), memoria: memoria}
			tipos[id] = t
			ids = append(ids, id)
		}
		c := esquema.Columna{Nombre: col, Tipo: nombreTipo(base, esqTipo, definido, largo, precision, escala), Nulo: nulo}
		if calculada != "" {
			c.Tipo = "AS " + calculada
			if persistida {
				c.Tipo += " PERSISTED"
			} else {
				c.Nulo = true // en una calculada sin PERSISTED no se puede escribir NOT NULL
			}
		} else {
			c.Defecto = sinParentesis(defecto)
			if semilla != "" {
				c.Identidad = "a:" + semilla + "," + incremento
			}
		}
		t.partes = append(t.partes, "    "+defColumna(c))
		return nil
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	type indice struct {
		tipo             int64
		nombre, clase    string
		pk, uq, agrupado bool
		cols             []string
	}
	var indices []*indice
	anterior := ""
	err = consultar(ctx, q, `
		SELECT i.object_id, i.index_id, COALESCE(i.name, N''), i.type_desc, i.is_primary_key, i.is_unique_constraint, c.name, ic.is_descending_key
		FROM sys.table_types tt
		JOIN sys.indexes i ON i.object_id = tt.type_table_object_id AND i.type IN (1, 2)
		JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id AND ic.key_ordinal > 0
		JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
		ORDER BY i.object_id, i.index_id, ic.key_ordinal`, func(r *sql.Rows) error {
		var id int64
		var num int
		var nombre, clase, col string
		var pk, uq, desc bool
		if err := r.Scan(&id, &num, &nombre, &clase, &pk, &uq, &col, &desc); err != nil {
			return err
		}
		if k := fmt.Sprintf("%d.%d", id, num); k != anterior {
			anterior = k
			indices = append(indices, &indice{tipo: id, nombre: nombre, clase: clase, pk: pk, uq: uq, agrupado: clase == "CLUSTERED"})
		}
		i := indices[len(indices)-1]
		s := citar(col)
		if desc {
			s += " DESC"
		}
		i.cols = append(i.cols, s)
		return nil
	})
	if err != nil {
		return err
	}
	for _, i := range indices {
		t := tipos[i.tipo]
		if t == nil {
			continue
		}
		cols := " (" + strings.Join(i.cols, ", ") + ")"
		switch {
		case i.pk:
			t.partes = append(t.partes, "    PRIMARY KEY "+i.clase+cols)
		case i.uq:
			t.partes = append(t.partes, "    UNIQUE "+i.clase+cols)
		default:
			t.partes = append(t.partes, "    INDEX "+citar(i.nombre)+" "+i.clase+cols)
		}
	}
	err = consultar(ctx, q, `
		SELECT cc.parent_object_id, CAST(cc.definition AS nvarchar(max))
		FROM sys.check_constraints cc JOIN sys.table_types tt ON tt.type_table_object_id = cc.parent_object_id
		ORDER BY 1, 2`, func(r *sql.Rows) error {
		var id int64
		var def string
		if err := r.Scan(&id, &def); err != nil {
			return err
		}
		if t := tipos[id]; t != nil {
			t.partes = append(t.partes, "    CHECK "+def)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		t := tipos[id]
		d := "AS TABLE (\n" + strings.Join(t.partes, ",\n") + "\n)"
		if t.memoria {
			d += " WITH (MEMORY_OPTIMIZED = ON)"
		}
		e.Otros = append(e.Otros, esquema.Otro{Tipo: esquema.OtroTipoTabla, Nombre: t.nombre, Definicion: d})
	}
	return nil
}

func leerFuncionesParticion(ctx context.Context, q Querier, e *esquema.Esquema) error {
	type funcion struct {
		nombre, tipo, lado string
		valores            []string
	}
	funciones := map[int]*funcion{}
	var ids []int
	err := consultar(ctx, q, `
		SELECT f.function_id, f.name, ty.name, p.max_length, p.precision, p.scale, f.boundary_value_on_right
		FROM sys.partition_functions f
		JOIN sys.partition_parameters p ON p.function_id = f.function_id AND p.parameter_id = 1
		JOIN sys.types ty ON ty.user_type_id = p.system_type_id
		WHERE f.is_system = 0 ORDER BY f.function_id`, func(r *sql.Rows) error {
		var id, largo, precision, escala int
		var f funcion
		var derecha bool
		if err := r.Scan(&id, &f.nombre, &f.tipo, &largo, &precision, &escala, &derecha); err != nil {
			return err
		}
		f.tipo = nombreTipo(f.tipo, "", false, largo, precision, escala)
		f.lado = map[bool]string{true: "RIGHT", false: "LEFT"}[derecha]
		funciones[id] = &f
		ids = append(ids, id)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	// Las fechas, en ISO 8601 (estilo 126): no dependen del idioma de la sesión.
	err = consultar(ctx, q, `
		SELECT v.function_id,
		       CASE CONVERT(nvarchar(128), SQL_VARIANT_PROPERTY(v.value, 'BaseType'))
		            WHEN 'date' THEN CONVERT(nvarchar(4000), CAST(v.value AS date), 126)
		            WHEN 'datetime' THEN CONVERT(nvarchar(4000), CAST(v.value AS datetime), 126)
		            WHEN 'smalldatetime' THEN CONVERT(nvarchar(4000), CAST(v.value AS smalldatetime), 126)
		            WHEN 'datetime2' THEN CONVERT(nvarchar(4000), CAST(v.value AS datetime2), 126)
		            WHEN 'datetimeoffset' THEN CONVERT(nvarchar(4000), CAST(v.value AS datetimeoffset), 126)
		            ELSE CONVERT(nvarchar(4000), v.value) END,
		       COALESCE(CONVERT(nvarchar(128), SQL_VARIANT_PROPERTY(v.value, 'BaseType')), N'')
		FROM sys.partition_range_values v ORDER BY v.function_id, v.boundary_id`, func(r *sql.Rows) error {
		var id int
		var valor sql.NullString
		var tipo string
		if err := r.Scan(&id, &valor, &tipo); err != nil {
			return err
		}
		f := funciones[id]
		if f == nil {
			return nil
		}
		s := valor.String
		switch {
		case !valor.Valid:
			s = "NULL"
		case !numerico[tipo]:
			s = texto(s)
		}
		f.valores = append(f.valores, s)
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		f := funciones[id]
		e.Otros = append(e.Otros, esquema.Otro{Tipo: esquema.OtroFuncionParticion, Nombre: f.nombre,
			Definicion: fmt.Sprintf("(%s) AS RANGE %s FOR VALUES (%s)", f.tipo, f.lado, strings.Join(f.valores, ", "))})
	}
	// Un esquema de partición tiene a veces un grupo de archivos de más (NEXT USED): no cuenta.
	var actual *esquema.Otro
	grupos := map[string][]string{}
	var orden []*esquema.Otro
	err = consultar(ctx, q, `
		SELECT s.name, f.name, g.name
		FROM sys.partition_schemes s
		JOIN sys.partition_functions f ON f.function_id = s.function_id
		JOIN sys.destination_data_spaces d ON d.partition_scheme_id = s.data_space_id AND d.destination_id <= f.fanout
		JOIN sys.filegroups g ON g.data_space_id = d.data_space_id
		WHERE s.is_system = 0 ORDER BY s.name, d.destination_id`, func(r *sql.Rows) error {
		var nombre, funcion, grupo string
		if err := r.Scan(&nombre, &funcion, &grupo); err != nil {
			return err
		}
		if actual == nil || actual.Nombre != nombre {
			actual = &esquema.Otro{Tipo: esquema.OtroEsquemaParticion, Nombre: nombre, Definicion: "AS PARTITION " + citar(funcion),
				Depende: []string{esquema.OtroFuncionParticion + ":" + funcion}}
			orden = append(orden, actual)
		}
		grupos[nombre] = append(grupos[nombre], corchetes(grupo))
		return nil
	})
	if err != nil {
		return err
	}
	for _, o := range orden {
		gs := grupos[o.Nombre]
		iguales := true
		for _, g := range gs {
			iguales = iguales && g == gs[0]
		}
		if iguales {
			o.Definicion += " ALL TO (" + gs[0] + ")"
		} else {
			o.Definicion += " TO (" + strings.Join(gs, ", ") + ")"
		}
		e.Otros = append(e.Otros, *o)
	}
	return nil
}

var numerico = map[string]bool{"tinyint": true, "smallint": true, "int": true, "bigint": true, "bit": true,
	"decimal": true, "numeric": true, "float": true, "real": true, "money": true, "smallmoney": true}

func leerTablasParticionadas(ctx context.Context, q Querier, e *esquema.Esquema) error {
	return consultar(ctx, q, `
		SELECT SCHEMA_NAME(t.schema_id), t.name, s.name, c.name
		FROM sys.tables t
		JOIN sys.indexes i ON i.object_id = t.object_id AND i.index_id IN (0, 1)
		JOIN sys.partition_schemes s ON s.data_space_id = i.data_space_id
		JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id AND ic.partition_ordinal = 1
		JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
		WHERE t.is_ms_shipped = 0`, func(r *sql.Rows) error {
		var esq, tab, particion, col string
		if err := r.Scan(&esq, &tab, &particion, &col); err != nil {
			return err
		}
		if t := e.Buscar(nombreObjeto(esq, tab)); t != nil {
			t.Particion = "ON " + citar(particion) + " (" + citar(col) + ")"
		}
		return nil
	})
}

func leerPoliticas(ctx context.Context, q Querier, e *esquema.Esquema) error {
	type politica struct {
		o          esquema.Otro
		opciones   string
		predicados []string
	}
	politicas := map[int64]*politica{}
	var ids []int64
	err := consultar(ctx, q, `
		SELECT p.object_id, SCHEMA_NAME(p.schema_id), p.name, p.is_enabled, p.is_schema_bound,
		       COALESCE(pr.predicate_type_desc, N''), CAST(COALESCE(pr.predicate_definition, N'') AS nvarchar(max)),
		       COALESCE(pr.operation_desc, N''), COALESCE(SCHEMA_NAME(o.schema_id), N''), COALESCE(o.name, N'')
		FROM sys.security_policies p
		LEFT JOIN sys.security_predicates pr ON pr.object_id = p.object_id
		LEFT JOIN sys.objects o ON o.object_id = pr.target_object_id
		WHERE p.is_ms_shipped = 0 ORDER BY p.object_id`, func(r *sql.Rows) error {
		var id int64
		var esq, nombre, tipo, def, operacion, tEsq, tab string
		var activa, atada bool
		if err := r.Scan(&id, &esq, &nombre, &activa, &atada, &tipo, &def, &operacion, &tEsq, &tab); err != nil {
			return err
		}
		p := politicas[id]
		if p == nil {
			on := map[bool]string{true: "ON", false: "OFF"}
			p = &politica{o: esquema.Otro{Tipo: esquema.OtroPoliticaSeguridad, Nombre: nombreObjeto(esq, nombre)},
				opciones: fmt.Sprintf("WITH (STATE = %s, SCHEMABINDING = %s)", on[activa], on[atada])}
			politicas[id] = p
			ids = append(ids, id)
		}
		if tipo == "" {
			return nil
		}
		s := fmt.Sprintf("    ADD %s PREDICATE %s ON %s.%s", tipo, sinParentesis(def), citar(tEsq), citar(tab))
		if operacion != "" {
			s += " " + operacion
		}
		p.predicados = append(p.predicados, s)
		if k := esquema.ClaveTabla(nombreObjeto(tEsq, tab)); len(p.o.Depende) == 0 || !contiene(p.o.Depende, k) {
			p.o.Depende = append(p.o.Depende, k)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		p := politicas[id]
		sort.Strings(p.predicados)
		sort.Strings(p.o.Depende)
		if len(p.predicados) > 0 {
			p.o.Definicion = strings.Join(p.predicados, ",\n") + "\n"
		}
		p.o.Definicion += p.opciones
		e.Otros = append(e.Otros, p.o)
	}
	return nil
}

func contiene(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- DDL

var claseOtro = map[string]string{
	esquema.OtroSecuencia: "SEQUENCE", esquema.OtroSinonimo: "SYNONYM", esquema.OtroTipoTabla: "TYPE",
	esquema.OtroFuncionParticion: "PARTITION FUNCTION", esquema.OtroEsquemaParticion: "PARTITION SCHEME",
	esquema.OtroPoliticaSeguridad: "SECURITY POLICY",
}

func (Dialecto) DDLOtro(o esquema.Otro) string { return crearOtro(o) + "\n" }

func nombreDeOtro(o esquema.Otro) string {
	if o.Tipo == esquema.OtroFuncionParticion || o.Tipo == esquema.OtroEsquemaParticion {
		return citar(o.Nombre) // no pertenecen a un esquema
	}
	return citarTabla(o.Nombre)
}

func crearOtro(o esquema.Otro) string {
	sep := " "
	if strings.HasPrefix(o.Definicion, "    ") {
		sep = "\n"
	}
	return "CREATE " + claseOtro[o.Tipo] + " " + nombreDeOtro(o) + sep + o.Definicion + ";"
}

func quitarOtro(o esquema.Otro) string {
	return "DROP " + claseOtro[o.Tipo] + " " + nombreDeOtro(o) + ";"
}

// ---------------------------------------------------------------- Generar

type otros struct {
	quitarPoliticas, quitarTiposTabla []string // antes y después de quitar los módulos
	antesDeTablas, despuesDeTablas    []string
	borrar                            []string // cuando ya no hay tablas ni módulos que los usen
	ponerPoliticas, avisos            []string
}

var (
	reSecuencia = regexp.MustCompile(`^AS (.+?) START WITH (\S+) (INCREMENT BY .*)$`)
	reParticion = regexp.MustCompile(`(?s)^(\(.*?\) AS RANGE (?:LEFT|RIGHT)) FOR VALUES \((.*)\)$`)
)

// tiposTablaQueCambian: SQL Server no tiene ALTER TYPE. Para cambiar uno hay que quitar
// antes los procedimientos y funciones que lo reciben.
func tiposTablaQueCambian(a, b esquema.Esquema) map[string]bool {
	out := map[string]bool{}
	for _, oa := range a.Otros {
		if oa.Tipo != esquema.OtroTipoTabla {
			continue
		}
		if ob := b.BuscarOtro(oa.Clave()); ob == nil || ob.Definicion != oa.Definicion {
			out[oa.Nombre] = true
		}
	}
	return out
}

// planificarOtros: tocadas son las tablas con columnas que cambian; rehechos, los módulos que
// se quitan y se vuelven a crear.
func planificarOtros(a, b esquema.Esquema, tocadas, rehechos map[string]bool) otros {
	var x otros
	cambiosTipo := tiposTablaQueCambian(a, b)
	estorba := func(o esquema.Otro) bool { // la política impide cambiar lo que usa
		for _, d := range o.Depende {
			if tocadas[d] || b.Buscar(strings.TrimPrefix(d, "tabla:")) == nil {
				return true
			}
		}
		for k := range rehechos {
			_, n, _ := strings.Cut(k, ":")
			n, _, _ = strings.Cut(n, "(")
			if esquema.Menciona(o.Definicion, n[strings.LastIndex(n, ".")+1:]) {
				return true
			}
		}
		return false
	}
	orden := func(e esquema.Esquema, tipo string) []esquema.Otro {
		var out []esquema.Otro
		for _, o := range e.Otros {
			if o.Tipo == tipo {
				out = append(out, o)
			}
		}
		return out
	}
	manual := func(o esquema.Otro, porque string) {
		x.antesDeTablas = append(x.antesDeTablas, "-- marga: cambia a mano "+o.Etiqueta())
		x.avisos = append(x.avisos, "Marga no cambia "+o.Etiqueta()+": "+porque)
	}

	for _, ob := range orden(b, esquema.OtroSecuencia) {
		oa := a.BuscarOtro(ob.Clave())
		if oa == nil {
			x.antesDeTablas = append(x.antesDeTablas, crearOtro(ob))
			continue
		}
		if oa.Definicion == ob.Definicion {
			continue
		}
		ma, mb := reSecuencia.FindStringSubmatch(oa.Definicion), reSecuencia.FindStringSubmatch(ob.Definicion)
		if ma == nil || mb == nil || ma[1] != mb[1] {
			manual(ob, "SQL Server no permite cambiar el tipo de una secuencia; hay que borrarla y crearla.")
			continue
		}
		if ma[3] != mb[3] {
			x.antesDeTablas = append(x.antesDeTablas, "ALTER SEQUENCE "+citarTabla(ob.Nombre)+" "+mb[3]+";")
		}
		if ma[2] != mb[2] {
			manual(ob, fmt.Sprintf("su inicio pasó de %s a %s, y reiniciarla en otros entornos podría repetir números ya usados.", ma[2], mb[2]))
		}
	}

	for _, ob := range orden(b, esquema.OtroTipoTabla) {
		if a.BuscarOtro(ob.Clave()) == nil || cambiosTipo[ob.Nombre] {
			x.antesDeTablas = append(x.antesDeTablas, crearOtro(ob))
		}
	}
	for _, oa := range orden(a, esquema.OtroTipoTabla) {
		if cambiosTipo[oa.Nombre] {
			x.quitarTiposTabla = append(x.quitarTiposTabla, quitarOtro(oa))
		}
	}

	for _, ob := range orden(b, esquema.OtroFuncionParticion) {
		oa := a.BuscarOtro(ob.Clave())
		switch {
		case oa == nil:
			x.antesDeTablas = append(x.antesDeTablas, crearOtro(ob))
		case oa.Definicion != ob.Definicion:
			ma, mb := reParticion.FindStringSubmatch(oa.Definicion), reParticion.FindStringSubmatch(ob.Definicion)
			if ma == nil || mb == nil || ma[1] != mb[1] {
				manual(ob, "SQL Server no permite cambiar su tipo ni su lado (LEFT o RIGHT); hay que crear otra y mover las tablas.")
				continue
			}
			va, vb := valores(ma[2]), valores(mb[2])
			f := citar(ob.Nombre)
			for _, v := range vb {
				if contiene(va, v) {
					continue
				}
				for _, s := range orden(a, esquema.OtroEsquemaParticion) { // dónde va la partición nueva
					if contiene(s.Depende, ob.Clave()) {
						x.antesDeTablas = append(x.antesDeTablas, fmt.Sprintf("ALTER PARTITION SCHEME %s NEXT USED %s;", citar(s.Nombre), ultimoGrupo(s.Definicion)))
					}
				}
				x.antesDeTablas = append(x.antesDeTablas, fmt.Sprintf("ALTER PARTITION FUNCTION %s() SPLIT RANGE (%s);", f, v))
			}
			for _, v := range va {
				if !contiene(vb, v) {
					x.antesDeTablas = append(x.antesDeTablas, fmt.Sprintf("ALTER PARTITION FUNCTION %s() MERGE RANGE (%s);", f, v))
				}
			}
			x.avisos = append(x.avisos, "Cambian las particiones de "+ob.Nombre+": dividir o juntar particiones con datos mueve filas y bloquea la tabla mientras tanto.")
		}
	}
	for _, ob := range orden(b, esquema.OtroEsquemaParticion) {
		oa := a.BuscarOtro(ob.Clave())
		if oa == nil {
			x.antesDeTablas = append(x.antesDeTablas, crearOtro(ob))
		} else if oa.Definicion != ob.Definicion {
			manual(ob, "cambiar sus grupos de archivos obliga a mover las particiones.")
		}
	}
	for _, tb := range b.Tablas {
		if ta := a.Buscar(tb.Nombre); ta != nil && ta.Particion != tb.Particion {
			x.antesDeTablas = append(x.antesDeTablas, "-- marga: cambia a mano las particiones de "+tb.Nombre)
			x.avisos = append(x.avisos, fmt.Sprintf("Cambian las particiones de %s: hay que rehacer su índice agrupado (CREATE … WITH (DROP_EXISTING = ON) ON …), y se hace a mano.", tb.Nombre))
		}
	}

	for _, oa := range orden(a, esquema.OtroSinonimo) {
		ob := b.BuscarOtro(oa.Clave())
		if ob == nil || ob.Definicion != oa.Definicion {
			x.quitarPoliticas = append(x.quitarPoliticas, quitarOtro(oa))
		}
	}
	for _, ob := range orden(b, esquema.OtroSinonimo) {
		if oa := a.BuscarOtro(ob.Clave()); oa == nil || oa.Definicion != ob.Definicion {
			x.despuesDeTablas = append(x.despuesDeTablas, crearOtro(ob))
		}
	}

	rehechas := map[string]bool{}
	for _, oa := range orden(a, esquema.OtroPoliticaSeguridad) {
		if ob := b.BuscarOtro(oa.Clave()); ob == nil || ob.Definicion != oa.Definicion || estorba(oa) {
			rehechas[oa.Nombre] = true
			x.quitarPoliticas = append(x.quitarPoliticas, quitarOtro(oa))
		}
	}
	for _, ob := range orden(b, esquema.OtroPoliticaSeguridad) {
		if a.BuscarOtro(ob.Clave()) == nil || rehechas[ob.Nombre] {
			x.ponerPoliticas = append(x.ponerPoliticas, lote(crearOtro(ob)))
		}
	}

	for _, tipo := range []string{esquema.OtroSecuencia, esquema.OtroEsquemaParticion, esquema.OtroFuncionParticion} {
		for _, oa := range orden(a, tipo) {
			if b.BuscarOtro(oa.Clave()) == nil {
				x.borrar = append(x.borrar, quitarOtro(oa))
			}
		}
	}
	if len(x.antesDeTablas) > 0 {
		x.antesDeTablas = append(x.antesDeTablas, "GO")
	}
	return x
}

// ultimoGrupo: el grupo de archivos de la última partición de "… ALL TO ([PRIMARY])".
func ultimoGrupo(def string) string {
	i := strings.LastIndex(def, "[")
	return strings.TrimSuffix(def[max(i, 0):], ")")
}

// valores separa "1, N'a, b', NULL" respetando las cadenas.
func valores(s string) []string {
	var out []string
	enCadena := false
	inicio := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\'':
			enCadena = !enCadena
		case s[i] == ',' && !enCadena:
			out = append(out, strings.TrimSpace(s[inicio:i]))
			inicio = i + 1
		}
	}
	if v := strings.TrimSpace(s[inicio:]); v != "" {
		out = append(out, v)
	}
	return out
}
