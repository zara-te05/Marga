package escritorio

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/zara-te05/Marga/internal/datos/proyecto"
)

// marga prepara un comando de la CLI en esa carpeta: sin colores y sin preguntas.
func (s *Servidor) marga(raiz string, args ...string) *exec.Cmd {
	c := exec.Command(s.op.Ejecutable, args...)
	c.Dir = raiz
	c.Env = append(os.Environ(), "MARGA_NO_INTERACTIVO=1", "NO_COLOR=1", "MARGA_UI_PAUSA=")
	aparte(c)
	return c
}

type pedido struct {
	Accion      string   `json:"accion"`
	Entorno     string   `json:"entorno"`
	Descripcion string   `json:"descripcion"`
	Renombres   []string `json:"renombres"`
	URL         string   `json:"url"`
	Compartido  bool     `json:"compartido"`
	Servidor    string   `json:"servidor"`
	Email       string   `json:"email"`
	Clave       string   `json:"clave"` // va por el entorno del comando, no en sus argumentos
	Repo        int64    `json:"repo"`
	Opcion      bool     `json:"opcion"`     // con datos de prueba, con riesgo alto… según la acción
	Confirmado  string   `json:"confirmado"` // el nombre del entorno, escrito por la persona
}

// argumentos arma el comando. La app pide acciones, no argumentos: solo existen estas.
func (s *Servidor) argumentos(p *proyecto.Proyecto, x pedido) ([]string, error) {
	mal := func(m string) ([]string, error) { return nil, errEstado{errors.New(m), http.StatusBadRequest} }
	desc := strings.TrimSpace(x.Descripcion)
	switch x.Accion {
	case "nueva-migracion", "nuevo-repetible", "nuevo-seed":
		if desc == "" {
			return mal("escribe una descripción")
		}
		extra := map[string][]string{"nuevo-repetible": {"--repetible"}, "nuevo-seed": {"--seed"}}[x.Accion]
		return append(append([]string{"new"}, extra...), "--", desc), nil
	case "agregar-entorno":
		if x.Entorno == "" || strings.TrimSpace(x.URL) == "" {
			return mal("escribe el nombre y la cadena de conexión")
		}
		tipo := "--personal"
		if x.Compartido {
			tipo = "--compartido"
		}
		return []string{"env", "add", tipo, "--", x.Entorno, strings.TrimSpace(x.URL)}, nil
	case "push":
		return []string{"push"}, nil
	case "login":
		if x.Servidor == "" || x.Email == "" || x.Clave == "" {
			return mal("escribe el servidor, tu email y tu contraseña")
		}
		return []string{"login", "--servidor=" + x.Servidor, "--email=" + x.Email}, nil
	case "logout":
		return []string{"logout"}, nil
	case "link":
		if x.Servidor == "" || x.Repo <= 0 {
			return mal("elige el proyecto del servidor")
		}
		return []string{"link", "--servidor=" + x.Servidor, "--repo=" + strconv.FormatInt(x.Repo, 10)}, nil
	case "sandbox-probar", "sandbox-aceptar":
		args := []string{"sandbox", strings.TrimPrefix(x.Accion, "sandbox-")}
		if x.Opcion {
			args = append(args, "--permitir-riesgo")
		}
		return args, nil
	case "sandbox-descartar":
		if x.Opcion {
			return []string{"sandbox", "descartar", "--borrar-migraciones"}, nil
		}
		return []string{"sandbox", "descartar"}, nil
	case "pull":
		return []string{"pull"}, nil
	}

	// Las demás son sobre un entorno que ya existe.
	es, err := p.Entornos()
	if err != nil {
		return nil, err
	}
	e, ok := es[x.Entorno]
	if !ok {
		return nil, errEstado{errors.New("el entorno " + x.Entorno + " no existe"), http.StatusNotFound}
	}
	env := "--env=" + x.Entorno
	// En una base compartida, la persona escribe el nombre del entorno para confirmar.
	confirmar := func(args ...string) ([]string, error) {
		if s.op.EsPersonal(x.Entorno, e) {
			return args, nil
		}
		if x.Confirmado != x.Entorno {
			return nil, errEstado{errors.New("confirma el cambio en " + x.Entorno + " escribiendo su nombre"), http.StatusPreconditionRequired}
		}
		if s.op.EsProduccion(x.Entorno) {
			args = append(args, "--si")
		}
		return args, nil
	}
	switch x.Accion {
	case "simular":
		return []string{"up", env, "--dry-run"}, nil
	case "up":
		return confirmar("up", env)
	case "down":
		return confirmar("down", env, "--pasos=1")
	case "aceptar-drift":
		return confirmar("drift", env, "--aceptar")
	case "sandbox-crear":
		if x.Opcion {
			return []string{"sandbox", "crear", env, "--seeds"}, nil
		}
		return []string{"sandbox", "crear", env}, nil
	case "adoptar":
		return []string{"adoptar", env}, nil
	case "seed":
		return []string{"seed", env}, nil
	case "verificar":
		return []string{"verificar", env}, nil
	case "probar-entorno":
		return []string{"env", "probar", x.Entorno}, nil
	case "commit":
		if desc == "" {
			return mal("escribe qué cambiaste")
		}
		args := []string{"commit", env}
		for _, r := range x.Renombres {
			args = append(args, "--renombrar="+r)
		}
		return append(args, "--", desc), nil
	}
	return mal("acción desconocida: " + x.Accion)
}

// comando corre la acción y va mandando su salida: una línea JSON {"t": texto} por pedazo y
// al final {"codigo": n}. Si la ventana se cierra, el comando termina de todos modos: cortar
// una migración a la mitad es peor.
func (s *Servidor) comando(w http.ResponseWriter, r *http.Request, p *proyecto.Proyecto) error {
	var x pedido
	if err := leer(w, r, &x); err != nil {
		return err
	}
	args, err := s.argumentos(p, x)
	if err != nil {
		return err
	}
	s.mu.Lock()
	uso := s.ocupados[p.Raiz]
	if uso == nil {
		uso = &sync.Mutex{}
		s.ocupados[p.Raiz] = uso
	}
	s.mu.Unlock()
	if !uso.TryLock() {
		return errEstado{errors.New("hay otro comando corriendo en este proyecto: espera a que termine"), http.StatusConflict}
	}
	defer uso.Unlock()
	s.corren.Add(1)
	defer s.corren.Done()

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	sal := &salida{enc: json.NewEncoder(w), rc: http.NewResponseController(w)}
	c := s.marga(p.Raiz, args...)
	c.Stdout, c.Stderr = sal, sal
	if x.Accion == "login" {
		c.Env = append(c.Env, "MARGA_PASSWORD="+x.Clave)
	}
	codigo := 0
	if err := c.Run(); err != nil {
		codigo = 1
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			_, _ = sal.Write([]byte("Error: " + err.Error() + "\n"))
		}
	}
	sal.enviar(map[string]int{"codigo": codigo})
	return nil
}

type salida struct {
	enc  *json.Encoder
	rc   *http.ResponseController
	cola []byte // un carácter UTF-8 que quedó cortado entre dos pedazos
}

func (s *salida) enviar(v any) {
	_ = s.enc.Encode(v) // si la ventana se cerró, el comando sigue
	_ = s.rc.Flush()
}

func (s *salida) Write(b []byte) (int, error) {
	s.cola = append(s.cola, b...)
	corte := len(s.cola)
	for i := 1; i <= 3 && i <= len(s.cola); i++ {
		c := s.cola[len(s.cola)-i]
		if c >= 0xC0 { // empieza un carácter: ¿está completo?
			largo := 2
			if c >= 0xF0 {
				largo = 4
			} else if c >= 0xE0 {
				largo = 3
			}
			if largo > i {
				corte = len(s.cola) - i
			}
			break
		}
		if c < 0x80 {
			break
		}
	}
	if corte > 0 {
		s.enviar(map[string]string{"t": string(s.cola[:corte])})
		s.cola = append([]byte{}, s.cola[corte:]...)
	}
	return len(b), nil
}
