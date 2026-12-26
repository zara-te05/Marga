package sqlserver

import (
	"fmt"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Renombrar usa sp_rename. SQL Server no lo permite si un CHECK, una columna calculada o un
// módulo con SCHEMABINDING usan el nombre ("participates in enforced dependencies"). Va en
// su propio lote: lo que sigue se compila cuando el nombre nuevo ya existe.
func (Motor) Renombrar(e esquema.Esquema, r esquema.Renombre) (string, error) {
	tabla, nombre := r.Padre, r.De
	switch r.Clase {
	case esquema.RenombreValor:
		return "", fmt.Errorf("SQL Server no tiene tipos ENUM")
	case esquema.RenombreTabla:
		tabla = r.De
		if esquemaDe(r.De) != esquemaDe(r.A) {
			return "", fmt.Errorf("%s y %s están en esquemas distintos: usa ALTER SCHEMA … TRANSFER a mano", r.De, r.A)
		}
		nombre = sinEsquema(r.De)
	}
	atado := func(tipo, quien, def string) error {
		if strings.Contains(strings.ToUpper(def), "SCHEMABINDING") && esquema.Menciona(def, nombre) {
			return fmt.Errorf("SQL Server no renombra %s porque la usa %s %s con SCHEMABINDING", nombre, tipo, quien)
		}
		return nil
	}
	for _, v := range e.Vistas {
		if err := atado("la vista", v.Nombre, v.Definicion); err != nil {
			return "", err
		}
	}
	for _, f := range e.Funciones {
		if err := atado("la función", f.Nombre, f.Definicion); err != nil {
			return "", err
		}
	}
	if r.Clase == esquema.RenombreTabla {
		return fmt.Sprintf("EXEC sp_rename %s, %s;\nGO", texto(citarTabla(r.De)), texto(sinEsquema(r.A))), nil
	}
	if t := e.Buscar(tabla); t != nil {
		for _, c := range t.Checks {
			if esquema.Menciona(c.Definicion, r.De) {
				return "", fmt.Errorf("SQL Server no renombra %s.%s porque la usa un CHECK: %s", tabla, r.De, c.Definicion)
			}
		}
		for _, c := range t.Columnas {
			if esCalculada(c) && esquema.Menciona(c.Tipo, r.De) {
				return "", fmt.Errorf("SQL Server no renombra %s.%s porque la usa la columna calculada %s", tabla, r.De, c.Nombre)
			}
		}
		for _, i := range t.Indices {
			if _, filtro, ok := strings.Cut(i.Definicion, " WHERE "); ok && esquema.Menciona(filtro, r.De) {
				return "", fmt.Errorf("SQL Server no renombra %s.%s porque la usa el filtro del índice %s", tabla, r.De, i.Nombre)
			}
		}
	}
	return fmt.Sprintf("EXEC sp_rename %s, %s, 'COLUMN';\nGO", texto(citarTabla(tabla)+"."+citar(r.De)), texto(r.A)), nil
}

func sinEsquema(n string) string { return n[strings.LastIndex(n, ".")+1:] }
