package postgres

import (
	"context"

	"github.com/zara-te05/Marga/internal/datos/ramabd"
)

func (Motor) BaseDeCadena(cadena string) (string, error) { return ramabd.BaseDeURL(cadena) }

func (Motor) ConBase(cadena, base string) (string, error) { return ramabd.ConBase(cadena, base) }

// Servidor: PostgreSQL copia la base completa con CREATE DATABASE … TEMPLATE.
func (Motor) Servidor(ctx context.Context, cadena string) (ramabd.Servidor, error) {
	a, err := ramabd.AbrirAdmin(ctx, cadena)
	if err != nil {
		return nil, err
	}
	return a, nil
}
