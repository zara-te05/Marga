package riesgo_test

import (
	"testing"

	"github.com/zara-te05/Marga/internal/modelos/riesgo"
)

func porRegla(hs []riesgo.Hallazgo) map[string]riesgo.Hallazgo {
	out := map[string]riesgo.Hallazgo{}
	for _, h := range hs {
		out[h.Regla] = h
	}
	return out
}

// En MySQL no se recomienda lo que solo existe en PostgreSQL (CONCURRENTLY, NOT
// VALID, search_path) y sí se avisa lo propio de MySQL.
func TestRiesgoMySQL(t *testing.T) {
	up := "ALTER TABLE productos ADD COLUMN sku varchar(30) AFTER nombre;\n" +
		"ALTER TABLE productos MODIFY COLUMN precio decimal(12,2) NOT NULL;\n" +
		"CREATE UNIQUE INDEX productos_sku_uq ON productos (sku);\n" +
		"ALTER TABLE pedidos ADD CONSTRAINT fk FOREIGN KEY (p) REFERENCES productos (id);\n" +
		"DROP TABLE `order`;\n" +
		"DELIMITER $$\nCREATE DEFINER=`root`@`%` PROCEDURE p() SQL SECURITY DEFINER BEGIN SELECT 1; END$$\nDELIMITER ;\n"
	my := porRegla(riesgo.AnalizarMotor("mysql", up, "SELECT 1;"))
	for _, r := range []string{"modifica-columna", "fk-validacion", "ddl-sin-transaccion", "borra-tabla"} {
		if _, ok := my[r]; !ok {
			t.Errorf("MySQL: falta la regla %s: %v", r, my)
		}
	}
	for _, r := range []string{"indice-bloqueante", "security-definer-sin-search-path"} {
		if _, ok := my[r]; ok {
			t.Errorf("MySQL: %s es de PostgreSQL", r)
		}
	}
	if h := my["borra-tabla"]; h.Mensaje != "Borra la tabla order y todos sus datos." {
		t.Errorf("nombre con acentos graves: %q", h.Mensaje)
	}
	if h := my["fk-validacion"]; h.Sugerencia == "" || contiene(h.Sugerencia, "NOT VALID") {
		t.Errorf("la sugerencia de MySQL no puede ser NOT VALID: %q", h.Sugerencia)
	}
	// PostgreSQL no cambia.
	pg := porRegla(riesgo.Analizar("CREATE INDEX i ON t (a);", "DROP INDEX i;"))
	if _, ok := pg["indice-bloqueante"]; !ok {
		t.Error("PostgreSQL debe seguir avisando del índice bloqueante")
	}
}

func contiene(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
