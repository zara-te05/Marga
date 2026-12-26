package cli

import (
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
	"github.com/zara-te05/Marga/internal/modelos/sugerencia"
)

var commitFlags struct {
	renombrar   []string
	concurrente bool
}

// elegirRenombres junta los de --renombrar con los que la persona confirme. Marga nunca
// asume un renombre: si se equivoca, los datos de una columna acabarían en otra.
func elegirRenombres(c *cobra.Command, antes, despues esquema.Esquema) ([]esquema.Renombre, error) {
	var out []esquema.Renombre
	for _, s := range commitFlags.renombrar {
		r, err := esquema.LeerRenombre(s, antes, despues)
		if err != nil {
			return nil, sugerencia.Con(err, "marga commit --help explica cómo se escribe --renombrar")
		}
		out = append(out, r)
	}
	for _, r := range esquema.PosiblesRenombres(antes, despues) {
		if slices.ContainsFunc(out, func(o esquema.Renombre) bool {
			return o.Clase == r.Clase && o.Padre == r.Padre && (o.De == r.De || o.A == r.A)
		}) {
			continue
		}
		if !interactivo(c) {
			linea(c, "%s ¿Renombraste %s? Así como está se borra y se crea de nuevo, y se pierden sus datos.", sAviso.Render("!"), r)
			linea(c, "  prueba: agrega --renombrar %s", comillas(r.Opcion()))
			continue
		}
		si, err := confirmar("¿Renombraste "+r.String()+"? (si no, se borra y se crea de nuevo)", false)
		if err != nil {
			return nil, sugerencia.Nuevo("cancelado", "repite marga commit; para no responder, usa --renombrar "+comillas(r.Opcion()))
		}
		if si {
			out = append(out, r)
		}
	}
	// Las tablas primero: las columnas se nombran con su tabla ya renombrada.
	slices.SortStableFunc(out, func(a, b esquema.Renombre) int {
		return peso(a) - peso(b)
	})
	return out, nil
}

func peso(r esquema.Renombre) int {
	if r.Clase == esquema.RenombreTabla {
		return 0
	}
	return 1
}

var (
	reIndiceUno = regexp.MustCompile(`^CREATE (UNIQUE )?INDEX ([^;]+);\n?$`)
	reQuitaUno  = regexp.MustCompile(`^DROP INDEX IF EXISTS ([^;]+);\n?$`)
)

// hacerConcurrente convierte una migración de un solo índice en su versión CONCURRENTLY.
// Solo una sentencia por migración: PostgreSQL no permite CONCURRENTLY dentro de una
// transacción, y varias sentencias enviadas juntas van en una implícita.
func hacerConcurrente(nombreMotor string, gen esquema.Cambios) (esquema.Cambios, error) {
	if nombreMotor != "postgresql" {
		return gen, sugerencia.Nuevo("--concurrente solo existe en PostgreSQL", "repite marga commit sin --concurrente")
	}
	conv := func(s string) (string, bool) {
		switch {
		case reIndiceUno.MatchString(s):
			return reIndiceUno.ReplaceAllString(s, "CREATE ${1}INDEX CONCURRENTLY ${2};\n"), true
		case reQuitaUno.MatchString(s):
			return reQuitaUno.ReplaceAllString(s, "DROP INDEX CONCURRENTLY IF EXISTS ${1};\n"), true
		}
		return s, false
	}
	up, ok1 := conv(gen.Up)
	down, ok2 := conv(gen.Down)
	if !ok1 || !ok2 {
		return gen, sugerencia.Nuevo("--concurrente solo sirve cuando el único cambio es crear o borrar un índice",
			"haz el commit de los demás cambios primero y deja el índice para una migración aparte")
	}
	gen.Up = "-- marga:sin-transaccion\n" + up
	gen.Down = strings.TrimRight(down, "\n") + "\n"
	return gen, nil
}
