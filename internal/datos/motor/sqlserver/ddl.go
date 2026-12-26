package sqlserver

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Dialecto escribe objetos del esquema como DDL de SQL Server (T-SQL).
type Dialecto struct{}

func (Dialecto) DDLTabla(t esquema.Tabla) string     { return DDLTabla(t) }
func (Dialecto) DDLFuncion(f esquema.Funcion) string { return DDLFuncion(f) }
func (Dialecto) DDLVista(v esquema.Vista) string     { return DDLVista(v) }
func (Dialecto) DDLTrigger(t esquema.Trigger) string { return DDLTrigger(t) }

// DDLEnum: SQL Server no tiene tipos ENUM (se usa una columna con CHECK).
func (Dialecto) DDLEnum(e esquema.Enum) string { return "" }

// ---------------------------------------------------------------- Nombres

// citar pone corchetes solo si el nombre los necesita: si tiene caracteres fuera de
// [A-Za-z0-9_@#$], si empieza con un dígito, @ o $, o si es una palabra reservada
// (una columna [order] o [user] es válida, pero hay que citarla).
func citar(n string) string {
	simple := n != ""
	for i, r := range n {
		letra := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if i == 0 && !letra && r != '#' {
			simple = false
		}
		if !(letra || r >= '0' && r <= '9' || r == '@' || r == '#' || r == '$') {
			simple = false
		}
	}
	if simple && !reservadas[strings.ToUpper(n)] {
		return n
	}
	return "[" + strings.ReplaceAll(n, "]", "]]") + "]"
}

// citarTabla cita "tabla" (esquema dbo) o "esquema.tabla".
func citarTabla(n string) string {
	if e, t, ok := strings.Cut(n, "."); ok {
		return citar(e) + "." + citar(t)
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

// texto escribe una cadena de T-SQL: N'…' con las comillas duplicadas.
func texto(s string) string { return "N'" + strings.ReplaceAll(s, "'", "''") + "'" }

// nombreObjeto: "tabla" para el esquema dbo, "esquema.tabla" para los demás.
func nombreObjeto(esq, nombre string) string {
	if esq == "dbo" || esq == "" {
		return nombre
	}
	return esq + "." + nombre
}

// esquemaDe: el esquema de "esquema.tabla" ("dbo" si no lo dice).
func esquemaDe(n string) string {
	if e, _, ok := strings.Cut(n, "."); ok {
		return e
	}
	return "dbo"
}

// mismoEsquema: el nombre de un trigger lleva el esquema de su tabla.
func mismoEsquema(tabla, nombre string) string { return nombreObjeto(esquemaDe(tabla), nombre) }

// Palabras reservadas de T-SQL (SQL Server 2022) y las de ODBC que SQL Server
// también rechaza sin corchetes.
var reservadas = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`ADD ALL ALTER AND ANY AS ASC AUTHORIZATION BACKUP BEGIN BETWEEN BREAK BROWSE
	BULK BY CASCADE CASE CHECK CHECKPOINT CLOSE CLUSTERED COALESCE COLLATE COLUMN COMMIT COMPUTE CONSTRAINT
	CONTAINS CONTAINSTABLE CONTINUE CONVERT CREATE CROSS CURRENT CURRENT_DATE CURRENT_TIME CURRENT_TIMESTAMP
	CURRENT_USER CURSOR DATABASE DBCC DEALLOCATE DECLARE DEFAULT DELETE DENY DESC DISK DISTINCT DISTRIBUTED
	DOUBLE DROP DUMP ELSE END ERRLVL ESCAPE EXCEPT EXEC EXECUTE EXISTS EXIT EXTERNAL FETCH FILE FILLFACTOR FOR
	FOREIGN FREETEXT FREETEXTTABLE FROM FULL FUNCTION GOTO GRANT GROUP HAVING HOLDLOCK IDENTITY IDENTITY_INSERT
	IDENTITYCOL IF IN INDEX INNER INSERT INTERSECT INTO IS JOIN KEY KILL LEFT LIKE LINENO LOAD MERGE NATIONAL
	NOCHECK NONCLUSTERED NOT NULL NULLIF OF OFF OFFSETS ON OPEN OPENDATASOURCE OPENQUERY OPENROWSET OPENXML
	OPTION OR ORDER OUTER OVER PERCENT PIVOT PLAN PRECISION PRIMARY PRINT PROC PROCEDURE PUBLIC RAISERROR READ
	READTEXT RECONFIGURE REFERENCES REPLICATION RESTORE RESTRICT RETURN REVERT REVOKE RIGHT ROLLBACK ROWCOUNT
	ROWGUIDCOL RULE SAVE SCHEMA SECURITYAUDIT SELECT SEMANTICKEYPHRASETABLE SEMANTICSIMILARITYDETAILSTABLE
	SEMANTICSIMILARITYTABLE SESSION_USER SET SETUSER SHUTDOWN SOME STATISTICS SYSTEM_USER TABLE TABLESAMPLE
	TEXTSIZE THEN TO TOP TRAN TRANSACTION TRIGGER TRUNCATE TRY_CONVERT TSEQUAL UNION UNIQUE UNPIVOT UPDATE
	UPDATETEXT USE USER VALUES VARYING VIEW WAITFOR WHEN WHERE WHILE WITH WITHIN WRITETEXT
	ABSOLUTE ACTION ADA ALLOCATE ARE ASSERTION AT AVG BIT BIT_LENGTH BOTH CASCADED CAST CATALOG CHAR
	CHAR_LENGTH CHARACTER CHARACTER_LENGTH COLLATION CONNECT CONNECTION CONSTRAINTS CORRESPONDING COUNT DATE
	DAY DEC DECIMAL DEFERRABLE DEFERRED DESCRIBE DESCRIPTOR DIAGNOSTICS DISCONNECT DOMAIN END-EXEC EXCEPTION
	EXTRACT FALSE FIRST FLOAT FORTRAN FOUND GET GLOBAL GO HOUR IMMEDIATE INCLUDE INDICATOR INITIALLY INPUT
	INSENSITIVE INT INTEGER INTERVAL ISOLATION LANGUAGE LAST LEADING LEVEL LOCAL LOWER MATCH MAX MIN MINUTE
	MODULE MONTH NAMES NATURAL NCHAR NEXT NO NONE NUMERIC OCTET_LENGTH ONLY OUTPUT OVERLAPS PAD PARTIAL PASCAL
	POSITION PREPARE PRESERVE PRIOR PRIVILEGES REAL RELATIVE ROWS SECOND SECTION SESSION SIZE SMALLINT SPACE
	SQL SQLCA SQLCODE SQLERROR SQLSTATE SQLWARNING SUBSTRING SUM TEMPORARY TIME TIMESTAMP TIMEZONE_HOUR
	TIMEZONE_MINUTE TRAILING TRANSLATE TRANSLATION TRIM TRUE UNKNOWN UPPER USAGE USING VALUE VARCHAR WHENEVER
	WORK WRITE YEAR ZONE`) {
		reservadas[p] = true
	}
}

// ---------------------------------------------------------------- Columnas

// esCalculada: la columna es calculada (col AS (expr) [PERSISTED]); su "tipo" es la expresión.
func esCalculada(c esquema.Columna) bool { return strings.HasPrefix(c.Tipo, "AS ") }

// identidad escribe IDENTITY(semilla, incremento). Identidad es "a" para (1,1) o
// "a:semilla,incremento" para cualquier otro valor.
func identidad(id string) string {
	if id == "" {
		return ""
	}
	if _, si, ok := strings.Cut(id, ":"); ok {
		return " IDENTITY(" + si + ")"
	}
	return " IDENTITY(1,1)"
}

// defColumna: "nombre tipo IDENTITY(1,1) NOT NULL DEFAULT …" (o "nombre AS (expr) PERSISTED").
func defColumna(c esquema.Columna) string {
	s := citar(c.Nombre) + " " + c.Tipo
	if esCalculada(c) {
		if !c.Nulo {
			s += " NOT NULL"
		}
		return s
	}
	s += identidad(c.Identidad)
	if c.Nulo {
		s += " NULL"
	} else {
		s += " NOT NULL"
	}
	if c.Defecto != "" {
		s += " DEFAULT " + c.Defecto
	}
	return s
}

// tipoAlter: el tipo y la nulabilidad para ALTER COLUMN (sin DEFAULT ni IDENTITY,
// que ALTER COLUMN no acepta). Siempre lleva NULL o NOT NULL: sin decirlo, SQL
// Server deja la columna aceptando NULL.
func tipoAlter(c esquema.Columna) string {
	if c.Nulo {
		return c.Tipo + " NULL"
	}
	return c.Tipo + " NOT NULL"
}

// ---------------------------------------------------------------- Restricciones

func defFK(f esquema.LlaveForanea) string {
	s := ""
	if f.Nombre != "" {
		s = "CONSTRAINT " + citar(f.Nombre) + " "
	}
	s += fmt.Sprintf("FOREIGN KEY (%s) REFERENCES %s (%s)", citarLista(f.Columnas), citarTabla(f.Tabla), citarLista(f.RefColumnas))
	if f.AlBorrar != "" {
		s += " ON DELETE " + f.AlBorrar
	}
	if f.AlActualizar != "" {
		s += " ON UPDATE " + f.AlActualizar
	}
	return s
}

func defCheck(c esquema.Check) string {
	if c.Nombre == "" {
		return c.Definicion
	}
	return "CONSTRAINT " + citar(c.Nombre) + " " + c.Definicion
}

// defPK: "CONSTRAINT pk PRIMARY KEY [NONCLUSTERED] (cols)". Es NONCLUSTERED si otro
// índice de la tabla es el agrupado (una tabla solo puede tener uno).
func defPK(t esquema.Tabla) string {
	s := ""
	if t.PKNombre != "" {
		s = "CONSTRAINT " + citar(t.PKNombre) + " "
	}
	s += "PRIMARY KEY "
	if otroAgrupado(t) {
		s += "NONCLUSTERED "
	}
	return s + "(" + citarLista(t.PK) + ")"
}

func otroAgrupado(t esquema.Tabla) bool {
	for _, i := range t.Indices {
		if esAgrupado(i) {
			return true
		}
	}
	return false
}

var reAgrupado = regexp.MustCompile(`^(?:CREATE (?:UNIQUE )?CLUSTERED |(?:CONSTRAINT \S+ )?UNIQUE CLUSTERED )`)

func esAgrupado(i esquema.Indice) bool { return reAgrupado.MatchString(i.Definicion) }

// ---------------------------------------------------------------- Tablas

// crearTabla escribe el CREATE TABLE con columnas, llave primaria, UNIQUE y CHECK.
// Los índices van aparte (CREATE INDEX) y las llaves foráneas también, cuando ya
// existen todas las tablas (pueden apuntar a una que se crea después).
func crearTabla(t esquema.Tabla, conFKs bool) string {
	var partes []string
	for _, c := range t.Columnas {
		partes = append(partes, "    "+defColumna(c))
	}
	if len(t.PK) > 0 {
		partes = append(partes, "    "+defPK(t))
	}
	for _, i := range t.Indices {
		if i.Restriccion {
			partes = append(partes, "    "+i.Definicion)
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
	if t.Particion != "" {
		s += " " + t.Particion
	}
	return s + ";"
}

// DDLTabla reconstruye la definición completa de la tabla (para mostrarla).
func DDLTabla(t esquema.Tabla) string {
	s := crearTabla(t, true) + "\n"
	for _, i := range t.Indices {
		if !i.Restriccion {
			s += i.Definicion + ";\n"
		}
	}
	return s + extrasDe(esquema.Esquema{Tablas: []esquema.Tabla{t}})
}

// extrasDe: permisos y comentarios de un objeto nuevo, para mostrarlos con su DDL.
func extrasDe(e esquema.Esquema) string {
	x := planificarExtras(esquema.Esquema{}, e, nil, nil).finales
	if len(x) > 0 {
		x = x[1:] // sin el GO
	}
	return lineas(x)
}

// ---------------------------------------------------------------- Módulos

// lote envuelve una sentencia que en SQL Server tiene que ir sola en su lote
// (CREATE VIEW, FUNCTION, PROCEDURE y TRIGGER) entre separadores GO. Marga los
// interpreta al ejecutar (script.go), igual que sqlcmd y SSMS.
func lote(s string) string { return "GO\n" + strings.TrimSpace(s) + "\nGO" }

func DDLFuncion(f esquema.Funcion) string {
	return strings.TrimSpace(f.Definicion) + "\nGO\n" + extrasDe(esquema.Esquema{Funciones: []esquema.Funcion{f}})
}

// DDLVista: la definición completa tal como se escribió (CREATE VIEW … AS …) y sus índices.
func DDLVista(v esquema.Vista) string {
	s := strings.TrimSpace(v.Definicion) + "\nGO\n"
	for _, i := range v.Indices {
		s += i.Definicion + ";\n"
	}
	return s + extrasDe(esquema.Esquema{Vistas: []esquema.Vista{v}})
}

func DDLTrigger(t esquema.Trigger) string {
	s := strings.TrimSpace(t.Definicion) + "\nGO\n"
	if t.Desactivado {
		s += desactivarTrigger(t) + "\n"
	}
	return s
}

func desactivarTrigger(t esquema.Trigger) string {
	return fmt.Sprintf("DISABLE TRIGGER %s ON %s;", citarTabla(mismoEsquema(t.Tabla, t.Nombre)), citarTabla(t.Tabla))
}
