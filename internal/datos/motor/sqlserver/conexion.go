package sqlserver

// Cadenas de conexión y bases temporales.
//
// Marga acepta las formas que entiende el driver de Microsoft:
//
//	sqlserver://usuario:clave@localhost:1433?database=tienda             (URL)
//	sqlserver://usuario:clave@localhost/SQLEXPRESS?database=tienda       (URL con instancia)
//	server=localhost,1433;user id=sa;password=clave;database=tienda      (ADO, como en .NET)
//	odbc:server=localhost;user id=sa;password={cl;ave};database=tienda   (ODBC)
//
// Ojo: en la URL, la ruta (/SQLEXPRESS) es la instancia, no la base; la base va
// en ?database=.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Claves que en ADO/ODBC significan "servidor" y "base".
var (
	clavesServidor = map[string]bool{"server": true, "data source": true, "address": true, "addr": true, "network address": true}
	clavesBase     = map[string]bool{"database": true, "initial catalog": true}
)

// EsCadena indica si la cadena parece de SQL Server: URL sqlserver://, odbc:… o
// una cadena ADO con server= / data source=.
func EsCadena(cadena string) bool {
	l := strings.ToLower(strings.TrimSpace(cadena))
	if strings.HasPrefix(l, "sqlserver://") || strings.HasPrefix(l, "odbc:") {
		return true
	}
	if !strings.Contains(l, ";") && !strings.Contains(l, "=") {
		return false
	}
	for _, p := range partes(l) {
		k, _, _ := strings.Cut(p, "=")
		if clavesServidor[strings.TrimSpace(k)] {
			return true
		}
	}
	return false
}

// partes separa "a=1;b=2" respetando valores entre comillas o llaves ({x;y}).
func partes(s string) []string {
	var out []string
	var b strings.Builder
	cierre := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case cierre != 0:
			if c == cierre {
				if i+1 < len(s) && s[i+1] == cierre { // "" o }} dentro del valor
					b.WriteByte(c)
					i++
				} else {
					cierre = 0
				}
			}
		case c == '"':
			cierre = '"'
		case c == '{':
			cierre = '}'
		case c == ';':
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	if strings.TrimSpace(b.String()) != "" {
		out = append(out, b.String())
	}
	return out
}

// valorSinComillas: "x" → x, {x} → x.
func valorSinComillas(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '{' && v[len(v)-1] == '}') {
		q := string(v[len(v)-1])
		return strings.ReplaceAll(v[1:len(v)-1], q+q, q)
	}
	return v
}

// BaseDeCadena devuelve el nombre de la base de una cadena de SQL Server.
func BaseDeCadena(cadena string) (string, error) {
	cadena = strings.TrimSpace(cadena)
	l := strings.ToLower(cadena)
	if strings.HasPrefix(l, "sqlserver://") {
		u, err := url.Parse(cadena)
		if err != nil {
			return "", errors.New("la URL de SQL Server no es válida")
		}
		for k, v := range u.Query() {
			if clavesBase[strings.ToLower(k)] && len(v) > 0 && v[0] != "" {
				return v[0], nil
			}
		}
		pista := ""
		if strings.Trim(u.Path, "/") != "" {
			pista = fmt.Sprintf(" (en sqlserver:// la ruta /%s es la instancia, no la base)", strings.Trim(u.Path, "/"))
		}
		return "", fmt.Errorf("la cadena de conexión no dice qué base usar: agrega ?database=<base>%s", pista)
	}
	resto := cadena
	if strings.HasPrefix(l, "odbc:") {
		resto = cadena[len("odbc:"):]
	}
	for _, p := range partes(resto) {
		k, v, _ := strings.Cut(p, "=")
		if clavesBase[strings.ToLower(strings.TrimSpace(k))] {
			if b := valorSinComillas(v); b != "" {
				return b, nil
			}
		}
	}
	return "", errors.New("la cadena de conexión no dice qué base usar: agrega database=<base>")
}

// Conexion devuelve la cadena para el driver. go-mssqldb ya entiende las tres
// formas; Marga solo comprueba que diga qué base usar (si no, todo caería en la
// base por defecto del usuario, casi siempre master).
func (Motor) Conexion(cadena string) (string, error) {
	if _, err := BaseDeCadena(cadena); err != nil {
		return "", err
	}
	return strings.TrimSpace(cadena), nil
}

// ConBase devuelve la misma conexión apuntando a otra base, conservando la forma
// (URL, ADO u ODBC) que tenía la cadena original.
func ConBase(cadena, base string) (string, error) {
	cadena = strings.TrimSpace(cadena)
	l := strings.ToLower(cadena)
	if strings.HasPrefix(l, "sqlserver://") {
		u, err := url.Parse(cadena)
		if err != nil {
			return "", errors.New("la URL de SQL Server no es válida")
		}
		q := u.Query()
		for k := range q {
			if clavesBase[strings.ToLower(k)] {
				q.Del(k)
			}
		}
		q.Set("database", base)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	prefijo := ""
	resto := cadena
	if strings.HasPrefix(l, "odbc:") {
		prefijo, resto = cadena[:5], cadena[5:]
	}
	var out []string
	for _, p := range partes(resto) {
		k, _, _ := strings.Cut(p, "=")
		if clavesBase[strings.ToLower(strings.TrimSpace(k))] || strings.TrimSpace(p) == "" {
			continue
		}
		out = append(out, strings.TrimSpace(p))
	}
	valor := base
	if strings.ContainsAny(base, ";\"{}= ") {
		if prefijo != "" {
			valor = "{" + strings.ReplaceAll(base, "}", "}}") + "}"
		} else {
			valor = `"` + strings.ReplaceAll(base, `"`, `""`) + `"`
		}
	}
	out = append(out, "database="+valor)
	return prefijo + strings.Join(out, ";"), nil
}

// BaseTemporal crea una base vacía en el mismo servidor (para marga verificar y
// marga adoptar). fin(true) la borra.
func (Motor) BaseTemporal(ctx context.Context, cadena, prefijo string) (string, string, func(bool) error, error) {
	maestra, err := ConBase(cadena, "master")
	if err != nil {
		return "", "", nil, err
	}
	admin, err := sql.Open("sqlserver", maestra)
	if err != nil {
		return "", "", nil, err
	}
	admin.SetMaxOpenConns(1)
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := admin.PingContext(pctx); err != nil {
		admin.Close()
		return "", "", nil, fmt.Errorf("no se pudo conectar al servidor de SQL Server: %w", err)
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	nombre := prefijo + hex.EncodeToString(b)
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+citar(nombre)); err != nil {
		admin.Close()
		return "", "", nil, fmt.Errorf("no se pudo crear la base temporal %s: %w (el usuario necesita permiso para crear bases: el rol dbcreator o GRANT CREATE ANY DATABASE)", nombre, err)
	}
	u, err := ConBase(cadena, nombre)
	if err != nil {
		_ = borrarBase(admin, nombre)
		admin.Close()
		return "", "", nil, err
	}
	fin := func(borrar bool) error {
		defer admin.Close()
		if !borrar {
			return nil
		}
		// Solo bases que esta misma llamada creó (llevan el prefijo y el sufijo al azar).
		return borrarBase(admin, nombre)
	}
	return nombre, u, fin, nil
}

// borrarBase saca primero las conexiones que queden abiertas (si no, DROP DATABASE
// falla). Azure SQL no tiene SINGLE_USER: ahí ese paso falla y se intenta igual.
func borrarBase(admin *sql.DB, nombre string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, _ = admin.ExecContext(ctx, "ALTER DATABASE "+citar(nombre)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
	_, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+citar(nombre))
	return err
}
