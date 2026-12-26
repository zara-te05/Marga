package proyecto

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// NombreSandbox es el nombre del entorno que apunta a la base virtual (marga sandbox).
const NombreSandbox = "sandbox"

// Sandbox es el estado de la base virtual y desechable del proyecto. Se guarda en
// .marga/sandbox.json, que NO se versiona: es de esta máquina. Hay uno a la vez.
type Sandbox struct {
	// Origen: el entorno del que se tomó el historial (dev…).
	Origen string `json:"origen"`
	Motor  string `json:"motor"`
	// Base: el nombre de la base temporal en el servidor.
	Base string `json:"base"`
	// URL: la cadena de conexión a esa base.
	URL      string    `json:"url"`
	CreadoEn time.Time `json:"creado_en"`
	// Migraciones: los archivos de migrations/ que existían al crearlo.
	Migraciones []string `json:"migraciones"`
	// Aplicadas: las versiones que ya traía el sandbox al crearlo. Lo demás es "nuevo".
	Aplicadas []string `json:"aplicadas"`
	// Esquema: el esquema del sandbox recién creado (JSON), para comprobar que los DOWN
	// de lo nuevo dejan la base exactamente como empezó.
	Esquema json.RawMessage `json:"esquema,omitempty"`
}

// Sandbox devuelve el sandbox activo, o nil si no hay.
func (p *Proyecto) Sandbox() (*Sandbox, error) {
	if _, err := os.Stat(p.ruta("sandbox.json")); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	s := &Sandbox{}
	if err := p.leerJSON("sandbox.json", s); err != nil {
		return nil, err
	}
	return s, nil
}

func (p *Proyecto) GuardarSandbox(s *Sandbox) error {
	p.asegurarIgnorado("sandbox.json")
	return p.escribirJSON("sandbox.json", s, 0o600)
}

func (p *Proyecto) BorrarSandbox() error {
	if err := os.Remove(p.ruta("sandbox.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ArchivosMigracion son las rutas del .up.sql y el .down.sql de una migración.
func (p *Proyecto) ArchivosMigracion(m Migracion) (up, down string) {
	base := filepath.Join(p.DirMigraciones(), m.Version+"_"+m.Nombre)
	return base + ".up.sql", base + ".down.sql"
}

// sinSandbox quita el entorno del sandbox: no cuenta cuando hay que adivinar
// "el único entorno" (así marga up sigue funcionando sin --env mientras hay uno).
func sinSandbox(m map[string]Entorno) map[string]Entorno {
	out := make(map[string]Entorno, len(m))
	for k, v := range m {
		if k != NombreSandbox {
			out[k] = v
		}
	}
	return out
}
