package motor

import "context"

// ConLimpieza: el motor sabe borrar y listar las bases temporales que creó
// BaseTemporal, aunque ya haya terminado el proceso que las creó (lo usa
// marga sandbox, cuya base vive entre varios comandos). Opcional.
type ConLimpieza interface {
	// BorrarBase borra una base temporal de Marga (su nombre empieza con "marga_")
	// del servidor de `cadena`. Si ya no existe, no es un error.
	BorrarBase(ctx context.Context, cadena, nombre string) error
	// ListarBases devuelve las bases del servidor cuyo nombre empieza con `prefijo`.
	ListarBases(ctx context.Context, cadena, prefijo string) ([]string, error)
}
