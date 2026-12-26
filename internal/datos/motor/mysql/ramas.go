package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zara-te05/Marga/internal/datos/ramabd"
	"github.com/zara-te05/Marga/internal/modelos/esquema"
)

// Una base por rama en MySQL. MySQL no copia bases (no hay TEMPLATE), así que se crea
// una vacía y se copia tabla por tabla con INSERT … SELECT dentro del servidor: los datos
// no pasan por la CLI y nadie tiene que desconectarse. Los eventos programados no se
// copian: correrían dos veces.

func (Motor) BaseDeCadena(cadena string) (string, error) { return BaseDeCadena(cadena) }

func (Motor) ConBase(cadena, base string) (string, error) { return ConBase(cadena, base) }

// tablaRama guarda la marca de Marga: MySQL no tiene comentarios por base.
const tablaRama = "marga_rama"

type servidor struct {
	db     *sql.DB
	cadena string
}

func (Motor) Servidor(ctx context.Context, cadena string) (ramabd.Servidor, error) {
	db, err := abrirMantenimiento(ctx, cadena)
	if err != nil {
		return nil, err
	}
	return &servidor{db: db, cadena: cadena}, nil
}

func (s *servidor) Close() error { return s.db.Close() }

func (s *servidor) Existe(ctx context.Context, base string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`, base).Scan(&n)
	return n > 0, err
}

func (s *servidor) Marca(ctx context.Context, base string) (string, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, base, tablaRama).Scan(&n)
	if err != nil || n == 0 {
		return "", err
	}
	var rama string
	err = s.db.QueryRowContext(ctx, `SELECT rama FROM `+citar(base)+`.`+tablaRama+` LIMIT 1`).Scan(&rama)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return rama, err
}

func (s *servidor) Tamano(ctx context.Context, base string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `
		SELECT CAST(COALESCE(SUM(DATA_LENGTH + INDEX_LENGTH), 0) AS SIGNED)
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`, base).Scan(&n)
	return n, err
}

func (s *servidor) CrearVacia(ctx context.Context, destino, rama string) error {
	// Mismo charset que tendría una base nueva; Copiar lo cambia al de la original.
	return s.crear(ctx, destino, rama, "")
}

func (s *servidor) crear(ctx context.Context, destino, rama, opciones string) error {
	if _, err := s.db.ExecContext(ctx, "CREATE DATABASE "+citar(destino)+opciones); err != nil {
		return fmt.Errorf("no se pudo crear %s: %w (el usuario necesita permiso para crear bases: GRANT CREATE, DROP ON *.* TO <usuario>)", destino, err)
	}
	_, err := s.db.ExecContext(ctx, "CREATE TABLE "+citar(destino)+"."+tablaRama+" (rama VARCHAR(255) CHARACTER SET utf8mb4 NOT NULL, creada_en DATETIME NOT NULL)")
	if err == nil {
		_, err = s.db.ExecContext(ctx, "INSERT INTO "+citar(destino)+"."+tablaRama+" VALUES (?, UTC_TIMESTAMP())", rama)
	}
	if err != nil {
		// Sin marca Marga no podría borrarla después: mejor no dejarla a medias.
		s.tirar(destino)
		return fmt.Errorf("no se pudo marcar %s como base de rama: %w", destino, err)
	}
	return nil
}

func (s *servidor) tirar(base string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	olvidarPermisos(ctx, s.db, base)
	_, _ = s.db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+citar(base))
}

func (s *servidor) Copiar(ctx context.Context, origen, destino, rama string) (err error) {
	var charset, orden string
	if err := s.db.QueryRowContext(ctx, `SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`, origen).
		Scan(&charset, &orden); err != nil {
		return fmt.Errorf("no se pudo leer la base %s: %w", origen, err)
	}
	if err := s.crear(ctx, destino, rama, " CHARACTER SET "+charset+" COLLATE "+orden); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			s.tirar(destino)
			err = fmt.Errorf("no se pudo copiar %s en %s: %w", origen, destino, err)
		}
	}()
	return s.copiar(ctx, origen, destino)
}

func (s *servidor) copiar(ctx context.Context, origen, destino string) error {
	abrir := func(base string) (*sql.Conn, func(), error) {
		u, err := ConBase(s.cadena, base)
		if err != nil {
			return nil, nil, err
		}
		if u, err = (Motor{}).Conexion(u); err != nil {
			return nil, nil, err
		}
		db, err := sql.Open("mysql", u)
		if err != nil {
			return nil, nil, err
		}
		c, err := db.Conn(ctx)
		if err != nil {
			db.Close()
			return nil, nil, err
		}
		return c, func() { c.Close(); db.Close() }, nil
	}
	de, cerrarDe, err := abrir(origen)
	if err != nil {
		return err
	}
	defer cerrarDe()
	a, cerrarA, err := abrir(destino)
	if err != nil {
		return err
	}
	defer cerrarA()

	// Las tablas, con SHOW CREATE TABLE: conserva charset, particiones y AUTO_INCREMENT.
	var tablas []string
	err = consultar(ctx, de, `SELECT TABLE_NAME FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE' AND TABLE_NAME <> '`+tablaRama+`' ORDER BY TABLE_NAME`,
		func(r *sql.Rows) error {
			var t string
			err := r.Scan(&t)
			tablas = append(tablas, t)
			return err
		})
	if err != nil {
		return err
	}
	// Sin sql_mode estricto se aceptan fechas 0000-00-00 y un 0 en una columna AUTO_INCREMENT
	// (que ya estaban en la original); sin revisar llaves, el orden de las tablas no importa.
	var modo string
	if err := a.QueryRowContext(ctx, `SELECT @@SESSION.sql_mode`).Scan(&modo); err != nil {
		return err
	}
	if _, err := a.ExecContext(ctx, `SET SESSION foreign_key_checks = 0, unique_checks = 0, sql_mode = 'NO_AUTO_VALUE_ON_ZERO'`); err != nil {
		return err
	}
	for _, t := range tablas {
		var nombre, ddl string
		if err := de.QueryRowContext(ctx, "SHOW CREATE TABLE "+comillas(t)).Scan(&nombre, &ddl); err != nil {
			return err
		}
		if _, err := a.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("tabla %s: %w", t, err)
		}
	}
	for _, t := range tablas {
		var cols []string // las generadas las calcula MySQL
		err := consultar(ctx, de, `SELECT COLUMN_NAME FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COALESCE(GENERATION_EXPRESSION, '') = '' ORDER BY ORDINAL_POSITION`,
			func(r *sql.Rows) error {
				var c string
				err := r.Scan(&c)
				cols = append(cols, comillas(c))
				return err
			}, t)
		if err != nil {
			return err
		}
		l := strings.Join(cols, ", ")
		if _, err := a.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s.%s", comillas(t), l, l, comillas(origen), comillas(t))); err != nil {
			return fmt.Errorf("datos de %s: %w", t, err)
		}
	}
	if _, err := a.ExecContext(ctx, `SET SESSION foreign_key_checks = 1, unique_checks = 1, sql_mode = ?`, modo); err != nil {
		return err
	}

	// Rutinas, vistas (en orden) y triggers: después de los datos, para que no se disparen.
	e, err := Leer(ctx, de)
	if err != nil {
		return err
	}
	resto := esquema.Esquema{Version: e.Version, Motor: e.Motor, Funciones: e.Funciones, Vistas: e.Vistas, Triggers: e.Triggers}
	if err := (Motor{}).Ejecutar(ctx, a, Generar(esquema.Esquema{}, resto).Up); err != nil {
		return err
	}
	for _, t := range e.Tablas {
		for _, g := range cambiarPermisos(t.Nombre, nil, t.Permisos) {
			if _, err := a.ExecContext(ctx, g); err != nil {
				return fmt.Errorf("permisos de %s: %w", t.Nombre, err)
			}
		}
	}
	return nil
}

// comillas cita siempre (los nombres vienen del catálogo, no de una persona).
func comillas(n string) string { return "`" + strings.ReplaceAll(n, "`", "``") + "`" }

func (s *servidor) Borrar(ctx context.Context, base, protegida string, forzar bool) error {
	ok, err := ramabd.PuedeBorrar(ctx, s, base, protegida)
	if err != nil || !ok {
		return err
	}
	if !forzar {
		cs, err := s.conectados(ctx, base)
		if err != nil {
			return err
		}
		if len(cs) > 0 {
			return &ramabd.ErrOcupada{Base: base, Conexiones: cs}
		}
	}
	olvidarPermisos(ctx, s.db, base)
	if _, err := s.db.ExecContext(ctx, "DROP DATABASE "+citar(base)); err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", base, err)
	}
	return nil
}

// conectados: quién tiene seleccionada la base (sin el permiso PROCESS, solo se ven las propias).
func (s *servidor) conectados(ctx context.Context, base string) ([]ramabd.Conexion, error) {
	leer := func() ([]ramabd.Conexion, error) {
		var out []ramabd.Conexion
		err := consultar(ctx, s.db, `SELECT ID, USER, HOST FROM information_schema.PROCESSLIST WHERE DB = ? AND ID <> CONNECTION_ID()`,
			func(r *sql.Rows) error {
				var c ramabd.Conexion
				err := r.Scan(&c.PID, &c.Usuario, &c.Cliente)
				out = append(out, c)
				return err
			}, base)
		return out, err
	}
	// La conexión que la propia CLI acaba de cerrar tarda un momento en desaparecer.
	for limite := time.Now().Add(1500 * time.Millisecond); ; time.Sleep(100 * time.Millisecond) {
		cs, err := leer()
		if err != nil || len(cs) == 0 || time.Now().After(limite) {
			return cs, err
		}
	}
}
