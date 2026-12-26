package mysql

// Cadenas de conexión y bases temporales.
//
// Marga acepta las dos formas en que se suele escribir una conexión a MySQL:
//
//	mysql://usuario:clave@localhost:3306/tienda              (URL, como las de PostgreSQL)
//	usuario:clave@tcp(localhost:3306)/tienda?parseTime=true  (DSN del driver de Go)

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
)

// EsCadena indica si la cadena parece de MySQL (URL mysql:// o DSN con @tcp( / @unix( ).
func EsCadena(cadena string) bool {
	l := strings.ToLower(strings.TrimSpace(cadena))
	return strings.HasPrefix(l, "mysql://") || strings.HasPrefix(l, "mariadb://") ||
		strings.Contains(l, "@tcp(") || strings.Contains(l, "@unix(")
}

// config interpreta la cadena (URL o DSN) sin agregar nada.
func config(cadena string) (*driver.Config, error) {
	cadena = strings.TrimSpace(cadena)
	l := strings.ToLower(cadena)
	if !strings.HasPrefix(l, "mysql://") && !strings.HasPrefix(l, "mariadb://") {
		return driver.ParseDSN(cadena)
	}
	u, err := url.Parse(cadena)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if host == "" {
		host = "localhost"
	}
	if u.Port() == "" {
		host = net.JoinHostPort(strings.Trim(host, "[]"), "3306")
	}
	// Los parámetros (?tls=true&charset=…) los interpreta el propio driver.
	dsn := "@tcp(" + host + ")/" + strings.TrimPrefix(u.Path, "/")
	if u.RawQuery != "" {
		dsn += "?" + u.RawQuery
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Passwd, _ = u.User.Password()
	}
	return cfg, nil
}

// Conexion devuelve el DSN para el driver con lo que Marga necesita:
//   - multiStatements: un archivo de migración trae varias sentencias.
//   - parseTime y UTC: las fechas de marga_history se leen como time.Time.
//   - clientFoundRows: un UPDATE cuenta las filas encontradas aunque no cambien.
func (Motor) Conexion(cadena string) (string, error) {
	cfg, err := config(cadena)
	if err != nil {
		return "", err
	}
	if cfg.DBName == "" {
		return "", errors.New("la cadena de conexión no dice qué base usar (falta /<base>)")
	}
	cfg.MultiStatements = true
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.ClientFoundRows = true
	return cfg.FormatDSN(), nil
}

// BaseDeCadena devuelve el nombre de la base de una cadena de MySQL.
func BaseDeCadena(cadena string) (string, error) {
	cfg, err := config(cadena)
	if err != nil {
		return "", err
	}
	if cfg.DBName == "" {
		return "", errors.New("la cadena de conexión no dice qué base usar (falta /<base>)")
	}
	return cfg.DBName, nil
}

// ConBase devuelve la misma conexión apuntando a otra base, conservando la forma
// (URL o DSN) que tenía la cadena original.
func ConBase(cadena, base string) (string, error) {
	l := strings.ToLower(strings.TrimSpace(cadena))
	if strings.HasPrefix(l, "mysql://") || strings.HasPrefix(l, "mariadb://") {
		u, err := url.Parse(strings.TrimSpace(cadena))
		if err != nil {
			return "", err
		}
		u.Path, u.RawPath = "/"+base, ""
		return u.String(), nil
	}
	cfg, err := config(cadena)
	if err != nil {
		return "", err
	}
	cfg.DBName = base
	return cfg.FormatDSN(), nil
}

// BaseTemporal crea una base vacía en el mismo servidor (para marga verificar y
// marga adoptar). fin(true) la borra.
func (m Motor) BaseTemporal(ctx context.Context, cadena, prefijo string) (string, string, func(bool) error, error) {
	cfg, err := config(cadena)
	if err != nil {
		return "", "", nil, err
	}
	cfg.DBName = "" // la conexión de mantenimiento no usa ninguna base
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return "", "", nil, err
	}
	admin.SetMaxOpenConns(1)
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := admin.PingContext(pctx); err != nil {
		admin.Close()
		return "", "", nil, fmt.Errorf("no se pudo conectar al servidor de MySQL: %w", err)
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	nombre := prefijo + hex.EncodeToString(b)
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+citar(nombre)); err != nil {
		admin.Close()
		return "", "", nil, fmt.Errorf("no se pudo crear la base temporal %s: %w (el usuario necesita permiso para crear bases: GRANT CREATE, DROP ON *.* TO <usuario>)", nombre, err)
	}
	u, err := ConBase(cadena, nombre)
	if err != nil {
		_, _ = admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+citar(nombre))
		admin.Close()
		return "", "", nil, err
	}
	fin := func(borrar bool) error {
		defer admin.Close()
		if !borrar {
			return nil
		}
		// Solo bases que esta misma llamada creó (llevan el prefijo y el sufijo al azar).
		olvidarPermisos(context.Background(), admin, nombre)
		_, err := admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+citar(nombre))
		return err
	}
	return nombre, u, fin, nil
}
