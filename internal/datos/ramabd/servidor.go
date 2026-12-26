package ramabd

import (
	"context"
	"fmt"
)

// Servidor es lo que Marga necesita de un servidor de base de datos para darle una
// base a cada rama. Admin lo implementa para PostgreSQL; MySQL y SQL Server, en su motor.
type Servidor interface {
	Existe(ctx context.Context, base string) (bool, error)
	// Marca devuelve la rama con la que Marga marcó la base ("" si no la creó Marga).
	Marca(ctx context.Context, base string) (string, error)
	Tamano(ctx context.Context, base string) (int64, error)
	// Copiar crea `destino` como copia (esquema y datos) de `origen` y la marca. Si falla,
	// no deja la copia a medias. ErrOcupada si el motor no puede copiar una base en uso.
	Copiar(ctx context.Context, origen, destino, rama string) error
	CrearVacia(ctx context.Context, destino, rama string) error
	// Borrar se niega si la base no tiene la marca de Marga o es `protegida`; con
	// forzar=false, también si alguien la está usando (ErrOcupada).
	Borrar(ctx context.Context, base, protegida string, forzar bool) error
	Close() error
}

var _ Servidor = (*Admin)(nil)

// PuedeBorrar son las comprobaciones de Borrar, iguales en todos los motores.
// Devuelve false (sin error) si la base ya no existe.
func PuedeBorrar(ctx context.Context, s Servidor, base, protegida string) (bool, error) {
	if base == "" || base == protegida {
		return false, fmt.Errorf("%s es la base principal: Marga no la borra", base)
	}
	existe, err := s.Existe(ctx, base)
	if err != nil || !existe {
		return false, err
	}
	marca, err := s.Marca(ctx, base)
	if err != nil {
		return false, err
	}
	if marca == "" {
		return false, fmt.Errorf("no se borró %s: %w (no la creó Marga como base de rama)", base, ErrSinMarca)
	}
	return true, nil
}
