package motor_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func TestConexionSQLServer(t *testing.T) {
	for entrada, base := range map[string]string{
		"sqlserver://sa:Clave123@localhost:1433?database=tienda":                    "tienda",
		"sqlserver://sa:x@db.local/SQLEXPRESS?Database=ventas&encrypt=disable":      "ventas",
		"server=localhost,1433;user id=sa;password=x;database=tienda":               "tienda",
		"Data Source=srv;Initial Catalog=Nómina;User ID=sa;Password=\"a;b\"":        "Nómina",
		"odbc:server=localhost;user id=sa;password={cl;ave};database={mi base}":     "mi base",
		"Server=tcp:x.database.windows.net,1433;Database=prod;Encrypt=True;UID=ana": "prod",
	} {
		if !sqlserver.EsCadena(entrada) {
			t.Errorf("%s: debería reconocerse como SQL Server", entrada)
		}
		b, err := sqlserver.BaseDeCadena(entrada)
		if err != nil || b != base {
			t.Errorf("%s: base = %q, %v (quería %q)", entrada, b, err, base)
		}
		if _, err := (sqlserver.Motor{}).Conexion(entrada); err != nil {
			t.Errorf("%s: %v", entrada, err)
		}
		otra, err := sqlserver.ConBase(entrada, "marga_verificar_1")
		if err != nil {
			t.Fatalf("%s: %v", entrada, err)
		}
		if b, _ := sqlserver.BaseDeCadena(otra); b != "marga_verificar_1" {
			t.Errorf("ConBase(%s) = %s", entrada, otra)
		}
	}
	for _, otra := range []string{"postgres://u:p@localhost/x", "mysql://u:p@localhost/x", "u:p@tcp(localhost:3306)/x", "host=localhost dbname=x"} {
		if sqlserver.EsCadena(otra) {
			t.Errorf("%s no es de SQL Server", otra)
		}
	}
	// En la URL la ruta es la instancia: sin ?database= hay que decirlo.
	_, err := (sqlserver.Motor{}).Conexion("sqlserver://sa:x@localhost/tienda")
	if err == nil || !strings.Contains(err.Error(), "?database=") || !strings.Contains(err.Error(), "instancia") {
		t.Fatalf("sin base: %v", err)
	}
	if _, err := (sqlserver.Motor{}).Conexion("server=localhost;user id=sa"); err == nil {
		t.Fatal("ADO sin database debería fallar")
	}
}

func TestOcultarClaveSQLServer(t *testing.T) {
	for entrada, quiere := range map[string]string{
		"server=localhost;user id=sa;password=Secreta1;database=t": "server=localhost;user id=sa;password=****;database=t",
		"Server=x;PWD={a;b};Database=t":                            "Server=x;PWD=****;Database=t",
		"sqlserver://sa:Secreta1@localhost?database=t":             "sqlserver://sa:****@localhost?database=t",
	} {
		if got := (proyecto.Entorno{URL: entrada}).URLOculta(); got != quiere {
			t.Errorf("%s → %s (quería %s)", entrada, got, quiere)
		}
	}
}

func TestLotesSQLServer(t *testing.T) {
	script := "-- encabezado\nCREATE TABLE a (id int);\nGO\n\nCREATE VIEW v AS SELECT 'GO\nGO' AS x;\ngo\n/* GO\nGO */\nPRINT 1;\nGO 2\n  GO  \n"
	lotes := sqlserver.Lotes(script)
	if len(lotes) != 4 {
		t.Fatalf("%d lotes: %#v", len(lotes), lotes)
	}
	if !strings.HasPrefix(lotes[0].Texto, "-- encabezado\nCREATE TABLE a") || lotes[0].Linea != 1 {
		t.Errorf("lote 1: %#v", lotes[0])
	}
	if !strings.Contains(lotes[1].Texto, "'GO\nGO'") || lotes[1].Linea != 5 {
		t.Errorf("GO dentro de una cadena no corta: %#v", lotes[1])
	}
	if !strings.Contains(lotes[2].Texto, "/* GO\nGO */") || lotes[3].Texto != lotes[2].Texto {
		t.Errorf("GO dentro de un comentario no corta y GO 2 repite: %#v", lotes[2:])
	}
	if l := sqlserver.Lotes("-- solo un comentario\nGO\n;\n"); len(l) != 0 {
		t.Errorf("sin sentencias: %#v", l)
	}
}

func TestSQLMarcadoresSQLServer(t *testing.T) {
	got := sqlserver.Motor{}.SQL(`UPDATE marga_scripts SET checksum = $1, aplicado_en = CURRENT_TIMESTAMP WHERE tipo = $2 AND archivo = $10`)
	if got != `UPDATE marga_scripts SET checksum = @p1, aplicado_en = SYSUTCDATETIME() WHERE tipo = @p2 AND archivo = @p10` {
		t.Fatal(got)
	}
}

// errFalso imita mssql.Error (los métodos que Marga usa).
type errFalso struct {
	num   int32
	linea int32
	msg   string
}

func (e errFalso) Error() string              { return fmt.Sprintf("mssql: %s", e.msg) }
func (e errFalso) SQLErrorNumber() int32      { return e.num }
func (e errFalso) SQLErrorMessage() string    { return e.msg }
func (e errFalso) SQLErrorLineNo() int32      { return e.linea }
func (e errFalso) SQLErrorProcName() string   { return "" }
func (e errFalso) SQLErrorClass() uint8       { return 16 }
func (e errFalso) SQLErrorState() uint8       { return 1 }
func (e errFalso) SQLErrorServerName() string { return "srv" }

// ejecutorFalso falla en el lote número `falla`.
type ejecutorFalso struct {
	lotes []string
	falla int
	err   error
}

func (e *ejecutorFalso) ExecContext(_ context.Context, q string, _ ...any) (sql.Result, error) {
	e.lotes = append(e.lotes, q)
	if len(e.lotes) == e.falla {
		return nil, e.err
	}
	return nil, nil
}
func (e *ejecutorFalso) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("no se usa")
}

func TestErrorConLineaDelArchivo(t *testing.T) {
	m := sqlserver.Motor{}
	script := "CREATE TABLE a (id int);\nGO\nCREATE TABLE b (\n  id int,\n  x intt\n);\nGO\n-- vista\nCREATE VIEW v AS SELECT 1 AS x;\n"
	q := &ejecutorFalso{falla: 2, err: errFalso{num: 2715, linea: 3, msg: "Column, parameter, or variable #2: Cannot find data type intt."}}
	err := m.Ejecutar(context.Background(), q, script)
	if err == nil || len(q.lotes) != 2 || q.lotes[0] != "SET XACT_ABORT ON; CREATE TABLE a (id int);" || !strings.HasPrefix(q.lotes[1], "SET XACT_ABORT ON; CREATE TABLE b (\n") {
		t.Fatalf("err=%v lotes=%q", err, q.lotes)
	}
	// CREATE VIEW tiene que ser lo primero del lote: ese no lleva el SET.
	q2 := &ejecutorFalso{}
	if err := m.Ejecutar(context.Background(), q2, "-- vista\nCREATE VIEW v AS SELECT 1 AS x;\nGO\n/* p */ CREATE OR ALTER PROCEDURE p AS SELECT 1;"); err != nil || len(q2.lotes) != 2 ||
		!strings.HasPrefix(q2.lotes[0], "-- vista") || !strings.HasPrefix(q2.lotes[1], "/* p */") {
		t.Fatalf("módulos: %v %q", err, q2.lotes)
	}
	msg := m.Explicar(err, script).Error()
	if !strings.Contains(msg, "línea 5:") || !strings.Contains(msg, "(SQL Server 2715)") {
		t.Fatalf("mensaje: %s", msg)
	}
	if msg := m.Explicar(errFalso{num: 111, linea: 1, msg: "'CREATE VIEW' must be the first statement in a query batch."}, "x").Error(); !strings.Contains(msg, "GO") {
		t.Fatalf("sugerencia de GO: %s", msg)
	}
}

// ---------------------------------------------------------------- Generar

func esquemaTienda() esquema.Esquema {
	return esquema.Esquema{Version: esquema.VersionActual, Motor: "sqlserver",
		Tablas: []esquema.Tabla{
			{Nombre: "clientes", PK: []string{"id"},
				Columnas: []esquema.Columna{
					{Nombre: "id", Tipo: "int", Identidad: "a"},
					{Nombre: "nombre", Tipo: "nvarchar(120)", Defecto: "N'sin nombre'"},
					{Nombre: "email", Tipo: "nvarchar(200)", Nulo: true},
					{Nombre: "order", Tipo: "int", Defecto: "0"},
					{Nombre: "creado", Tipo: "datetime2", Defecto: "sysutcdatetime()"},
					{Nombre: "nombre_mayus", Tipo: "AS (upper([nombre]))", Nulo: true},
				},
				Indices: []esquema.Indice{
					{Nombre: "", Unico: true, Restriccion: true, Definicion: "UNIQUE ([email])"},
					{Nombre: "ix_clientes_nombre", Definicion: "CREATE INDEX ix_clientes_nombre ON clientes (nombre, creado DESC) INCLUDE (email)"},
				},
				Checks: []esquema.Check{{Nombre: "", Definicion: "CHECK ([nombre]<>N'')"}},
			},
			{Nombre: "ventas.pedidos", PK: []string{"folio"}, PKNombre: "pk_pedidos",
				Columnas: []esquema.Columna{
					{Nombre: "folio", Tipo: "bigint", Identidad: "a:1000,1"},
					{Nombre: "cliente_id", Tipo: "int"},
					{Nombre: "total", Tipo: "decimal(12,2)"},
				},
				FKs: []esquema.LlaveForanea{{Nombre: "", Columnas: []string{"cliente_id"}, Tabla: "clientes", RefColumnas: []string{"id"}, AlBorrar: "CASCADE"}},
			},
		},
		Funciones: []esquema.Funcion{
			{Nombre: "fn_iva", Tipos: "decimal(12,2)", Retorno: "decimal(12,2)", Definicion: "CREATE FUNCTION fn_iva(@monto decimal(12,2)) RETURNS decimal(12,2) AS BEGIN RETURN @monto * 0.16; END"},
		},
		Vistas: []esquema.Vista{
			{Nombre: "v_resumen", Definicion: "CREATE VIEW v_resumen AS SELECT c.id, dbo.fn_iva(SUM(p.total)) AS iva FROM v_clientes c JOIN ventas.pedidos p ON p.cliente_id = c.id GROUP BY c.id",
				Depende: []string{"funcion:fn_iva(decimal(12,2))", "tabla:ventas.pedidos", "vista:v_clientes"}},
			{Nombre: "v_clientes", Definicion: "CREATE VIEW v_clientes AS SELECT id, nombre FROM clientes", Depende: []string{"tabla:clientes"}},
		},
		Triggers: []esquema.Trigger{
			{Nombre: "trg_clientes_ins", Tabla: "clientes", Desactivado: true, Definicion: "CREATE TRIGGER trg_clientes_ins ON clientes AFTER INSERT AS BEGIN SET NOCOUNT ON; END"},
		},
	}
}

func TestGenerarDesdeCeroSQLServer(t *testing.T) {
	gen := sqlserver.Generar(esquema.Esquema{}, esquemaTienda())
	up := gen.Up
	for _, s := range []string{
		"IF SCHEMA_ID(N'ventas') IS NULL EXEC(N'CREATE SCHEMA ventas');",
		"CREATE TABLE clientes (\n    id int IDENTITY(1,1) NOT NULL,",
		"nombre nvarchar(120) NOT NULL DEFAULT N'sin nombre'",
		"[order] int NOT NULL DEFAULT 0",
		"nombre_mayus AS (upper([nombre]))",
		"    PRIMARY KEY (id),\n    UNIQUE ([email]),\n    CHECK ([nombre]<>N'')\n);",
		"folio bigint IDENTITY(1000,1) NOT NULL",
		"CONSTRAINT pk_pedidos PRIMARY KEY (folio)",
		"CREATE INDEX ix_clientes_nombre ON clientes (nombre, creado DESC) INCLUDE (email);",
		"ALTER TABLE ventas.pedidos ADD FOREIGN KEY (cliente_id) REFERENCES clientes (id) ON DELETE CASCADE;",
		"DISABLE TRIGGER trg_clientes_ins ON clientes;",
	} {
		if !strings.Contains(up, s) {
			t.Errorf("el UP debería tener %q:\n%s", s, up)
		}
	}
	// Orden: tablas, llaves foráneas, función, vistas (la que se usa primero), trigger.
	orden := []string{"CREATE TABLE clientes", "ADD FOREIGN KEY", "CREATE FUNCTION fn_iva", "CREATE VIEW v_clientes", "CREATE VIEW v_resumen", "CREATE TRIGGER"}
	pos := -1
	for _, s := range orden {
		i := strings.Index(up, s)
		if i < pos {
			t.Fatalf("%q quedó antes de lo que necesita:\n%s", s, up)
		}
		pos = i
	}
	// Cada módulo va solo en su lote, sin GO de sobra.
	if !strings.Contains(up, "GO\nCREATE VIEW v_clientes AS SELECT id, nombre FROM clientes\nGO\nCREATE VIEW v_resumen") || strings.Contains(up, "GO\nGO") || strings.HasPrefix(up, "GO") {
		t.Errorf("separadores GO:\n%s", up)
	}
	lotes := sqlserver.Lotes(up)
	for _, l := range lotes {
		if strings.Count(l.Texto, "CREATE VIEW")+strings.Count(l.Texto, "CREATE FUNCTION")+strings.Count(l.Texto, "CREATE TRIGGER") > 1 {
			t.Errorf("dos módulos en el mismo lote:\n%s", l.Texto)
		}
	}

	down := gen.Down
	if strings.Contains(down, "DROP TRIGGER") {
		t.Errorf("el trigger se va solo con su tabla:\n%s", down)
	}
	for _, s := range []string{"DROP VIEW IF EXISTS v_resumen;", "DROP VIEW IF EXISTS v_clientes;", "DROP FUNCTION IF EXISTS fn_iva;", "DROP TABLE clientes, ventas.pedidos;"} {
		if !strings.Contains(down, s) {
			t.Errorf("el DOWN debería tener %q:\n%s", s, down)
		}
	}
	if strings.Index(down, "v_resumen") > strings.Index(down, "DROP VIEW IF EXISTS v_clientes") {
		t.Errorf("v_resumen usa v_clientes: se quita primero:\n%s", down)
	}
	// La llave foránea sin nombre se busca por tabla y columnas antes de borrar las tablas.
	if !strings.Contains(down, "FROM sys.foreign_keys fk WHERE fk.is_system_named = 1 AND fk.parent_object_id = OBJECT_ID(N'ventas.pedidos')") ||
		!strings.Contains(down, ") = N'cliente_id'") || strings.Index(down, "sys.foreign_keys") > strings.Index(down, "DROP TABLE") {
		t.Errorf("FK sin nombre:\n%s", down)
	}
	if g := sqlserver.Generar(esquemaTienda(), esquemaTienda()); strings.TrimSpace(g.Up+g.Down) != "" {
		t.Fatalf("sin cambios generó:\n%s\n%s", g.Up, g.Down)
	}
}

func TestGenerarCambiosSQLServer(t *testing.T) {
	a := esquemaTienda()
	b := esquemaTienda()
	c := &b.Tablas[0]
	c.Columnas[2] = esquema.Columna{Nombre: "email", Tipo: "nvarchar(250)"}                               // tipo y NOT NULL: lo usan un UNIQUE y un índice
	c.Columnas[3].Defecto = "1"                                                                           // solo cambia el DEFAULT
	c.Columnas = append(c.Columnas, esquema.Columna{Nombre: "telefono", Tipo: "varchar(20)", Nulo: true}) // nueva
	c.Columnas = append(c.Columnas[:4], c.Columnas[5:]...)                                                // se borra "creado" (tenía DEFAULT)
	c.Indices[1].Definicion = "CREATE INDEX ix_clientes_nombre ON clientes (nombre) INCLUDE (email)"
	c.Checks = []esquema.Check{{Nombre: "ck_tel", Definicion: "CHECK ([telefono] like '[0-9]%')"}}
	b.Vistas[1].Definicion = "CREATE VIEW v_clientes AS SELECT id, nombre, email FROM clientes"

	gen := sqlserver.Generar(a, b)
	up := gen.Up
	for _, s := range []string{
		"DROP VIEW IF EXISTS v_resumen;", // depende de v_clientes: se rehace con ella
		"DROP VIEW IF EXISTS v_clientes;",
		"FROM sys.check_constraints WHERE is_system_named = 1 AND parent_object_id = OBJECT_ID(N'clientes') AND definition = N'([nombre]<>N'''')';",
		"kc.type = 'UQ' AND kc.is_system_named = 1",
		"DROP INDEX ix_clientes_nombre ON clientes;",
		"COLUMNPROPERTY(OBJECT_ID(N'clientes'), N'order', 'ColumnId')",
		"COLUMNPROPERTY(OBJECT_ID(N'clientes'), N'creado', 'ColumnId')",
		"ALTER TABLE clientes DROP COLUMN creado;",
		"ALTER TABLE clientes ADD telefono varchar(20) NULL;",
		"ALTER TABLE clientes ALTER COLUMN email nvarchar(250) NOT NULL;",
		"ALTER TABLE clientes ADD DEFAULT 1 FOR [order];",
		"ALTER TABLE clientes ADD UNIQUE ([email]);",
		"CREATE INDEX ix_clientes_nombre ON clientes (nombre) INCLUDE (email);",
		"ALTER TABLE clientes ADD CONSTRAINT ck_tel CHECK ([telefono] like '[0-9]%');",
		"CREATE VIEW v_clientes AS SELECT id, nombre, email FROM clientes",
		"CREATE VIEW v_resumen",
	} {
		if !strings.Contains(up, s) {
			t.Errorf("el UP debería tener %q:\n%s", s, up)
		}
	}
	// El índice y el UNIQUE se quitan antes del ALTER COLUMN y se ponen después.
	if !(strings.Index(up, "DROP INDEX ix_clientes_nombre") < strings.Index(up, "ALTER COLUMN email") &&
		strings.Index(up, "ALTER COLUMN email") < strings.Index(up, "ADD UNIQUE ([email])")) {
		t.Errorf("orden del ALTER COLUMN:\n%s", up)
	}
	// Un CHECK que usa una columna agregada en el mismo script va en otro lote: SQL Server
	// resuelve sus columnas al compilar el lote y, si no, dice "Invalid column name".
	for _, l := range sqlserver.Lotes(up) {
		if strings.Contains(l.Texto, "ADD telefono") && strings.Contains(l.Texto, "ADD CONSTRAINT ck_tel") {
			t.Errorf("el CHECK ck_tel debía ir en un lote aparte del ADD telefono:\n%s", up)
		}
	}
	// Las variables del SQL dinámico no se repiten dentro de un lote.
	vistas := map[string]bool{}
	for _, l := range sqlserver.Lotes(up) {
		for _, linea := range strings.Split(l.Texto, "\n") {
			if strings.HasPrefix(linea, "DECLARE @marga") {
				v := strings.Fields(linea)[1]
				if vistas[v] {
					t.Fatalf("variable repetida %s:\n%s", v, up)
				}
				vistas[v] = true
			}
		}
	}
	if len(gen.Avisos) < 2 {
		t.Errorf("debería avisar del borrado de la columna y del cambio de tipo: %v", gen.Avisos)
	}
	down := gen.Down
	for _, s := range []string{"ALTER TABLE clientes DROP COLUMN telefono;", "ALTER TABLE clientes ADD creado datetime2 NOT NULL DEFAULT sysutcdatetime();",
		"ALTER TABLE clientes ALTER COLUMN email nvarchar(200) NULL;", "ALTER TABLE clientes DROP CONSTRAINT ck_tel;", "ALTER TABLE clientes ADD CHECK ([nombre]<>N'');"} {
		if !strings.Contains(down, s) {
			t.Errorf("el DOWN debería tener %q:\n%s", s, down)
		}
	}
}

// Una llave primaria que cambia de columnas obliga a quitar y volver a poner las
// llaves foráneas que apuntan a ella.
func TestGenerarLlavePrimariaSQLServer(t *testing.T) {
	a := esquemaTienda()
	b := esquemaTienda()
	b.Tablas[0].Columnas[0].Tipo = "bigint"
	b.Tablas[1].Columnas[1].Tipo = "bigint"
	up := sqlserver.Generar(a, b).Up
	iFK, iPK := strings.Index(up, "sys.foreign_keys"), strings.Index(up, "sys.key_constraints WHERE type = 'PK'")
	iAlter := strings.Index(up, "ALTER TABLE clientes ALTER COLUMN id bigint NOT NULL;")
	iPonPK, iPonFK := strings.Index(up, "ALTER TABLE clientes ADD PRIMARY KEY (id);"), strings.Index(up, "ALTER TABLE ventas.pedidos ADD FOREIGN KEY")
	if iFK < 0 || iPK < 0 || iAlter < 0 || iPonPK < 0 || iPonFK < 0 || !(iFK < iPK && iPK < iAlter && iAlter < iPonPK && iPonPK < iPonFK) {
		t.Fatalf("orden FK → PK → ALTER → PK → FK:\n%s", up)
	}
}

func TestDDLSQLServer(t *testing.T) {
	m := sqlserver.Motor{}
	e := esquemaTienda()
	ddl := m.DDLTabla(e.Tablas[0])
	if !strings.Contains(ddl, "CREATE TABLE clientes (") || !strings.Contains(ddl, "CREATE INDEX ix_clientes_nombre") {
		t.Fatalf("DDL: %s", ddl)
	}
	if d := m.DDLTabla(esquema.Tabla{Nombre: "user", Columnas: []esquema.Columna{{Nombre: "select", Tipo: "int"}, {Nombre: "1a", Tipo: "int"}, {Nombre: "a]b", Tipo: "int"}}}); !strings.Contains(d, "CREATE TABLE [user]") ||
		!strings.Contains(d, "[select] int") || !strings.Contains(d, "[1a] int") || !strings.Contains(d, "[a]]b] int") {
		t.Fatalf("nombres citados: %s", d)
	}
	if d := m.DDLTrigger(e.Triggers[0]); !strings.Contains(d, "GO\nDISABLE TRIGGER trg_clientes_ins ON clientes;") {
		t.Fatalf("trigger desactivado: %s", d)
	}
	// Una tabla con otro índice agrupado lleva la llave primaria NONCLUSTERED.
	t2 := esquema.Tabla{Nombre: "t", PK: []string{"id"}, Columnas: []esquema.Columna{{Nombre: "id", Tipo: "int"}},
		Indices: []esquema.Indice{{Nombre: "cx", Definicion: "CREATE CLUSTERED INDEX cx ON t (id)"}}}
	if d := m.DDLTabla(t2); !strings.Contains(d, "PRIMARY KEY NONCLUSTERED (id)") {
		t.Fatalf("PK con otro índice agrupado: %s", d)
	}
}

// Los CHECK y UNIQUE sin nombre (SQL Server les inventa uno distinto en cada base)
// se comparan por su definición.
func TestCompararSinNombre(t *testing.T) {
	tabla := func(checks ...string) esquema.Esquema {
		t := esquema.Tabla{Nombre: "t"}
		for _, c := range checks {
			t.Checks = append(t.Checks, esquema.Check{Definicion: c})
		}
		return esquema.Esquema{Tablas: []esquema.Tabla{t}}
	}
	if d := esquema.Comparar(tabla("CHECK ([a]>(0))", "CHECK ([b]>(0))"), tabla("CHECK ([b]>(0))", "CHECK ([a]>(0))")); len(d) != 0 {
		t.Fatalf("mismo esquema: %v", d)
	}
	d := esquema.Comparar(tabla("CHECK ([a]>(0))", "CHECK ([b]>(0))"), tabla("CHECK ([a]>(0))", "CHECK ([b]>(1))"))
	if len(d) != 2 || !strings.Contains(strings.Join(d, "\n"), "+ check (sin nombre) en t: CHECK ([b]>(1))") {
		t.Fatalf("%v", d)
	}
}

// Una columna calculada que no cambia pero usa una columna que sí cambia se borra
// antes del ALTER COLUMN y se vuelve a crear después (si no, SQL Server lo rechaza).
func TestCalculadaQueUsaColumnaQueCambia(t *testing.T) {
	tabla := func(tipo string) esquema.Esquema {
		return esquema.Esquema{Tablas: []esquema.Tabla{{Nombre: "t", Columnas: []esquema.Columna{
			{Nombre: "precio", Tipo: tipo}, {Nombre: "iva", Tipo: "AS ([precio]*(0.16))", Nulo: true}}}}}
	}
	up := sqlserver.Generar(tabla("decimal(10,2)"), tabla("decimal(12,2)")).Up
	iDrop, iAlter, iAdd := strings.Index(up, "ALTER TABLE t DROP COLUMN iva;"), strings.Index(up, "ALTER TABLE t ALTER COLUMN precio decimal(12,2) NOT NULL;"), strings.Index(up, "ALTER TABLE t ADD iva AS ([precio]*(0.16));")
	if iDrop < 0 || iAlter < 0 || iAdd < 0 || !(iDrop < iAlter && iAlter < iAdd) {
		t.Fatalf("orden DROP iva → ALTER precio → ADD iva:\n%s", up)
	}
}

// Al borrar una columna y la calculada que la usa, la calculada va primero; y una
// vista que usa la tabla se rehace aunque no cambie (con SCHEMABINDING, SQL Server
// no dejaría borrar ni cambiar la columna).
func TestBorrarColumnasYVistasQueUsanLaTabla(t *testing.T) {
	a := esquema.Esquema{
		Tablas: []esquema.Tabla{{Nombre: "t", Columnas: []esquema.Columna{
			{Nombre: "id", Tipo: "int"}, {Nombre: "precio", Tipo: "decimal(10,2)"}, {Nombre: "iva", Tipo: "AS ([precio]*(0.16))", Nulo: true}}}},
		Vistas: []esquema.Vista{{Nombre: "v", Definicion: "CREATE VIEW v WITH SCHEMABINDING AS SELECT id FROM dbo.t", Depende: []string{"tabla:t"}}},
	}
	b := esquema.Esquema{
		Tablas: []esquema.Tabla{{Nombre: "t", Columnas: []esquema.Columna{{Nombre: "id", Tipo: "int"}}}},
		Vistas: a.Vistas,
	}
	up := sqlserver.Generar(a, b).Up
	iVista, iIva, iPrecio, iCrear := strings.Index(up, "DROP VIEW IF EXISTS v;"), strings.Index(up, "DROP COLUMN iva;"), strings.Index(up, "DROP COLUMN precio;"), strings.Index(up, "CREATE VIEW v")
	if iVista < 0 || iIva < 0 || iPrecio < 0 || iCrear < 0 || !(iVista < iIva && iIva < iPrecio && iPrecio < iCrear) {
		t.Fatalf("orden DROP VIEW → DROP iva → DROP precio → CREATE VIEW:\n%s", up)
	}
	// Agregar una columna no obliga a rehacer la vista.
	if up := sqlserver.Generar(b, esquema.Esquema{Tablas: []esquema.Tabla{{Nombre: "t", Columnas: []esquema.Columna{{Nombre: "id", Tipo: "int"}, {Nombre: "x", Tipo: "int", Nulo: true}}}}, Vistas: a.Vistas}).Up; strings.Contains(up, "VIEW") {
		t.Fatalf("una columna nueva no toca la vista:\n%s", up)
	}
}
