package sqlserver

// Ejecutar scripts. SQL Server recibe un lote a la vez; dentro de un lote acepta
// varias sentencias, pero CREATE VIEW, FUNCTION, PROCEDURE y TRIGGER tienen que ir
// solos. GO no es T-SQL: es la orden con la que SSMS y sqlcmd separan los lotes.
// Como todo el mundo escribe sus scripts de SQL Server con GO, Marga lo interpreta
// aquí: una línea que solo dice GO (sin importar mayúsculas) cierra el lote.

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// Lote es un trozo del script que se manda de una vez, con la línea del archivo
// donde empieza (para ubicar los errores).
type Lote struct {
	Texto string
	Linea int
}

// errorLote guarda en qué línea del archivo empezaba el lote que falló (SQL
// Server numera las líneas desde el inicio del lote).
type errorLote struct {
	err   error
	linea int
	texto string
}

func (e *errorLote) Error() string { return e.err.Error() }
func (e *errorLote) Unwrap() error { return e.err }

// Ejecutar corre un script con uno o varios lotes. XACT_ABORT hace que el primer
// error detenga el lote (y deshaga la transacción): sin él, SQL Server sigue con
// las sentencias que vienen después de una que falló. Va al inicio de cada lote,
// en la misma línea (así no cambia la numeración de los errores) y en el mismo
// envío (con un *sql.DB, dos envíos pueden ir por conexiones distintas). Los lotes
// de CREATE VIEW, FUNCTION, PROCEDURE o TRIGGER no lo llevan: esas sentencias
// tienen que ser las primeras del lote, y de todos modos son una sola.
func (Motor) Ejecutar(ctx context.Context, q Ejecutor, script string) error {
	for _, l := range Lotes(script) {
		if _, err := q.ExecContext(ctx, preparar(l.Texto)); err != nil {
			return &errorLote{err: err, linea: l.Linea, texto: l.Texto}
		}
	}
	return nil
}

// preparar agrega SET XACT_ABORT ON al inicio del lote (en la misma línea), salvo
// si el lote tiene que empezar con su CREATE VIEW, FUNCTION, PROCEDURE o TRIGGER.
func preparar(texto string) string {
	if reVaSolo.MatchString(texto) {
		return texto
	}
	return "SET XACT_ABORT ON; " + texto
}

// LotesConsulta divide SQL suelto (marga sql) en los lotes que se mandan uno por
// uno, ya preparados, con la línea donde empieza cada uno.
func (Motor) LotesConsulta(script string) (textos []string, lineas []int) {
	for _, l := range Lotes(script) {
		textos = append(textos, preparar(l.Texto))
		lineas = append(lineas, l.Linea)
	}
	return
}

// ErrorEnLote recuerda en qué lote (y línea del script) ocurrió un error de una
// consulta, para que Explicar dé la línea del archivo.
func (Motor) ErrorEnLote(err error, texto string, linea int) error {
	return &errorLote{err: err, linea: linea, texto: texto}
}

// reVaSolo: el lote empieza (después de los comentarios) con una sentencia que
// tiene que ser la primera del lote.
var reVaSolo = regexp.MustCompile(`(?is)^\s*(?:(?:--[^\n]*(?:\n|$)|/\*.*?\*/)\s*)*(?:CREATE|ALTER)\s+(?:OR\s+ALTER\s+)?(?:PROC|PROCEDURE|FUNCTION|TRIGGER|VIEW|SCHEMA|RULE|DEFAULT)\b`)

var reGo = regexp.MustCompile(`(?i)^[ \t]*GO(?:[ \t]+([0-9]+))?[ \t]*(?:--.*)?$`)

// Lotes divide un script en los lotes separados por GO. No corta dentro de una
// cadena ni de un comentario /* … */ que ocupen varias líneas. "GO 3" repite el
// lote tres veces, como en sqlcmd.
func Lotes(script string) []Lote {
	script = strings.ReplaceAll(script, "\r\n", "\n")
	var out []Lote
	var b strings.Builder
	inicio := 1
	enCadena, enComentario := false, false
	cerrar := func(veces int) {
		if t := b.String(); !soloComentarios(t) {
			for range veces {
				out = append(out, Lote{Texto: strings.TrimRight(t, "\n"), Linea: inicio})
			}
		}
		b.Reset()
	}
	lineas := strings.Split(script, "\n")
	for n, l := range lineas {
		if !enCadena && !enComentario {
			if m := reGo.FindStringSubmatch(l); m != nil {
				veces := 1
				if m[1] != "" {
					veces, _ = strconv.Atoi(m[1])
				}
				cerrar(veces)
				inicio = n + 2
				continue
			}
		}
		if b.Len() == 0 && strings.TrimSpace(l) == "" && !enCadena && !enComentario {
			inicio = n + 2 // las líneas vacías antes del lote no cuentan
			continue
		}
		enCadena, enComentario = estadoLinea(l, enCadena, enComentario)
		b.WriteString(l)
		b.WriteByte('\n')
	}
	cerrar(1)
	return out
}

// estadoLinea recorre una línea y dice si al final queda abierta una cadena '…'
// o un comentario /* … */.
func estadoLinea(l string, enCadena, enComentario bool) (bool, bool) {
	for i := 0; i < len(l); i++ {
		switch {
		case enComentario:
			if strings.HasPrefix(l[i:], "*/") {
				enComentario = false
				i++
			}
		case enCadena:
			if l[i] == '\'' {
				if i+1 < len(l) && l[i+1] == '\'' {
					i++
					continue
				}
				enCadena = false
			}
		case l[i] == '\'':
			enCadena = true
		case strings.HasPrefix(l[i:], "--"):
			return enCadena, enComentario
		case strings.HasPrefix(l[i:], "/*"):
			enComentario = true
			i++
		case l[i] == '[': // [nombre con ' o --]
			if j := strings.IndexByte(l[i:], ']'); j > 0 {
				i += j
			}
		}
	}
	return enCadena, enComentario
}

// soloComentarios: el texto no tiene ninguna sentencia (vacío, comentarios o ;).
func soloComentarios(s string) bool {
	enComentario := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		for l != "" {
			if enComentario {
				i := strings.Index(l, "*/")
				if i < 0 {
					l = ""
					break
				}
				enComentario = false
				l = strings.TrimSpace(l[i+2:])
				continue
			}
			switch {
			case strings.HasPrefix(l, "--"):
				l = ""
			case strings.HasPrefix(l, "/*"):
				enComentario = true
				l = l[2:]
			case strings.HasPrefix(l, ";"):
				l = strings.TrimSpace(l[1:])
			default:
				return false
			}
		}
	}
	return true
}
