package migrador_test

import (
	"context"
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// Lo que se prueba sin guardar se deshace siempre, aunque el texto traiga su propio COMMIT.
func TestSinGuardarNadaSeQueda(t *testing.T) {
	bases := map[string]func(testing.TB) string{"postgresql": pruebabd.Nueva, "mysql": pruebabd.NuevaMySQL}
	for motor, nueva := range bases {
		t.Run(motor, func(t *testing.T) {
			ctx := context.Background()
			m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: nueva(t), Motor: motor})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if _, err := m.Consultar(ctx, "CREATE TABLE t (n int); INSERT INTO t VALUES (1);", true, 10); err != nil {
				t.Fatal(err)
			}
			filas := func() string {
				t.Helper()
				r, err := m.Consultar(ctx, "SELECT count(*) FROM t", false, 10)
				if err != nil {
					t.Fatal(err)
				}
				return r[0].Filas[0][0]
			}
			textos := []string{"DELETE FROM t; COMMIT;", "/* x */ commit; DELETE FROM t", "BEGIN; DELETE FROM t; COMMIT;", "ROLLBACK; DELETE FROM t;"}
			if motor == "mysql" {
				textos = append(textos, "DELETE FROM t; START TRANSACTION;", "DELETE FROM t; SET autocommit = 1;")
			} else {
				textos = append(textos, "DELETE FROM t; END;")
			}
			for _, s := range textos {
				if _, err := m.Consultar(ctx, s, false, 10); err == nil || !strings.Contains(err.Error(), "transacción") {
					t.Errorf("%q: %v", s, err)
				}
				if n := filas(); n != "1" {
					t.Fatalf("%q dejó %s filas", s, n)
				}
			}
			// Un texto o un nombre que se le parece no molesta.
			if _, err := m.Consultar(ctx, "SELECT 'x;\ncommit;' AS a; DELETE FROM t;", false, 10); err != nil {
				t.Error(err)
			}
			if n := filas(); n != "1" {
				t.Fatalf("quedaron %s filas", n)
			}

			// Solo lectura: ni siquiera se intenta.
			if _, err := m.ConsultarSoloLectura(ctx, "DELETE FROM t", 10); err == nil {
				t.Error("borró en solo lectura")
			}
			if r, err := m.ConsultarSoloLectura(ctx, "SELECT n FROM t", 10); err != nil || r[0].Filas[0][0] != "1" {
				t.Errorf("%v %v", r, err)
			}
		})
	}
}
