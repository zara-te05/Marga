package postgres

import (
	"fmt"
	"strings"

	"github.com/lib/pq"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Renombrar: PostgreSQL actualiza solo los índices, llaves, CHECK y vistas que usan el nombre.
func (Motor) Renombrar(_ esquema.Esquema, r esquema.Renombre) (string, error) {
	switch r.Clase {
	case esquema.RenombreTabla:
		if esquemaPg(r.De) != esquemaPg(r.A) {
			return "", fmt.Errorf("%s y %s están en esquemas distintos: usa ALTER TABLE … SET SCHEMA a mano", r.De, r.A)
		}
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", citar(r.De), citarUno(sinEsquemaPg(r.A))), nil
	case esquema.RenombreValor:
		return fmt.Sprintf("ALTER TYPE %s RENAME VALUE %s TO %s;", citar(r.Padre), pq.QuoteLiteral(r.De), pq.QuoteLiteral(r.A)), nil
	}
	return fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;", citar(r.Padre), citarUno(r.De), citarUno(r.A)), nil
}

func esquemaPg(n string) string {
	if i := strings.LastIndex(n, "."); i >= 0 {
		return n[:i]
	}
	return "public"
}

func sinEsquemaPg(n string) string { return n[strings.LastIndex(n, ".")+1:] }
