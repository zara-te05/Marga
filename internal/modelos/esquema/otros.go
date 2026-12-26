package esquema

import (
	"fmt"
	"slices"
)

// Otro es un objeto que solo tiene nombre y definición. Hoy los usa SQL Server.
type Otro struct {
	Tipo       string   `json:"tipo"`
	Nombre     string   `json:"nombre"`
	Definicion string   `json:"definicion"` // lo que va después de CREATE … nombre
	Depende    []string `json:"depende,omitempty"`
}

// Tipos de Otro.
const (
	OtroSecuencia         = "secuencia"
	OtroSinonimo          = "sinonimo"
	OtroTipoTabla         = "tipo_tabla"
	OtroFuncionParticion  = "funcion_particion"
	OtroEsquemaParticion  = "esquema_particion"
	OtroPoliticaSeguridad = "politica_seguridad"
)

var nombreOtro = map[string]string{
	OtroSecuencia: "secuencia", OtroSinonimo: "sinónimo", OtroTipoTabla: "tipo de tabla",
	OtroFuncionParticion: "función de partición", OtroEsquemaParticion: "esquema de partición",
	OtroPoliticaSeguridad: "política de seguridad",
}

func (o Otro) Clave() string { return o.Tipo + ":" + o.Nombre }

// Etiqueta: "secuencia ventas.folios".
func (o Otro) Etiqueta() string { return nombreOtro[o.Tipo] + " " + o.Nombre }

func (e Esquema) BuscarOtro(clave string) *Otro {
	for i := range e.Otros {
		if e.Otros[i].Clave() == clave {
			return &e.Otros[i]
		}
	}
	return nil
}

func compararOtros(a, d Esquema) []string {
	var out []string
	for _, od := range d.Otros {
		oa := a.BuscarOtro(od.Clave())
		switch {
		case oa == nil:
			out = append(out, "+ "+od.Etiqueta())
		case oa.Definicion != od.Definicion:
			out = append(out, fmt.Sprintf("~ %s: cambió su definición", od.Etiqueta()))
		}
	}
	for _, oa := range a.Otros {
		if d.BuscarOtro(oa.Clave()) == nil {
			out = append(out, "- "+oa.Etiqueta())
		}
	}
	return out
}

// completar4 toma de `actual` lo que el formato 3 no guardaba.
func completar4(viejo, actual Esquema) (Esquema, []string) {
	if viejo.Version >= 4 {
		return viejo, nil
	}
	e := viejo
	e.Version = 4
	e.Otros = slices.Clone(actual.Otros)
	var nuevos []string
	for _, o := range e.Otros {
		nuevos = append(nuevos, o.Etiqueta())
	}
	if actual.Motor != "sqlserver" {
		return e, nuevos
	}
	e.Tablas = slices.Clone(viejo.Tablas)
	for i := range e.Tablas {
		if a := actual.Buscar(e.Tablas[i].Nombre); a != nil && a.Particion != "" && e.Tablas[i].Particion == "" {
			e.Tablas[i].Particion = a.Particion
			e.Tablas[i].Indices = a.Indices // antes incluían la columna de partición
			nuevos = append(nuevos, "particiones de "+a.Nombre)
		}
	}
	return e, nuevos
}
