package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/zara-te05/Marga/internal/datos/store"
)

// Objetos repetibles (la carpeta sql/ del proyecto) y sus revisiones.

func (s *Server) listarRepetibles(w http.ResponseWriter, r *http.Request) {
	rama := r.URL.Query().Get("rama")
	if rama == "" {
		rama = "main"
	}
	rs, err := s.store.ListarRepetibles(r.Context(), repoID(r), rama)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rs)
}

func (s *Server) guardarRepetibles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rama     string                 `json:"rama"`
		Archivos []store.NuevoRepetible `json:"archivos"`
	}
	if !decode(w, r, &body) {
		return
	}
	res, err := s.store.GuardarRepetibles(r.Context(), usuario(r), repoID(r), strings.TrimSpace(body.Rama), body.Archivos)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) estadoRepetibles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Checksums []string `json:"checksums"`
	}
	if !decode(w, r, &body) {
		return
	}
	rs, err := s.store.EstadoRepetibles(r.Context(), repoID(r), body.Checksums)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rs)
}

// idRepetible lee {rid}; si no es un número responde 404.
func idRepetible(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "objeto repetible no encontrado")
	}
	return id, err == nil
}

func (s *Server) obtenerRepetible(w http.ResponseWriter, r *http.Request) {
	id, ok := idRepetible(w, r)
	if !ok {
		return
	}
	rep, err := s.store.ObtenerRepetible(r.Context(), repoID(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) revisarRepetible(w http.ResponseWriter, r *http.Request) {
	id, ok := idRepetible(w, r)
	if !ok {
		return
	}
	var body struct {
		Estado     string `json:"estado"`
		Comentario string `json:"comentario"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.store.RevisarRepetible(r.Context(), usuario(r), repoID(r), id, body.Estado, body.Comentario); err != nil {
		s.fail(w, err)
		return
	}
	s.obtenerRepetible(w, r)
}

func (s *Server) quitarRevisionRepetible(w http.ResponseWriter, r *http.Request) {
	id, ok := idRepetible(w, r)
	if !ok {
		return
	}
	if err := s.store.QuitarRevisionRepetible(r.Context(), usuario(r), repoID(r), id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
