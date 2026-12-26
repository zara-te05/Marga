package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/zara-te05/Marga/internal/datos/ramabd"
)

// BorrarBase borra una base temporal de Marga. ramabd.Admin.Borrar además exige que
// la base lleve la marca de Marga, así que nunca borra una base ajena.
func (Motor) BorrarBase(ctx context.Context, cadena, nombre string) error {
	if !strings.HasPrefix(nombre, "marga_") {
		return fmt.Errorf("%s no es una base temporal de Marga: no se borra", nombre)
	}
	admin, err := ramabd.AbrirAdmin(ctx, cadena)
	if err != nil {
		return err
	}
	defer admin.Close()
	return admin.Borrar(ctx, nombre, "", true)
}

// ListarBases devuelve las bases del servidor que empiezan con `prefijo`.
func (Motor) ListarBases(ctx context.Context, cadena, prefijo string) ([]string, error) {
	admin, err := ramabd.AbrirAdmin(ctx, cadena)
	if err != nil {
		return nil, err
	}
	defer admin.Close()
	rows, err := admin.DB.QueryContext(ctx, `SELECT datname FROM pg_database ORDER BY datname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		if strings.HasPrefix(n, prefijo) {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}
