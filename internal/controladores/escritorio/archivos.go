package escritorio

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
)

type archivo struct {
	Ruta  string `json:"ruta"`  // desde la raíz del proyecto, con /
	Grupo string `json:"grupo"` // migraciones, repetibles o seeds
}

type carpetaSQL struct{ grupo, dir string }

func carpetasSQL(p *proyecto.Proyecto) []carpetaSQL {
	return []carpetaSQL{{"migraciones", p.DirMigraciones()}, {"repetibles", p.DirRepetibles()}, {"seeds", p.DirSeeds()}}
}

func rutaRel(p *proyecto.Proyecto, dir, nombre string) string {
	r, err := filepath.Rel(p.Raiz, filepath.Join(dir, filepath.FromSlash(nombre)))
	if err != nil {
		return nombre
	}
	return filepath.ToSlash(r)
}

func esSQL(nombre string) bool { return strings.EqualFold(filepath.Ext(nombre), ".sql") }

func listarArchivos(p *proyecto.Proyecto) ([]archivo, error) {
	out := []archivo{}
	for _, c := range carpetasSQL(p) {
		err := filepath.WalkDir(c.dir, func(ruta string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if !d.IsDir() && esSQL(d.Name()) {
				rel, err := filepath.Rel(c.dir, ruta)
				if err != nil {
					return err
				}
				out = append(out, archivo{rutaRel(p, c.dir, rel), c.grupo})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// abrirArchivo solo deja tocar los .sql de las carpetas de Marga. os.Root impide salir del
// proyecto con .. o con enlaces.
func abrirArchivo(p *proyecto.Proyecto, ruta string, modo int) (*os.File, error) {
	permitida := false
	for _, c := range carpetasSQL(p) {
		permitida = permitida || strings.HasPrefix(ruta, rutaRel(p, c.dir, "")+"/")
	}
	if !permitida || !esSQL(ruta) || !filepath.IsLocal(filepath.FromSlash(ruta)) || strings.Contains(ruta, "..") {
		return nil, errEstado{errors.New("ese archivo no es de las carpetas de SQL del proyecto"), http.StatusForbidden}
	}
	raiz, err := os.OpenRoot(p.Raiz)
	if err != nil {
		return nil, err
	}
	defer raiz.Close()
	f, err := raiz.OpenFile(filepath.FromSlash(ruta), modo, 0o644)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errEstado{errors.New(ruta + " ya no existe"), http.StatusNotFound}
	}
	return f, err
}

func huella(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *Servidor) leerArchivo(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	f, err := abrirArchivo(p, r.URL.Query().Get("ruta"), os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	return bien(w, map[string]string{"contenido": strings.ReplaceAll(string(b), "\r\n", "\n"), "version": huella(b)})
}

// guardarArchivo no pisa lo que otro programa cambió: version es la huella de lo que se leyó.
func (s *Servidor) guardarArchivo(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	var b struct {
		Contenido string
		Version   string
	}
	if err := leer(w, r, &b); err != nil {
		return err
	}
	f, err := abrirArchivo(p, r.URL.Query().Get("ruta"), os.O_RDWR)
	if err != nil {
		return err
	}
	defer f.Close()
	antes, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if huella(antes) != b.Version {
		return errEstado{errors.New("el archivo cambió fuera de la app desde que lo abriste"), http.StatusConflict}
	}
	nuevo := b.Contenido
	if strings.Contains(string(antes), "\r\n") { // conserva los saltos de línea de Windows
		nuevo = strings.ReplaceAll(nuevo, "\n", "\r\n")
	}
	if _, err := f.WriteAt([]byte(nuevo), 0); err != nil {
		return err
	}
	if err := f.Truncate(int64(len(nuevo))); err != nil {
		return err
	}
	return bien(w, map[string]string{"version": huella([]byte(nuevo))})
}
