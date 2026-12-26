package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// abrirMantenimiento abre una conexión al servidor sin usar ninguna base.
func abrirMantenimiento(ctx context.Context, cadena string) (*sql.DB, error) {
	cfg, err := config(cadena)
	if err != nil {
		return nil, err
	}
	cfg.DBName = ""
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("no se pudo conectar al servidor de MySQL: %w", err)
	}
	return db, nil
}

// BorrarBase borra una base temporal de Marga (su nombre empieza con "marga_").
func (Motor) BorrarBase(ctx context.Context, cadena, nombre string) error {
	if !strings.HasPrefix(nombre, "marga_") {
		return fmt.Errorf("%s no es una base temporal de Marga: no se borra", nombre)
	}
	db, err := abrirMantenimiento(ctx, cadena)
	if err != nil {
		return err
	}
	defer db.Close()
	olvidarPermisos(ctx, db, nombre)
	_, err = db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+citar(nombre))
	return err
}

// ListarBases devuelve las bases del servidor que empiezan con `prefijo`.
func (Motor) ListarBases(ctx context.Context, cadena, prefijo string) ([]string, error) {
	db, err := abrirMantenimiento(ctx, cadena)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		if strings.HasPrefix(n, prefijo) {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}
