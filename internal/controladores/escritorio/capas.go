package escritorio

import (
	"regexp"
	"time"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
)

// Las clases de migración: la app dibuja cada una como una roca distinta.
var clases = []struct {
	nombre string
	re     *regexp.Regexp
}{
	{"quita", regexp.MustCompile(`(?im)(^|;)\s*DROP\s+TABLE\b|\bDROP\s+COLUMN\b|(^|;)\s*TRUNCATE\b`)},
	{"tabla", regexp.MustCompile(`(?im)(^|;)\s*CREATE\s+(\w+\s+)?TABLE\b`)},
	{"altera", regexp.MustCompile(`(?im)(^|;)\s*ALTER\s+TABLE\b`)},
	{"objeto", regexp.MustCompile(`(?im)(^|;)\s*(CREATE|ALTER|DROP)\s+(OR\s+(REPLACE|ALTER)\s+)?(\w+\s+)?(VIEW|FUNCTION|PROC|PROCEDURE|TRIGGER|TYPE|DOMAIN|SEQUENCE)\b`)},
	{"indice", regexp.MustCompile(`(?im)(^|;)\s*(CREATE|DROP)\s+(\w+\s+)*INDEX\b`)},
	{"datos", regexp.MustCompile(`(?im)(^|;)\s*(INSERT|UPDATE|DELETE|MERGE|REPLACE\s+INTO)\b`)},
}

var reComentario = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)

// claseDe dice qué hace sobre todo una migración: tabla, altera, quita, objeto, indice, datos u otra.
func claseDe(up string) string {
	sql := reComentario.ReplaceAllString(up, "")
	for _, c := range clases {
		if c.re.MatchString(sql) {
			return c.nombre
		}
	}
	return "otra"
}

type sandbox struct {
	Origen   string    `json:"origen"`
	Base     string    `json:"base"`
	CreadoEn time.Time `json:"creado_en"`
	Nuevas   []string  `json:"nuevas"`   // las migraciones que no traía al crearse
	Escritas []string  `json:"escritas"` // de esas, las que se crearon durante el sandbox (descartar puede borrarlas)
}

func verSandbox(p *proyecto.Proyecto) (*sandbox, error) {
	s, err := p.Sandbox()
	if s == nil || err != nil {
		return nil, err
	}
	locales, err := p.Migraciones()
	if err != nil {
		return nil, err
	}
	traia, habia := map[string]bool{}, map[string]bool{}
	for _, v := range s.Aplicadas {
		traia[v] = true
	}
	for _, id := range s.Migraciones {
		habia[id] = true
	}
	out := &sandbox{Origen: s.Origen, Base: s.Base, CreadoEn: s.CreadoEn, Nuevas: []string{}, Escritas: []string{}}
	for _, l := range locales {
		if !traia[l.Version] {
			out.Nuevas = append(out.Nuevas, l.ID())
		}
		if !habia[l.ID()] {
			out.Escritas = append(out.Escritas, l.ID())
		}
	}
	return out, nil
}
