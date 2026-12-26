package riesgo_test

import (
	"testing"

	"github.com/zara-te05/Marga/internal/modelos/riesgo"
)

func TestTerminaTransaccion(t *testing.T) {
	casos := []struct {
		motor, sql string
		quiero     bool
	}{
		{"postgresql", "DELETE FROM t; COMMIT;", true},
		{"postgresql", "ROLLBACK TO SAVEPOINT a; SELECT 1", false},
		{"postgresql", "-- COMMIT;\nSELECT 'COMMIT;'", false},
		{"postgresql", "CREATE PROCEDURE p() LANGUAGE plpgsql AS $$ BEGIN DELETE FROM t; COMMIT; END $$;", false},
		{"postgresql", "SELECT * FROM commits", false},
		{"mysql", "START TRANSACTION; DELETE FROM t", true},
		{"mysql", "SET @@session.autocommit = 1", true},
		{"sqlserver", "DELETE FROM t\nCOMMIT", true},
		{"sqlserver", "IF 1 = 1\nBEGIN\n  DELETE FROM t\nEND", false},
		{"sqlserver", "CREATE PROCEDURE p AS\nBEGIN TRAN\nDELETE FROM t\nCOMMIT\nGO\nSELECT 1", false},
	}
	for _, c := range casos {
		if r := riesgo.TerminaTransaccion(c.motor, c.sql); r != c.quiero {
			t.Errorf("%s %q: %v", c.motor, c.sql, r)
		}
	}
}
