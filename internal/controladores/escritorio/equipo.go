package escritorio

import (
	"errors"
	"net/http"
	"strings"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/internal/datos/remoto"
)

// verEquipo: con qué servidor trabaja el proyecto, quién eres ahí y qué falta enviar o bajar.
// Que el servidor no responda no es un error de la app: se dice en "problema".
func (s *Servidor) verEquipo(w http.ResponseWriter, _ *http.Request, p *proyecto.Proyecto) error {
	type commit struct {
		Mensaje string `json:"mensaje"`
		Autor   string `json:"autor"`
	}
	out := struct {
		Servidor  string   `json:"servidor"`
		Repo      int64    `json:"repo"`
		Rama      string   `json:"rama"`
		Usuario   string   `json:"usuario"`
		Email     string   `json:"email"`
		Problema  string   `json:"problema"`
		PorEnviar []string `json:"por_enviar"`
		PorBajar  []commit `json:"por_bajar"`
	}{Servidor: p.Config.Servidor, Repo: p.Config.RepoID, Rama: s.op.Rama(p), PorEnviar: []string{}, PorBajar: []commit{}}
	if out.Servidor == "" {
		return bien(w, out)
	}
	cli, cred, err := remoto.Conectado(out.Servidor)
	if err != nil {
		return bien(w, out) // sin sesión
	}
	out.Usuario, out.Email = cred.Nombre, cred.Email
	if out.Repo == 0 {
		return bien(w, out)
	}
	locales, err := p.Migraciones()
	if err != nil {
		return err
	}
	enviadas, err := p.Remoto()
	if err != nil {
		return err
	}
	hist, err := cli.Historial(out.Repo, out.Rama)
	var re *remoto.Error
	if errors.As(err, &re) && re.Status == http.StatusNotFound { // la rama todavía no está en el servidor
		if _, errR := cli.Repo(out.Repo); errR == nil {
			err = nil
		}
	}
	if err != nil {
		out.Problema = err.Error()
		return bien(w, out)
	}
	tengo := map[string]bool{}
	for _, l := range locales {
		en := false
		for _, c := range hist.Commits { // la misma identidad que usa push: el commit guardado o el mismo SQL
			if c.Hash == enviadas[l.ID()] || c.Checksum == l.Checksum {
				tengo[c.Hash], en = true, true
			}
		}
		if !en {
			out.PorEnviar = append(out.PorEnviar, l.ID())
		}
	}
	for _, c := range hist.Commits {
		if !tengo[c.Hash] {
			out.PorBajar = append(out.PorBajar, commit{c.PrimeraLinea(), c.NombreAutor()})
		}
	}
	return bien(w, out)
}

// proyectosDelServidor: los que se pueden vincular, con el mismo motor.
func (s *Servidor) proyectosDelServidor(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	cli, _, err := remoto.Conectado(remoto.NormalizarServidor(r.URL.Query().Get("servidor")))
	if err != nil {
		return err
	}
	rs, err := cli.Repos()
	if err != nil {
		return err
	}
	type repo struct {
		ID     int64  `json:"id"`
		Nombre string `json:"nombre"`
		Dueno  string `json:"dueno"`
	}
	out := []repo{}
	for _, x := range rs {
		if strings.EqualFold(x.Motor, p.Config.Motor) && x.Permiso != "lectura" {
			out = append(out, repo{x.ID, x.Nombre, x.Propietario})
		}
	}
	return bien(w, map[string]any{"proyectos": out})
}
