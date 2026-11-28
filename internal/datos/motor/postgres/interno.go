package postgres

// Lo que el migrador necesita de PostgreSQL además del esquema: sus tablas de
// registro, cómo ejecutar un script, cómo explicar un error y bases temporales.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"github.com/zara-te05/Marga/internal/datos/ramabd"
)

// Ejecutor: una base, una conexión o una transacción.
type Ejecutor = interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

const ddlHistorial = `
CREATE TABLE IF NOT EXISTS marga_history (
    version      VARCHAR(32) PRIMARY KEY,
    nombre       TEXT        NOT NULL,
    checksum     CHAR(64)    NOT NULL,
    aplicada_en  TIMESTAMPTZ NOT NULL DEFAULT now(),
    duracion_ms  INTEGER     NOT NULL,
    aplicada_por TEXT        NOT NULL
)`

// marga_esquema guarda el esquema tal como lo dejó la última migración de Marga.
// Compararlo con el esquema real revela cambios hechos a mano (drift).
const ddlEsquema = `
CREATE TABLE IF NOT EXISTS marga_esquema (
    id             INTEGER     PRIMARY KEY CHECK (id = 1),
    esquema        JSONB       NOT NULL,
    actualizado_en TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// marga_scripts recuerda qué versión (checksum) de cada repetible y seed se aplicó.
const ddlScripts = `
CREATE TABLE IF NOT EXISTS marga_scripts (
    tipo         VARCHAR(16) NOT NULL,
    archivo      TEXT        NOT NULL,
    checksum     CHAR(64)    NOT NULL,
    aplicado_en  TIMESTAMPTZ NOT NULL DEFAULT now(),
    aplicado_por TEXT        NOT NULL,
    PRIMARY KEY (tipo, archivo)
)`

func (Motor) Internas() []string { return []string{ddlHistorial, ddlEsquema, ddlScripts} }

// Conexion: lib/pq entiende directamente las URL y las cadenas "host=… dbname=…".
func (Motor) Conexion(cadena string) (string, error) { return cadena, nil }

// SQL: las consultas del migrador ya están escritas con $1, $2…
func (Motor) SQL(consulta string) string { return consulta }

func (Motor) ExisteTabla(ctx context.Context, q Querier, nombre string) (bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, nombre)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var existe bool
	if rows.Next() {
		if err := rows.Scan(&existe); err != nil {
			return false, err
		}
	}
	return existe, rows.Err()
}

// Ejecutar: sin parámetros, lib/pq usa el protocolo simple y acepta varias sentencias.
func (Motor) Ejecutar(ctx context.Context, q Ejecutor, script string) error {
	_, err := q.ExecContext(ctx, script)
	return err
}

// Explicar convierte un error de PostgreSQL en algo legible, con número de línea.
func (Motor) Explicar(err error, script string) error {
	var pe *pq.Error
	if !errors.As(err, &pe) {
		return err
	}
	msg := pe.Message
	if pos, e := strconv.Atoi(pe.Position); e == nil && pos > 0 && pos <= len(script) {
		linea := strings.Count(script[:pos-1], "\n") + 1
		msg = fmt.Sprintf("línea %d: %s", linea, msg)
	}
	if pe.Detail != "" {
		msg += " (" + pe.Detail + ")"
	}
	if pe.Hint != "" {
		msg += ". Sugerencia: " + pe.Hint
	}
	return errors.New(msg)
}

// BaseTemporal crea una base vacía (con la marca de Marga) en el mismo servidor.
func (Motor) BaseTemporal(ctx context.Context, cadena, prefijo string) (string, string, func(bool) error, error) {
	admin, err := ramabd.AbrirAdmin(ctx, cadena)
	if err != nil {
		return "", "", nil, err
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	nombre := prefijo + hex.EncodeToString(b)
	if err := admin.CrearVacia(ctx, nombre, "("+strings.TrimSuffix(strings.TrimPrefix(prefijo, "marga_"), "_")+")"); err != nil {
		admin.Close()
		return "", "", nil, fmt.Errorf("%w (el usuario necesita permiso CREATEDB: ALTER USER <usuario> CREATEDB;)", err)
	}
	u, err := ramabd.ConBase(cadena, nombre)
	if err != nil {
		_ = admin.Borrar(context.Background(), nombre, "", true)
		admin.Close()
		return "", "", nil, err
	}
	origen, _ := ramabd.BaseDeURL(cadena)
	fin := func(borrar bool) error {
		defer admin.Close()
		if !borrar {
			return nil
		}
		return admin.Borrar(context.Background(), nombre, origen, true)
	}
	return nombre, u, fin, nil
}
