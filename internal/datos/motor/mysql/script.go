package mysql

// Ejecutar scripts. El driver manda todo el archivo de una vez (multiStatements) y
// el servidor separa las sentencias, incluidas las de un CREATE PROCEDURE con
// BEGIN … END. Lo único que el servidor no entiende es DELIMITER: es una orden del
// cliente `mysql` (y de Workbench), no SQL. Como mucha gente escribe sus
// procedimientos y triggers con DELIMITER, Marga lo interpreta aquí.

import (
	"context"
	"regexp"
	"strings"
)

var reDelimiter = regexp.MustCompile(`(?im)^[ \t]*DELIMITER[ \t]+(\S+)[ \t]*$`)

// Ejecutar corre un script con una o varias sentencias.
func (Motor) Ejecutar(ctx context.Context, q Ejecutor, script string) error {
	for _, s := range Sentencias(script) {
		if _, err := q.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// Sentencias divide un script en los trozos que se mandan al servidor. Sin
// DELIMITER es un solo trozo (el servidor lo separa). Con DELIMITER, cada bloque
// con el delimitador normal (;) va completo y los bloques con otro delimitador
// ($$, //…) se cortan en ese delimitador: cada trozo es una sentencia.
func Sentencias(script string) []string {
	if !reDelimiter.MatchString(script) {
		if soloComentarios(script) {
			return nil
		}
		return []string{script}
	}
	var out []string
	agregar := func(s string) {
		if !soloComentarios(s) {
			out = append(out, s)
		}
	}
	delim := ";"
	resto := script
	for {
		loc := reDelimiter.FindStringSubmatchIndex(resto)
		bloque := resto
		if loc != nil {
			bloque = resto[:loc[0]]
		}
		if delim == ";" {
			agregar(bloque)
		} else {
			for _, s := range cortar(bloque, delim) {
				agregar(s)
			}
		}
		if loc == nil {
			break
		}
		delim = resto[loc[2]:loc[3]]
		resto = resto[loc[1]:]
	}
	return out
}

// cortar separa el texto en `delim`, sin cortar dentro de comillas ni comentarios.
func cortar(texto, delim string) []string {
	var out []string
	inicio := 0
	for i := 0; i < len(texto); i++ {
		switch c := texto[i]; {
		case c == '\'' || c == '"' || c == '`':
			i = finCita(texto, i)
		case c == '-' && strings.HasPrefix(texto[i:], "-- "), c == '#':
			if j := strings.IndexByte(texto[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(texto)
			}
		case c == '/' && strings.HasPrefix(texto[i:], "/*"):
			if j := strings.Index(texto[i+2:], "*/"); j >= 0 {
				i += j + 3
			} else {
				i = len(texto)
			}
		case strings.HasPrefix(texto[i:], delim):
			out = append(out, texto[inicio:i])
			i += len(delim) - 1
			inicio = i + 1
		}
	}
	if inicio < len(texto) {
		out = append(out, texto[inicio:])
	}
	return out
}

// finCita devuelve la posición de la comilla que cierra la que abre en i.
func finCita(texto string, i int) int {
	q := texto[i]
	for j := i + 1; j < len(texto); j++ {
		switch texto[j] {
		case '\\':
			if q != '`' {
				j++
			}
		case q:
			if j+1 < len(texto) && texto[j+1] == q { // '' dentro de la cadena
				j++
				continue
			}
			return j
		}
	}
	return len(texto)
}

// soloComentarios: el texto no tiene ninguna sentencia (vacío, comentarios o ;).
func soloComentarios(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && l != ";" && !strings.HasPrefix(l, "--") && !strings.HasPrefix(l, "#") {
			return false
		}
	}
	return true
}
