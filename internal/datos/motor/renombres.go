package motor

import (
	"strings"

	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// ConRenombres: el motor sabe renombrar tablas y columnas sin perder sus datos. Opcional.
type ConRenombres interface {
	// Renombrar escribe el SQL de un renombre. `e` es el esquema justo antes: hay motores
	// que no renombran una columna si la usa un CHECK o una columna calculada, y ahí se
	// devuelve un error que lo explica.
	Renombrar(e esquema.Esquema, r esquema.Renombre) (string, error)
}

// conAjusteDeNombres: al renombrar, el motor cambia por su cuenta el nombre de otras cosas.
type conAjusteDeNombres interface {
	TrasRenombrar(e *esquema.Esquema, r esquema.Renombre)
}

// GenerarConRenombres es Motor.Generar cuando se sabe que algo cambió de nombre: primero
// se renombra y después se genera el resto de los cambios sobre el esquema renombrado.
func GenerarConRenombres(m Motor, antes, despues esquema.Esquema, rs []esquema.Renombre) (esquema.Cambios, error) {
	if len(rs) == 0 {
		return m.Generar(antes, despues), nil
	}
	up, medio, err := renombrar(m, antes, rs)
	if err != nil {
		return esquema.Cambios{}, err
	}
	down, medioDown, err := renombrar(m, despues, esquema.Invertir(rs))
	if err != nil {
		return esquema.Cambios{}, err
	}
	gen := m.Generar(medio, despues)
	regreso := m.Generar(medioDown, antes)
	return esquema.Cambios{Up: up + gen.Up, Down: down + regreso.Up, Avisos: gen.Avisos}, nil
}

func renombrar(m Motor, e esquema.Esquema, rs []esquema.Renombre) (string, esquema.Esquema, error) {
	con, ok := m.(ConRenombres)
	if !ok {
		return "", e, errSinRenombres(m.Nombre())
	}
	var b strings.Builder
	for _, r := range rs {
		s, err := con.Renombrar(e, r)
		if err != nil {
			return "", e, err
		}
		b.WriteString(s + "\n")
		e = esquema.Renombrar(e, []esquema.Renombre{r})
		if aj, ok := m.(conAjusteDeNombres); ok {
			aj.TrasRenombrar(&e, r)
		}
	}
	return b.String(), e, nil
}

type errSinRenombres string

func (e errSinRenombres) Error() string {
	return "Marga todavía no sabe renombrar en " + string(e)
}
