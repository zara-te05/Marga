package sqlserver

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zara-te05/Marga/internal/datos/ramabd"
)

// Una base por rama en SQL Server: BACKUP … COPY_ONLY de la original y RESTORE con otro
// nombre. Es una copia exacta, la hace el servidor y nadie tiene que desconectarse.
// (COPY_ONLY no altera la cadena de respaldos de la base.) Azure SQL Database no tiene
// BACKUP: ahí se usa --vacia.

func (Motor) BaseDeCadena(cadena string) (string, error) { return BaseDeCadena(cadena) }

func (Motor) ConBase(cadena, base string) (string, error) { return ConBase(cadena, base) }

// propiedadRama es la marca de Marga: una propiedad extendida de la base.
const propiedadRama = "marga_rama"

type servidor struct{ db *sql.DB }

func (Motor) Servidor(ctx context.Context, cadena string) (ramabd.Servidor, error) {
	db, err := abrirMantenimiento(ctx, cadena)
	if err != nil {
		return nil, err
	}
	return &servidor{db: db}, nil
}

func (s *servidor) Close() error { return s.db.Close() }

func (s *servidor) Existe(ctx context.Context, base string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.databases WHERE name = @p1`, base).Scan(&n)
	return n > 0, err
}

func (s *servidor) Marca(ctx context.Context, base string) (string, error) {
	if ok, err := s.Existe(ctx, base); err != nil || !ok {
		return "", err
	}
	var rama sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT CONVERT(nvarchar(max), value) FROM `+corchetes(base)+`.sys.extended_properties
		WHERE class = 0 AND name = @p1`, propiedadRama).Scan(&rama)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return rama.String, err
}

func (s *servidor) Tamano(ctx context.Context, base string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CAST(size AS bigint)), 0) * 8192 FROM sys.master_files WHERE database_id = DB_ID(@p1)`, base).Scan(&n)
	return n, err
}

func (s *servidor) CrearVacia(ctx context.Context, destino, rama string) error {
	if _, err := s.db.ExecContext(ctx, "CREATE DATABASE "+corchetes(destino)); err != nil {
		return fmt.Errorf("no se pudo crear %s: %w (el usuario necesita permiso para crear bases: el rol dbcreator)", destino, err)
	}
	return s.marcar(ctx, destino, rama)
}

func (s *servidor) marcar(ctx context.Context, base, rama string) error {
	b := corchetes(base)
	// La copia de una base de rama ya trae la marca de su original.
	_, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		IF EXISTS (SELECT 1 FROM %s.sys.extended_properties WHERE class = 0 AND name = N'%s')
			EXEC %s.sys.sp_updateextendedproperty @name = N'%s', @value = %s;
		ELSE
			EXEC %s.sys.sp_addextendedproperty @name = N'%s', @value = %s;`,
		b, propiedadRama, b, propiedadRama, texto(rama), b, propiedadRama, texto(rama)))
	if err != nil {
		// Sin marca Marga no podría borrarla después: mejor no dejarla a medias.
		_ = borrarBase(s.db, base)
		return fmt.Errorf("no se pudo marcar %s como base de rama: %w", base, err)
	}
	return nil
}

func (s *servidor) Copiar(ctx context.Context, origen, destino, rama string) error {
	var edicion int
	if err := s.db.QueryRowContext(ctx, `SELECT CONVERT(int, SERVERPROPERTY('EngineEdition'))`).Scan(&edicion); err != nil {
		return err
	}
	if edicion == 5 {
		return fmt.Errorf("Azure SQL Database no permite copiar %s con BACKUP: crea la base vacía con las migraciones de la rama (marga up --vacia)", origen)
	}
	type archivo struct {
		id           int
		logico, tipo string
	}
	var archivos []archivo
	err := consultar(ctx, s.db, `SELECT file_id, name, type_desc FROM sys.master_files WHERE database_id = DB_ID(@p1) ORDER BY file_id`,
		func(r *sql.Rows) error {
			var a archivo
			err := r.Scan(&a.id, &a.logico, &a.tipo)
			archivos = append(archivos, a)
			return err
		}, origen)
	if err != nil {
		return err
	}
	var datos, registro string
	if err := s.db.QueryRowContext(ctx, `SELECT CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultDataPath')), CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultLogPath'))`).
		Scan(&datos, &registro); err != nil {
		return fmt.Errorf("no se pudo saber dónde guarda SQL Server sus archivos: %w", err)
	}
	// Un nombre sin ruta cae en la carpeta de respaldos del servidor. Es uno por base de
	// destino y WITH INIT lo sobrescribe: no se acumulan.
	respaldo := texto(destino + ".marga.bak")
	if _, err := s.db.ExecContext(ctx, "BACKUP DATABASE "+corchetes(origen)+" TO DISK = "+respaldo+" WITH COPY_ONLY, INIT, FORMAT, CHECKSUM"); err != nil {
		return fmt.Errorf("no se pudo copiar %s: %w (el usuario necesita permiso BACKUP DATABASE en esa base, por ejemplo el rol db_backupoperator)", origen, err)
	}
	defer s.borrarRespaldo(destino + ".marga.bak")
	var mover []string
	for _, a := range archivos {
		carpeta, ext := datos, ".ndf"
		switch {
		case a.tipo == "LOG":
			carpeta, ext = registro, ".ldf"
		case a.id == 1:
			ext = ".mdf"
		}
		mover = append(mover, fmt.Sprintf("MOVE %s TO %s", texto(a.logico), texto(fmt.Sprintf("%s%s_%d%s", carpeta, destino, a.id, ext))))
	}
	if _, err := s.db.ExecContext(ctx, "RESTORE DATABASE "+corchetes(destino)+" FROM DISK = "+respaldo+" WITH RECOVERY, "+strings.Join(mover, ", ")); err != nil {
		_ = borrarBase(s.db, destino)
		return fmt.Errorf("no se pudo restaurar la copia %s: %w (el usuario necesita el rol dbcreator)", destino, err)
	}
	return s.marcar(ctx, destino, rama)
}

// borrarRespaldo quita el archivo del respaldo. sys.xp_delete_files existe desde SQL Server
// 2019 y pide sysadmin; si no se puede, el archivo se queda y la próxima copia lo sobrescribe.
func (s *servidor) borrarRespaldo(nombre string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var carpeta sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultBackupPath'))`).Scan(&carpeta); err != nil || carpeta.String == "" {
		return
	}
	sep := `\`
	if strings.HasPrefix(carpeta.String, "/") {
		sep = "/"
	}
	_, _ = s.db.ExecContext(ctx, "EXEC master.sys.xp_delete_files "+texto(strings.TrimRight(carpeta.String, sep)+sep+nombre))
}

// corchetes cita siempre (nombres de base: pueden traer cualquier carácter).
func corchetes(n string) string { return "[" + strings.ReplaceAll(n, "]", "]]") + "]" }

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
	if err := borrarBase(s.db, base); err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", base, err)
	}
	return nil
}

// conectados: quién usa la base (sin VIEW SERVER STATE, solo se ven las sesiones propias).
func (s *servidor) conectados(ctx context.Context, base string) ([]ramabd.Conexion, error) {
	leer := func() ([]ramabd.Conexion, error) {
		var out []ramabd.Conexion
		err := consultar(ctx, s.db, `
			SELECT session_id, login_name, COALESCE(program_name, N''), COALESCE(host_name, N'')
			FROM sys.dm_exec_sessions
			WHERE database_id = DB_ID(@p1) AND session_id <> @@SPID AND is_user_process = 1`,
			func(r *sql.Rows) error {
				var c ramabd.Conexion
				err := r.Scan(&c.PID, &c.Usuario, &c.Aplicacion, &c.Cliente)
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
