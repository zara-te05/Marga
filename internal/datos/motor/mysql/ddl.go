package mysql

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Dialecto escribe objetos del esquema como DDL de MySQL.
type Dialecto struct{}

func (Dialecto) DDLTabla(t esquema.Tabla) string     { return DDLTabla(t) }
func (Dialecto) DDLFuncion(f esquema.Funcion) string { return DDLFuncion(f) }
func (Dialecto) DDLVista(v esquema.Vista) string     { return DDLVista(v) }
func (Dialecto) DDLTrigger(t esquema.Trigger) string { return DDLTrigger(t) }

// DDLEnum: en MySQL los ENUM son un tipo de columna (enum('a','b')), no un objeto
// aparte, así que el esquema de MySQL nunca tiene tipos sueltos.
func (Dialecto) DDLEnum(e esquema.Enum) string { return "" }

// ---------------------------------------------------------------- Nombres

// citar pone acentos graves solo si el nombre los necesita: si tiene caracteres
// fuera de [A-Za-z0-9_$], si son solo dígitos o si es una palabra reservada
// (una columna `order` o `key` es válida, pero hay que citarla).
func citar(n string) string {
	simple := n != ""
	soloDigitos := true
	for _, r := range n {
		if !(r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			simple = false
		}
		if r < '0' || r > '9' {
			soloDigitos = false
		}
	}
	if simple && !soloDigitos && !reservadas[strings.ToUpper(n)] {
		return n
	}
	return "`" + strings.ReplaceAll(n, "`", "``") + "`"
}

// citarTabla cita "tabla" o "otra_base.tabla" (una llave foránea a otra base).
func citarTabla(n string) string {
	if b, t, ok := strings.Cut(n, "."); ok {
		return citar(b) + "." + citar(t)
	}
	return citar(n)
}

func citarLista(cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = citar(c)
	}
	return strings.Join(out, ", ")
}

// Palabras reservadas de MySQL 8.0 (las que no se pueden usar sin citar).
var reservadas = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`ACCESSIBLE ADD ALL ALTER ANALYZE AND AS ASC ASENSITIVE BEFORE BETWEEN BIGINT
	BINARY BLOB BOTH BY CALL CASCADE CASE CHANGE CHAR CHARACTER CHECK COLLATE COLUMN CONDITION CONSTRAINT
	CONTINUE CONVERT CREATE CROSS CUBE CUME_DIST CURRENT_DATE CURRENT_TIME CURRENT_TIMESTAMP CURRENT_USER
	CURSOR DATABASE DATABASES DAY_HOUR DAY_MICROSECOND DAY_MINUTE DAY_SECOND DEC DECIMAL DECLARE DEFAULT
	DELAYED DELETE DENSE_RANK DESC DESCRIBE DETERMINISTIC DISTINCT DISTINCTROW DIV DOUBLE DROP DUAL EACH
	ELSE ELSEIF EMPTY ENCLOSED ESCAPED EXCEPT EXISTS EXIT EXPLAIN FALSE FETCH FIRST_VALUE FLOAT FLOAT4
	FLOAT8 FOR FORCE FOREIGN FROM FULLTEXT FUNCTION GENERATED GET GRANT GROUP GROUPING GROUPS HAVING
	HIGH_PRIORITY HOUR_MICROSECOND HOUR_MINUTE HOUR_SECOND IF IGNORE IN INDEX INFILE INNER INOUT INSENSITIVE
	INSERT INT INT1 INT2 INT3 INT4 INT8 INTEGER INTERSECT INTERVAL INTO IO_AFTER_GTIDS IO_BEFORE_GTIDS IS
	ITERATE JOIN JSON_TABLE KEY KEYS KILL LAG LAST_VALUE LATERAL LEAD LEADING LEAVE LEFT LIKE LIMIT LINEAR
	LINES LOAD LOCALTIME LOCALTIMESTAMP LOCK LONG LONGBLOB LONGTEXT LOOP LOW_PRIORITY MASTER_BIND
	MASTER_SSL_VERIFY_SERVER_CERT MATCH MAXVALUE MEDIUMBLOB MEDIUMINT MEDIUMTEXT MIDDLEINT MINUTE_MICROSECOND
	MINUTE_SECOND MOD MODIFIES NATURAL NOT NO_WRITE_TO_BINLOG NTH_VALUE NTILE NULL NUMERIC OF ON OPTIMIZE
	OPTIMIZER_COSTS OPTION OPTIONALLY OR ORDER OUT OUTER OUTFILE OVER PARTITION PERCENT_RANK PRECISION
	PRIMARY PROCEDURE PURGE RANGE RANK READ READS READ_WRITE REAL RECURSIVE REFERENCES REGEXP RELEASE
	RENAME REPEAT REPLACE REQUIRE RESIGNAL RESTRICT RETURN REVOKE RIGHT RLIKE ROW ROWS ROW_NUMBER SCHEMA
	SCHEMAS SECOND_MICROSECOND SELECT SENSITIVE SEPARATOR SET SHOW SIGNAL SMALLINT SPATIAL SPECIFIC SQL
	SQLEXCEPTION SQLSTATE SQLWARNING SQL_BIG_RESULT SQL_CALC_FOUND_ROWS SQL_SMALL_RESULT SSL STARTING
	STORED STRAIGHT_JOIN SYSTEM TABLE TERMINATED THEN TINYBLOB TINYINT TINYTEXT TO TRAILING TRIGGER TRUE
	UNDO UNION UNIQUE UNLOCK UNSIGNED UPDATE USAGE USE USING UTC_DATE UTC_TIME UTC_TIMESTAMP VALUES
	VARBINARY VARCHAR VARCHARACTER VARYING VIRTUAL WHEN WHERE WHILE WINDOW WITH WRITE XOR YEAR_MONTH ZEROFILL`) {
		reservadas[p] = true
	}
}

// ---------------------------------------------------------------- Tablas

// defColumna: "nombre tipo NOT NULL DEFAULT … AUTO_INCREMENT".
func defColumna(c esquema.Columna) string {
	return citar(c.Nombre) + " " + c.Tipo + Modificadores(c)
}

// Modificadores devuelve " NOT NULL DEFAULT … AUTO_INCREMENT" de una columna.
// (Una columna generada lleva su expresión en Tipo y no admite DEFAULT.)
func Modificadores(c esquema.Columna) string {
	s := ""
	if !c.Nulo {
		s += " NOT NULL"
	}
	if c.Defecto != "" {
		s += " DEFAULT " + c.Defecto
	}
	if c.Identidad != "" {
		s += " AUTO_INCREMENT"
	}
	if c.Comentario != "" {
		s += " COMMENT " + texto(c.Comentario)
	}
	return s
}

func defFK(f esquema.LlaveForanea) string {
	s := fmt.Sprintf("CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
		citar(f.Nombre), citarLista(f.Columnas), citarTabla(f.Tabla), citarLista(f.RefColumnas))
	if f.AlBorrar != "" {
		s += " ON DELETE " + f.AlBorrar
	}
	if f.AlActualizar != "" {
		s += " ON UPDATE " + f.AlActualizar
	}
	return s
}

func defCheck(c esquema.Check) string { return "CONSTRAINT " + citar(c.Nombre) + " " + c.Definicion }

var reIndice = regexp.MustCompile(`^CREATE (UNIQUE |FULLTEXT |SPATIAL )?INDEX (\S+) ON \S+ (.*)$`)

// indiceEnLinea pasa "CREATE UNIQUE INDEX x ON t (a, b)" a "UNIQUE KEY x (a, b)",
// la forma que va dentro de CREATE TABLE.
func indiceEnLinea(i esquema.Indice) string {
	m := reIndice.FindStringSubmatch(i.Definicion)
	if m == nil {
		return ""
	}
	return m[1] + "KEY " + m[2] + " " + m[3]
}

// crearTabla escribe el CREATE TABLE con columnas, llave primaria, índices y
// CHECK. Los índices van dentro porque MySQL exige que una columna AUTO_INCREMENT
// tenga índice desde el momento en que se crea. Las llaves foráneas no: se
// agregan cuando ya existen todas las tablas (pueden apuntar a una que se crea después).
func crearTabla(t esquema.Tabla, conFKs bool) string {
	var partes []string
	for _, c := range t.Columnas {
		partes = append(partes, "    "+defColumna(c))
	}
	if len(t.PK) > 0 {
		partes = append(partes, "    PRIMARY KEY ("+citarLista(t.PK)+")")
	}
	for _, i := range t.Indices {
		if l := indiceEnLinea(i); l != "" {
			partes = append(partes, "    "+l)
		}
	}
	if conFKs {
		for _, f := range t.FKs {
			partes = append(partes, "    "+defFK(f))
		}
	}
	for _, c := range t.Checks {
		partes = append(partes, "    "+defCheck(c))
	}
	s := fmt.Sprintf("CREATE TABLE %s (\n%s\n)", citarTabla(t.Nombre), strings.Join(partes, ",\n"))
	if t.Comentario != "" {
		s += " COMMENT = " + texto(t.Comentario)
	}
	if t.Particion != "" {
		s += "\n" + t.Particion
	}
	return s + ";"
}

// DDLTabla reconstruye la definición completa de la tabla (para mostrarla).
func DDLTabla(t esquema.Tabla) string {
	return crearTabla(t, true) + "\n" + lineas(cambiarPermisos(t.Nombre, nil, t.Permisos))
}

// ---------------------------------------------------------------- Rutinas, vistas y triggers

// conDelimitador envuelve una sentencia con cuerpo compuesto (BEGIN … ; … END) en
// DELIMITER $$ … $$, para que el archivo también se pueda correr en el cliente
// `mysql` o en Workbench. Marga lo interpreta al ejecutar (ver script.go).
func conDelimitador(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), ";")
	if !strings.Contains(s, ";") {
		return s + ";"
	}
	return "DELIMITER $$\n" + s + "$$\nDELIMITER ;"
}

func DDLFuncion(f esquema.Funcion) string { return conDelimitador(f.Definicion) + "\n" }

// DDLVista: CREATE [SQL SECURITY INVOKER] VIEW v AS … [WITH CASCADED CHECK OPTION].
func DDLVista(v esquema.Vista) string {
	return crearVista(v) + lineas(cambiarPermisos(v.Nombre, nil, v.Permisos))
}

func crearVista(v esquema.Vista) string {
	seguridad, revision := opcionesVista(v.Opciones)
	s := "CREATE "
	if seguridad != "" {
		s += "SQL SECURITY " + seguridad + " "
	}
	s += "VIEW " + citar(v.Nombre) + " AS " + v.Definicion
	if revision != "" {
		s += "\nWITH " + revision + " CHECK OPTION"
	}
	return s + ";\n"
}

// opcionesVista lee Opciones ("security=invoker,check_option=cascaded").
func opcionesVista(op string) (seguridad, revision string) {
	for _, o := range strings.Split(op, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(o), "=")
		switch k {
		case "security":
			seguridad = strings.ToUpper(v)
		case "check_option":
			revision = strings.ToUpper(v)
		}
	}
	return
}

func DDLTrigger(t esquema.Trigger) string { return conDelimitador(t.Definicion) + "\n" }
