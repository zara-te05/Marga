package riesgo

import "regexp"

var (
	reTx      = regexp.MustCompile(`(?i)^(?:COMMIT|END|ROLLBACK|ABORT)\b`)
	reTxPunto = regexp.MustCompile(`(?i)^ROLLBACK\s+(?:WORK\s+|TRANSACTION\s+)?TO\b`) // a un SAVEPOINT: no termina nada
	// En MySQL, empezar otra transacción (o encender autocommit) confirma la que está abierta.
	reTxMySQL = regexp.MustCompile(`(?i)^(?:BEGIN|START\s+TRANSACTION|SET\s+(?:SESSION\s+|@@(?:SESSION\.)?)?AUTOCOMMIT)\b`)
	// En T-SQL el ; es opcional: COMMIT puede ir en cualquier línea de la sentencia.
	reTxTSQL = regexp.MustCompile(`(?im)^\s*(?:COMMIT|ROLLBACK)\b`)
)

// TerminaTransaccion: el script trae un COMMIT, ROLLBACK… propio, que cerraría la transacción
// en la que Marga lo prueba y haría que sus cambios se quedaran. Los que están dentro de una
// función o un procedimiento que se crea no cuentan.
func TerminaTransaccion(motor, sql string) bool {
	for _, s := range dividir(sql) {
		switch {
		case motor == "sqlserver":
			if !reModuloTSQL.MatchString(s.orig) && reTxTSQL.MatchString(s.orig) {
				return true
			}
		case reTx.MatchString(s.orig) && !reTxPunto.MatchString(s.orig), motor == "mysql" && reTxMySQL.MatchString(s.orig):
			return true
		}
	}
	return false
}
