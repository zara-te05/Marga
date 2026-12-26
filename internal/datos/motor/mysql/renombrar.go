package mysql

import (
	"fmt"
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Renombrar: MySQL actualiza índices y llaves, pero no deja renombrar una columna que
// use un CHECK o una columna generada (error 3959 o 3108).
func (Motor) Renombrar(e esquema.Esquema, r esquema.Renombre) (string, error) {
	switch r.Clase {
	case esquema.RenombreTabla:
		// Los permisos no siguen a la tabla: se quitan aquí y se vuelven a dar con el nombre nuevo.
		var antes []esquema.Permiso
		if t := e.Buscar(r.De); t != nil {
			antes = t.Permisos
		}
		return lineas(cambiarPermisos(r.De, antes, nil)) + fmt.Sprintf("RENAME TABLE %s TO %s;", citar(r.De), citar(r.A)), nil
	case esquema.RenombreValor:
		return "", fmt.Errorf("en MySQL los valores de un ENUM son parte de la columna: no se renombran con --renombrar")
	}
	if t := e.Buscar(r.Padre); t != nil {
		for _, c := range t.Checks {
			if esquema.Menciona(c.Definicion, r.De) {
				return "", fmt.Errorf("MySQL no renombra %s.%s porque la usa el CHECK %s", r.Padre, r.De, c.Nombre)
			}
		}
		for _, c := range t.Columnas {
			if strings.Contains(c.Tipo, " GENERATED ") && esquema.Menciona(c.Tipo, r.De) {
				return "", fmt.Errorf("MySQL no renombra %s.%s porque la usa la columna generada %s", r.Padre, r.De, c.Nombre)
			}
		}
	}
	return fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;", citar(r.Padre), citar(r.De), citar(r.A)), nil
}

// TrasRenombrar: al renombrar una tabla, MySQL renombra también las restricciones a las que
// él les puso nombre (clientes_chk_1 → personas_chk_1, clientes_ibfk_1 → personas_ibfk_1).
func (Motor) TrasRenombrar(e *esquema.Esquema, r esquema.Renombre) {
	t := e.Buscar(r.A)
	if r.Clase != esquema.RenombreTabla || t == nil {
		return
	}
	t.Permisos = nil
	for i := range t.Checks {
		if n, ok := strings.CutPrefix(t.Checks[i].Nombre, r.De+"_chk_"); ok {
			t.Checks[i].Nombre = r.A + "_chk_" + n
		}
	}
	for i := range t.FKs {
		if n, ok := strings.CutPrefix(t.FKs[i].Nombre, r.De+"_ibfk_"); ok {
			t.FKs[i].Nombre = r.A + "_ibfk_" + n
		}
	}
}
