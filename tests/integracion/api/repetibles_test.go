package api_test

import (
	"fmt"
	"testing"

	"github.com/zara-te05/Marga/internal/modelos/checksum"
)

type repetible struct {
	ID             int64
	Archivo        string
	Checksum       string
	SQL            string
	Autor          string
	Aprobaciones   int
	CambiosPedidos int    `json:"cambios_pedidos"`
	NivelRiesgo    string `json:"nivel_riesgo"`
	Riesgo         []struct{ Regla string }
	Revisiones     []struct{ Usuario, Estado string }
	Anterior       *struct{ ID int64 }
	Lineas         []struct{ Tipo, Texto string }
}

func TestRepetibles(t *testing.T) {
	srv, _ := servidor(t)
	ana := registrar(t, srv.URL, "Ana", "ana@ejemplo.com")
	beto := registrar(t, srv.URL, "Beto", "beto@ejemplo.com")
	luz := registrar(t, srv.URL, "Luz", "luz@ejemplo.com")

	var repo, otro struct{ ID int64 }
	ana.pedir("POST", "/api/repos", map[string]any{"nombre": "Tienda", "motor": "postgresql"}, 201, &repo)
	ana.pedir("POST", "/api/repos", map[string]any{"nombre": "Otro", "motor": "postgresql"}, 201, &otro)
	base := fmt.Sprintf("/api/repos/%d", repo.ID)
	ana.pedir("POST", base+"/colaboradores", map[string]string{"email": "beto@ejemplo.com", "permiso": "escritura"}, 201, nil)
	ana.pedir("POST", base+"/colaboradores", map[string]string{"email": "luz@ejemplo.com", "permiso": "lectura"}, 201, nil)
	ana.pedir("POST", base+"/branches", map[string]string{"nombre": "feature/x", "desde": "main"}, 201, nil)

	type archivo map[string]string
	type cambios struct{ Nuevos, Cambiados, Quitados []string }
	enviar := func(c *cliente, rama string, quiero int, as ...archivo) cambios {
		t.Helper()
		var r cambios
		if as == nil {
			as = []archivo{}
		}
		c.pedir("PUT", base+"/repetibles", map[string]any{"rama": rama, "archivos": as}, quiero, &r)
		return r
	}
	listar := func(rama string) []repetible {
		t.Helper()
		var rs []repetible
		luz.pedir("GET", base+"/repetibles?rama="+rama, nil, 200, &rs)
		return rs
	}
	ver := func(id int64) repetible {
		t.Helper()
		var r repetible
		luz.pedir("GET", fmt.Sprintf("%s/repetibles/%d", base, id), nil, 200, &r)
		return r
	}
	revisar := func(c *cliente, id int64, estado, comentario string, quiero int) {
		t.Helper()
		c.pedir("POST", fmt.Sprintf("%s/repetibles/%d/revisiones", base, id), map[string]string{"estado": estado, "comentario": comentario}, quiero, nil)
	}

	v1 := "CREATE OR REPLACE VIEW ventas AS\nSELECT 1 AS total;\n"
	v2 := "CREATE OR REPLACE VIEW ventas AS\nSELECT 2 AS total;\n"
	ventas := func(sql string) archivo { return archivo{"archivo": "vistas/ventas.sql", "sql": sql} }
	iva := archivo{"archivo": "f/iva.sql", "sql": "DROP TABLE vieja;"}

	// --- Envío: solo quien puede escribir, y con datos válidos
	enviar(luz, "main", 403, ventas(v1))
	enviar(ana, "no-existe", 404, ventas(v1))
	enviar(ana, "main", 400, ventas(" \n"))
	enviar(ana, "main", 400, ventas(v1), ventas(v2))
	enviar(ana, "main", 400, archivo{"archivo": "../fuera.sql", "sql": v1})
	if r := enviar(ana, "main", 200, ventas(v1), iva); len(r.Nuevos) != 2 {
		t.Fatalf("primer envío: %+v", r)
	}
	// CRLF es el mismo contenido: no cambia nada.
	if r := enviar(beto, "main", 200, ventas("CREATE OR REPLACE VIEW ventas AS\r\nSELECT 1 AS total;"), iva); len(r.Nuevos)+len(r.Cambiados)+len(r.Quitados) != 0 {
		t.Fatalf("reenvío: %+v", r)
	}
	rs := listar("main")
	if len(rs) != 2 || rs[0].Archivo != "f/iva.sql" || rs[0].NivelRiesgo != "alto" || rs[1].NivelRiesgo != "" || rs[1].Checksum != checksum.SQL(v1) {
		t.Fatalf("lista: %+v", rs)
	}
	if rs[1].Autor != "Ana" {
		t.Fatalf("reenviar no debe cambiar el autor: %+v", rs[1])
	}

	// --- Revisiones: mismas reglas que un commit
	id1 := rs[1].ID
	revisar(ana, id1, "aprobado", "", 403)
	revisar(luz, id1, "aprobado", "", 403)
	revisar(beto, id1, "cambios", "", 400)
	revisar(beto, id1, "cambios", "falta el IVA", 200)
	if r := ver(id1); r.CambiosPedidos != 1 || r.Aprobaciones != 0 || r.Anterior != nil || len(r.Lineas) != 2 {
		t.Fatalf("cambios pedidos: %+v", r)
	}
	revisar(beto, id1, "aprobado", "", 200)
	if r := ver(id1); r.Aprobaciones != 1 || r.CambiosPedidos != 0 || len(r.Revisiones) != 1 {
		t.Fatalf("aprobado: %+v", r)
	}
	// Otro proyecto no puede verlo ni revisarlo con su id.
	ana.pedir("GET", fmt.Sprintf("/api/repos/%d/repetibles/%d", otro.ID, id1), nil, 404, nil)
	ana.pedir("POST", fmt.Sprintf("/api/repos/%d/repetibles/%d/revisiones", otro.ID, id1), map[string]string{"estado": "cambios", "comentario": "x"}, 404, nil)

	// --- Cambiar el archivo pide otra aprobación, y se compara con la versión aprobada
	if r := enviar(ana, "main", 200, ventas(v2)); len(r.Cambiados) != 1 || len(r.Quitados) != 1 {
		t.Fatalf("cambio: %+v", r)
	}
	rs = listar("main")
	if len(rs) != 1 || rs[0].ID == id1 || rs[0].Aprobaciones != 0 {
		t.Fatalf("tras el cambio: %+v", rs)
	}
	r := ver(rs[0].ID)
	if r.Anterior == nil || r.Anterior.ID != id1 || len(r.Lineas) != 3 || r.SQL != v2 {
		t.Fatalf("diff contra la versión aprobada: %+v", r)
	}

	// --- La aprobación es del contenido: vale en otra rama, y al volver a esa versión
	enviar(beto, "feature/x", 200, ventas(v1))
	if rs := listar("feature/x"); len(rs) != 1 || rs[0].ID != id1 || rs[0].Aprobaciones != 1 {
		t.Fatalf("otra rama: %+v", rs)
	}
	var est []repetible
	luz.pedir("POST", base+"/repetibles/estado", map[string]any{"checksums": []string{checksum.SQL(v1), checksum.SQL(v2), "nada"}}, 200, &est)
	if len(est) != 2 || est[0].Aprobaciones+est[1].Aprobaciones != 1 {
		t.Fatalf("estado: %+v", est)
	}

	beto.pedir("DELETE", fmt.Sprintf("%s/repetibles/%d/revisiones", base, id1), nil, 200, nil)
	beto.pedir("DELETE", fmt.Sprintf("%s/repetibles/%d/revisiones", base, id1), nil, 404, nil)
	enviar(ana, "main", 200)
	if rs := listar("main"); len(rs) != 0 {
		t.Fatalf("sin archivos: %+v", rs)
	}
}
