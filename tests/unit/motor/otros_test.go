package motor_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func enOrden(t *testing.T, s string, partes ...string) {
	t.Helper()
	i := 0
	for _, p := range partes {
		j := strings.Index(s[i:], p)
		if j < 0 {
			t.Fatalf("falta %q (en orden) en:\n%s", p, s)
		}
		i += j + len(p)
	}
}

// Secuencias, tipos de tabla, particiones y políticas de SQL Server, sin base de datos: qué se
// escribe y en qué orden.
func TestOtrosObjetosSQLServer(t *testing.T) {
	o := func(tipo, nombre, def string, dep ...string) esquema.Otro {
		return esquema.Otro{Tipo: tipo, Nombre: nombre, Definicion: def, Depende: dep}
	}
	tabla := esquema.Tabla{Nombre: "notas", Columnas: []esquema.Columna{{Nombre: "id", Tipo: "int"}, {Nombre: "autor", Tipo: "sysname"}}}
	fn := esquema.Funcion{Nombre: "fn_mias", Definicion: "CREATE FUNCTION fn_mias(@a sysname) RETURNS TABLE AS RETURN SELECT 1 AS ok"}
	proc := esquema.Funcion{Nombre: "guardar", Procedimiento: true, Definicion: "CREATE PROCEDURE guardar @l dbo.lineas READONLY AS SELECT 1"}
	politica := o(esquema.OtroPoliticaSeguridad, "mias", "    ADD FILTER PREDICATE [dbo].[fn_mias]([autor]) ON dbo.notas\nWITH (STATE = ON, SCHEMABINDING = ON)", "tabla:notas")
	sec := "AS int START WITH 1 INCREMENT BY %s MINVALUE 1 MAXVALUE 99 NO CYCLE CACHE"
	pf := "(date) AS RANGE RIGHT FOR VALUES (%s)"
	ps := o(esquema.OtroEsquemaParticion, "ps", "AS PARTITION pf ALL TO ([PRIMARY])", "funcion_particion:pf")
	a := esquema.Esquema{Version: esquema.VersionActual, Motor: "sqlserver", Tablas: []esquema.Tabla{tabla}, Funciones: []esquema.Funcion{fn, proc}, Otros: []esquema.Otro{
		politica, ps, o(esquema.OtroSecuencia, "folios", strings.Replace(sec, "%s", "1", 1)),
		o(esquema.OtroTipoTabla, "lineas", "AS TABLE (\n    id int NOT NULL\n)"),
		o(esquema.OtroFuncionParticion, "pf", strings.Replace(pf, "%s", "N'2025-01-01', N'2026-01-01'", 1))}}
	b := a
	fn.Definicion += " WHERE @a = USER_NAME()"
	b.Funciones = []esquema.Funcion{fn, proc}
	b.Otros = []esquema.Otro{politica, ps, o(esquema.OtroSecuencia, "folios", strings.Replace(sec, "%s", "5", 1)),
		o(esquema.OtroTipoTabla, "lineas", "AS TABLE (\n    id bigint NOT NULL\n)"),
		o(esquema.OtroFuncionParticion, "pf", strings.Replace(pf, "%s", "N'2026-01-01', N'2027-01-01'", 1))}

	up := sqlserver.Generar(a, b).Up
	enOrden(t, up, "DROP SECURITY POLICY mias;", "DROP FUNCTION IF EXISTS fn_mias;", "CREATE FUNCTION fn_mias", "CREATE SECURITY POLICY mias\n    ADD FILTER")
	enOrden(t, up, "DROP PROCEDURE IF EXISTS guardar;", "DROP TYPE lineas;", "CREATE TYPE lineas AS TABLE (\n    id bigint", "CREATE PROCEDURE guardar")
	enOrden(t, up, "ALTER PARTITION SCHEME ps NEXT USED [PRIMARY];", "SPLIT RANGE (N'2027-01-01');", "MERGE RANGE (N'2025-01-01');")
	if !strings.Contains(up, "ALTER SEQUENCE folios INCREMENT BY 5 MINVALUE 1 MAXVALUE 99 NO CYCLE CACHE;") || strings.Contains(up, "START WITH") {
		t.Errorf("secuencia:\n%s", up)
	}
	// Reiniciar una secuencia en producción repetiría números: solo se avisa.
	c := a
	c.Otros = []esquema.Otro{o(esquema.OtroSecuencia, "folios", "AS int START WITH 50 INCREMENT BY 1 MINVALUE 1 MAXVALUE 99 NO CYCLE CACHE")}
	a.Otros = a.Otros[2:3]
	g := sqlserver.Generar(a, c)
	if strings.Contains(g.Up, "RESTART") || len(g.Avisos) != 1 {
		t.Errorf("reinicio de secuencia: %q %v", g.Up, g.Avisos)
	}
}

// SQL Server busca los tipos de las columnas al compilar el lote: un tipo alias tiene que
// crearse en un lote anterior al del tipo de tabla que lo usa.
func TestTipoAliasAntesDelTipoDeTabla(t *testing.T) {
	b := esquema.Esquema{Version: esquema.VersionActual, Motor: "sqlserver",
		Dominios: []esquema.Dominio{{Nombre: "codigo", Base: "varchar(10)", NoNulo: true}},
		Otros:    []esquema.Otro{{Tipo: esquema.OtroTipoTabla, Nombre: "lineas", Definicion: "AS TABLE (\n    cod codigo NOT NULL\n)"}}}
	enOrden(t, sqlserver.Generar(esquema.Esquema{}, b).Up, "CREATE TYPE codigo FROM", "\nGO\n", "CREATE TYPE lineas AS TABLE")
}
