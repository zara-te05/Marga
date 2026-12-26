package motor_test

import (
	"strings"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/motor"
	"github.com/zara-te05/Marga/internal/datos/motor/sqlserver"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

func TestRenombrarSQLServer(t *testing.T) {
	a := esquema.Esquema{Version: esquema.VersionActual, Motor: "sqlserver", Tablas: []esquema.Tabla{{Nombre: "ventas.pedidos",
		Columnas: []esquema.Columna{{Nombre: "id", Tipo: "int"}, {Nombre: "order", Tipo: "int"}, {Nombre: "total", Tipo: "int"}},
		Indices:  []esquema.Indice{{Nombre: "ix_o", Definicion: "CREATE INDEX ix_o ON ventas.pedidos (id)"}},
		Checks:   []esquema.Check{{Definicion: "CHECK ([total]>(0))"}}}}}
	r := esquema.Renombre{Clase: esquema.RenombreColumna, Padre: "ventas.pedidos", De: "order", A: "folio"}
	b := esquema.Renombrar(a, []esquema.Renombre{r})
	if a.Tablas[0].Columnas[1].Nombre != "order" {
		t.Fatal("Renombrar no debe tocar el esquema original")
	}
	gen, err := motor.GenerarConRenombres(sqlserver.Motor{}, a, b, []esquema.Renombre{r})
	if err != nil {
		t.Fatal(err)
	}
	if gen.Up != "EXEC sp_rename N'ventas.pedidos.[order]', N'folio', 'COLUMN';\nGO\n" ||
		gen.Down != "EXEC sp_rename N'ventas.pedidos.folio', N'order', 'COLUMN';\nGO\n" {
		t.Fatalf("UP:\n%s\nDOWN:\n%s", gen.Up, gen.Down)
	}
	r.De, r.A = "total", "monto"
	if _, err := (sqlserver.Motor{}).Renombrar(a, r); err == nil || !strings.Contains(err.Error(), "CHECK") {
		t.Fatalf("una columna con CHECK no se puede renombrar: %v", err)
	}
}

func TestPosiblesRenombres(t *testing.T) {
	tabla := func(cols ...string) esquema.Esquema {
		t := esquema.Tabla{Nombre: "c"}
		for _, c := range cols {
			t.Columnas = append(t.Columnas, esquema.Columna{Nombre: c, Tipo: "text"})
		}
		return esquema.Esquema{Tablas: []esquema.Tabla{t}}
	}
	if rs := esquema.PosiblesRenombres(tabla("id", "tel"), tabla("id", "telefono")); len(rs) != 1 || rs[0].Opcion() != "c.tel=telefono" {
		t.Errorf("debía proponer tel → telefono: %v", rs)
	}
	// Ambiguo: dos columnas iguales desaparecen. No se adivina.
	if rs := esquema.PosiblesRenombres(tabla("tel", "fax"), tabla("telefono")); len(rs) != 0 {
		t.Errorf("no debía proponer nada: %v", rs)
	}
}
