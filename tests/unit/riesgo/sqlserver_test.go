package riesgo_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/modelos/riesgo"
)

// En SQL Server se entienden los nombres con corchetes y los lotes con GO, y las
// sugerencias son las de SQL Server (WITH (ONLINE = ON), WITH NOCHECK), no las de
// PostgreSQL (CONCURRENTLY, NOT VALID).
func TestRiesgoSQLServer(t *testing.T) {
	up := "ALTER TABLE [dbo].[productos] ADD [sku] varchar(30) NOT NULL;\n" +
		"ALTER TABLE productos ALTER COLUMN precio decimal(12,2) NOT NULL;\n" +
		"CREATE UNIQUE NONCLUSTERED INDEX productos_sku_uq ON [dbo].[productos] (sku);\n" +
		"ALTER TABLE pedidos ADD CONSTRAINT fk FOREIGN KEY (p) REFERENCES productos (id);\n" +
		"ALTER TABLE pedidos ADD id2 int IDENTITY(1,1) NOT NULL;\n" +
		"DROP TABLE [order];\n" +
		"GO\nCREATE PROCEDURE dbo.sp_limpiar AS\nBEGIN\n  DELETE FROM bitacora;\n  UPDATE x SET y = 1;\nEND\nGO\n"
	ms := porRegla(riesgo.AnalizarMotor("sqlserver", up, "SELECT 1;"))
	for _, r := range []string{"not-null-sin-default", "cambio-de-tipo", "set-not-null", "indice-bloqueante", "fk-validacion", "borra-tabla"} {
		if _, ok := ms[r]; !ok {
			t.Errorf("SQL Server: falta la regla %s: %v", r, ms)
		}
	}
	if h := ms["borra-tabla"]; h.Mensaje != "Borra la tabla order y todos sus datos." {
		t.Errorf("nombre con corchetes: %q", h.Mensaje)
	}
	if h := ms["not-null-sin-default"]; !strings.Contains(h.Mensaje, "productos.sku") {
		t.Errorf("columna con corchetes y esquema dbo: %q (la de IDENTITY no cuenta)", h.Mensaje)
	}
	if h := ms["indice-bloqueante"]; !strings.Contains(h.Sugerencia, "ONLINE = ON") || strings.Contains(h.Sugerencia, "CONCURRENTLY") {
		t.Errorf("sugerencia del índice: %q", h.Sugerencia)
	}
	if h := ms["fk-validacion"]; !strings.Contains(h.Sugerencia, "WITH NOCHECK") || strings.Contains(h.Sugerencia, "NOT VALID") {
		t.Errorf("sugerencia de la FK: %q", h.Sugerencia)
	}
	// El cuerpo del procedimiento (hasta el GO) no se toma como sentencias sueltas.
	for _, r := range []string{"delete-sin-where", "update-sin-where", "ddl-sin-transaccion", "security-definer-sin-search-path"} {
		if _, ok := ms[r]; ok {
			t.Errorf("SQL Server: no debería marcar %s: %v", r, ms[r])
		}
	}
	// Con ONLINE = ON el índice ya no bloquea.
	if _, ok := porRegla(riesgo.AnalizarMotor("sqlserver", "CREATE INDEX i ON t (a) WITH (ONLINE = ON);", "x"))["indice-bloqueante"]; ok {
		t.Error("WITH (ONLINE = ON) no bloquea")
	}
	// Los objetos que toca, con o sin corchetes y esquema dbo.
	objs := strings.Join(riesgo.ObjetosAfectados("GO\nCREATE OR ALTER VIEW [dbo].[v_x] AS SELECT 1 AS a;\nGO\nCREATE TRIGGER trg ON [dbo].[pedidos] AFTER INSERT AS SELECT 1;\nGO\nCREATE PROCEDURE dbo.sp_a AS SELECT 1;\nGO\n"), " ")
	for _, o := range []string{"vista:v_x", "trigger:trg ON pedidos", "funcion:sp_a"} {
		if !strings.Contains(objs, o) {
			t.Errorf("ObjetosAfectados: falta %s en %s", o, objs)
		}
	}
}
