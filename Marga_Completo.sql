-- =====================================================================
--  MARGA · Base de datos del proyecto + casos de prueba
--  PostgreSQL 14 o superior. Ejecutar como superusuario:
--      psql -U postgres -f Marga_Completo.sql
--
--  Contenido:
--   1. Base de datos      4. Procedimientos      7. Roles y permisos
--   2. Tablas             5. Funciones           8. Casos de prueba
--   3. Índices            6. Triggers (3)
--  Las restricciones van dentro de cada CREATE TABLE. En la parte 8 cada
--  caso imprime lo que se espera (OK o ERROR); los ERROR son a propósito.
-- =====================================================================
\set ON_ERROR_STOP on
SET client_min_messages = warning;

-- =====================================================================
--  1. BASE DE DATOS
-- =====================================================================
DROP DATABASE IF EXISTS marga WITH (FORCE);
CREATE DATABASE marga ENCODING 'UTF8' TEMPLATE template0;
\connect marga
SET client_min_messages = warning;

-- =====================================================================
--  2. TABLAS
-- =====================================================================

CREATE TABLE equipo (
    equipo_id  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    nombre     VARCHAR(120) NOT NULL UNIQUE,
    creado_en  TIMESTAMPTZ  NOT NULL DEFAULT now()
);

CREATE TABLE usuario (
    usuario_id    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    nombre        VARCHAR(120) NOT NULL,
    email         VARCHAR(255) NOT NULL CHECK (email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'),
    password_hash TEXT         NOT NULL,                       -- bcrypt, nunca la contraseña
    rol           VARCHAR(20)  NOT NULL DEFAULT 'desarrollador'
                  CHECK (rol IN ('admin', 'desarrollador', 'lector')),
    equipo_id     BIGINT REFERENCES equipo (equipo_id) ON DELETE SET NULL,
    creado_en     TIMESTAMPTZ  NOT NULL DEFAULT now()
);

CREATE TABLE sesion (
    sesion_id  CHAR(64)    PRIMARY KEY,                        -- SHA-256 del token
    usuario_id BIGINT      NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    creado_en  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expira_en  TIMESTAMPTZ NOT NULL,
    CHECK (expira_en > creado_en)
);

CREATE TABLE token_api (
    token_id   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    usuario_id BIGINT       NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    nombre     VARCHAR(120) NOT NULL,
    token_hash CHAR(64)     NOT NULL UNIQUE,                   -- SHA-256 del token
    prefijo    VARCHAR(20)  NOT NULL,
    creado_en  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    ultimo_uso TIMESTAMPTZ
);

CREATE TABLE restablecimiento (
    token_hash CHAR(64)    PRIMARY KEY,
    usuario_id BIGINT      NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    creado_en  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expira_en  TIMESTAMPTZ NOT NULL,
    usado_en   TIMESTAMPTZ,
    CHECK (expira_en > creado_en)
);

CREATE TABLE repositorio (
    repositorio_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    nombre         VARCHAR(120) NOT NULL,
    slug           VARCHAR(140) NOT NULL CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    descripcion    TEXT         NOT NULL DEFAULT '',
    visibilidad    VARCHAR(10)  NOT NULL DEFAULT 'privado' CHECK (visibilidad IN ('publico', 'privado')),
    motor          VARCHAR(20)  NOT NULL DEFAULT 'postgresql'
                   CHECK (motor IN ('postgresql', 'mysql', 'sqlserver', 'mongodb', 'sqlite')),
    entorno        VARCHAR(20)  NOT NULL DEFAULT 'Desarrollo'
                   CHECK (entorno IN ('Producción', 'Staging', 'Desarrollo', 'Sandbox')),
    creado_en      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    propietario_id BIGINT       NOT NULL REFERENCES usuario (usuario_id) ON DELETE RESTRICT,
    UNIQUE (propietario_id, slug)
);

-- M:N usuario–repositorio
CREATE TABLE colaborador (
    colaborador_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    usuario_id     BIGINT      NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    repositorio_id BIGINT      NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    permiso        VARCHAR(12) NOT NULL DEFAULT 'lectura' CHECK (permiso IN ('lectura', 'escritura', 'admin')),
    UNIQUE (usuario_id, repositorio_id)
);

CREATE TABLE auditoria (
    auditoria_id   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    usuario_id     BIGINT REFERENCES usuario (usuario_id) ON DELETE SET NULL,
    repositorio_id BIGINT REFERENCES repositorio (repositorio_id) ON DELETE SET NULL,
    accion         VARCHAR(60) NOT NULL,
    parametros     JSONB       NOT NULL DEFAULT '{}'::jsonb,
    fecha          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- branch y commit se apuntan mutuamente: la FK de branch hacia commit se
-- agrega justo después de crear commit (única forma de declarar el ciclo).
CREATE TABLE branch (
    branch_id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    nombre             VARCHAR(120) NOT NULL,
    repositorio_id     BIGINT       NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    ultimo_commit_hash CHAR(64),
    creado_en          TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (repositorio_id, nombre)
);

CREATE TABLE commit (
    hash_id          CHAR(64)    PRIMARY KEY CHECK (hash_id ~ '^[0-9a-f]{64}$'),  -- SHA-256 del contenido
    repositorio_id   BIGINT      NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    mensaje          TEXT        NOT NULL CHECK (btrim(mensaje) <> ''),
    fecha            TIMESTAMPTZ NOT NULL DEFAULT now(),
    autor_id         BIGINT      REFERENCES usuario (usuario_id) ON DELETE SET NULL,
    branch_id        BIGINT      REFERENCES branch (branch_id) ON DELETE SET NULL,
    padre_hash       CHAR(64)    REFERENCES commit (hash_id),
    padre_merge_hash CHAR(64)    REFERENCES commit (hash_id),
    sql_up           TEXT        NOT NULL,
    sql_down         TEXT        NOT NULL DEFAULT '',
    checksum         CHAR(64)    NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$')
);

ALTER TABLE branch ADD CONSTRAINT branch_ultimo_commit_fk
    FOREIGN KEY (ultimo_commit_hash) REFERENCES commit (hash_id) ON DELETE SET NULL;

-- M:N usuario–commit (revisiones)
CREATE TABLE aprobacion (
    aprobacion_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    commit_hash   CHAR(64)    NOT NULL REFERENCES commit (hash_id) ON DELETE CASCADE,
    usuario_id    BIGINT      NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    estado        VARCHAR(12) NOT NULL CHECK (estado IN ('aprobado', 'cambios')),
    comentario    TEXT        NOT NULL DEFAULT '',
    fecha         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (commit_hash, usuario_id)
);

CREATE TABLE snapshot_esquema (
    snapshot_e_id  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    commit_hash_id CHAR(64)      NOT NULL REFERENCES commit (hash_id) ON DELETE CASCADE,
    tabla          VARCHAR(1000) NOT NULL,
    tipo           VARCHAR(30)   NOT NULL DEFAULT 'tabla'
                   CHECK (tipo IN ('tabla', 'funcion', 'procedimiento', 'vista', 'vista_materializada', 'trigger', 'tipo')),
    ddl            TEXT          NOT NULL DEFAULT '',
    diff           TEXT          NOT NULL DEFAULT '',
    UNIQUE (commit_hash_id, tabla)
);

-- M:N commit–commit (diferencias ya calculadas)
CREATE TABLE cache_diff (
    commit_origen  CHAR(64)    NOT NULL REFERENCES commit (hash_id) ON DELETE CASCADE,
    commit_destino CHAR(64)    NOT NULL REFERENCES commit (hash_id) ON DELETE CASCADE,
    diff_calculado JSONB       NOT NULL,
    creado_en      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expira_en      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (commit_origen, commit_destino),
    CHECK (expira_en > creado_en)
);

CREATE TABLE indice_busqueda_commit (
    indice_busqueda_c_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    commit_hash_id       CHAR(64) NOT NULL UNIQUE REFERENCES commit (hash_id) ON DELETE CASCADE,
    repositorio_id       BIGINT   NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    mensaje              TEXT     NOT NULL,
    documento            TSVECTOR GENERATED ALWAYS AS (to_tsvector('spanish', mensaje)) STORED
);

CREATE TABLE entorno_bd (
    entorno_bd_id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repositorio_id      BIGINT       NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    nombre              VARCHAR(80)  NOT NULL,
    motor               VARCHAR(20)  NOT NULL DEFAULT 'postgresql',
    compartido          BOOLEAN      NOT NULL DEFAULT false,
    esquema             JSONB,
    drift               JSONB        NOT NULL DEFAULT '[]'::jsonb,
    reportado_en        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    reportado_por       BIGINT       REFERENCES usuario (usuario_id) ON DELETE SET NULL,
    requiere_aprobacion BOOLEAN      NOT NULL DEFAULT false,
    rama_git            VARCHAR(255),
    UNIQUE (repositorio_id, nombre)
);

CREATE TABLE migracion_aplicada (
    entorno_bd_id BIGINT      NOT NULL REFERENCES entorno_bd (entorno_bd_id) ON DELETE CASCADE,
    version       VARCHAR(32) NOT NULL CHECK (version ~ '^[0-9]{1,32}$'),
    nombre        TEXT        NOT NULL,
    checksum      CHAR(64)    NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$'),
    commit_hash   CHAR(64)    REFERENCES commit (hash_id) ON DELETE SET NULL,
    aplicada_en   TIMESTAMPTZ NOT NULL,
    duracion_ms   INTEGER     NOT NULL DEFAULT 0 CHECK (duracion_ms >= 0),
    aplicada_por  TEXT        NOT NULL DEFAULT '',
    PRIMARY KEY (entorno_bd_id, version)
);

-- Bitácora automática (la llena el trigger trg_bitacora_repositorio)
CREATE TABLE bitacora (
    bitacora_id     BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    usuario         TEXT        NOT NULL DEFAULT session_user,
    usuario_app     TEXT,
    fecha           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    operacion       VARCHAR(10) NOT NULL CHECK (operacion IN ('INSERT', 'UPDATE', 'DELETE')),
    tabla           VARCHAR(63) NOT NULL,
    registro_id     TEXT,
    valores_antes   JSONB,
    valores_despues JSONB
);

-- =====================================================================
--  3. ÍNDICES
-- =====================================================================
CREATE UNIQUE INDEX usuario_email_uq ON usuario (lower(email));
CREATE INDEX usuario_equipo_idx            ON usuario (equipo_id);
CREATE INDEX sesion_usuario_idx            ON sesion (usuario_id);
CREATE INDEX sesion_expira_idx             ON sesion (expira_en);
CREATE INDEX token_api_usuario_idx         ON token_api (usuario_id);
CREATE INDEX restablecimiento_usuario_idx  ON restablecimiento (usuario_id);
CREATE INDEX colaborador_repo_idx          ON colaborador (repositorio_id);
CREATE INDEX auditoria_repo_fecha_idx      ON auditoria (repositorio_id, fecha DESC);
CREATE INDEX auditoria_usuario_fecha_idx   ON auditoria (usuario_id, fecha DESC);
CREATE INDEX commit_repo_fecha_idx         ON commit (repositorio_id, fecha DESC);
CREATE INDEX commit_padre_idx              ON commit (padre_hash);
CREATE INDEX commit_checksum_idx           ON commit (repositorio_id, checksum);
CREATE INDEX commit_autor_fecha_idx        ON commit (autor_id, fecha DESC);
CREATE INDEX aprobacion_usuario_idx        ON aprobacion (usuario_id);
CREATE INDEX cache_diff_expira_idx         ON cache_diff (expira_en);
CREATE INDEX indice_busqueda_doc_idx       ON indice_busqueda_commit USING GIN (documento);
CREATE INDEX indice_busqueda_repo_idx      ON indice_busqueda_commit (repositorio_id);
CREATE INDEX migracion_aplicada_commit_idx ON migracion_aplicada (commit_hash);
CREATE INDEX bitacora_tabla_fecha_idx      ON bitacora (tabla, fecha DESC);

-- =====================================================================
--  4. PROCEDIMIENTOS ALMACENADOS
-- =====================================================================

-- 4.1 sp_crear_commit: registra un commit nuevo en una rama.
--     Tablas: commit (INSERT), branch (UPDATE) y auditoria (INSERT).
CREATE PROCEDURE sp_crear_commit(
    p_repo        BIGINT,
    p_rama        VARCHAR,
    p_mensaje     TEXT,
    p_sql_up      TEXT,
    p_sql_down    TEXT,
    p_autor       BIGINT,
    INOUT p_hash      CHAR(64) DEFAULT NULL,
    INOUT p_resultado TEXT     DEFAULT NULL)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_branch   BIGINT;
    v_padre    CHAR(64);
    v_checksum CHAR(64);
    v_fecha    TIMESTAMPTZ;
BEGIN
    p_hash := NULL;
    -- Validaciones (no modifican nada)
    IF p_mensaje IS NULL OR btrim(p_mensaje) = '' THEN
        p_resultado := 'ERROR: el mensaje del commit es obligatorio'; RETURN;
    END IF;
    IF p_sql_up IS NULL OR btrim(p_sql_up) = '' THEN
        p_resultado := 'ERROR: el SQL de subida (sql_up) es obligatorio'; RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = p_repo) THEN
        p_resultado := format('ERROR: el repositorio %s no existe', p_repo); RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM usuario WHERE usuario_id = p_autor) THEN
        p_resultado := format('ERROR: el autor %s no existe', p_autor); RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = p_repo AND propietario_id = p_autor)
       AND NOT EXISTS (SELECT 1 FROM colaborador WHERE repositorio_id = p_repo AND usuario_id = p_autor
                                                   AND permiso IN ('escritura', 'admin')) THEN
        p_resultado := 'ERROR: el autor no tiene permiso de escritura en el repositorio'; RETURN;
    END IF;
    -- FOR UPDATE: dos commits simultáneos a la misma rama se forman en fila
    -- (el segundo espera y toma como padre al primero: no se pierde ninguno).
    SELECT branch_id, ultimo_commit_hash INTO v_branch, v_padre
    FROM branch WHERE repositorio_id = p_repo AND nombre = p_rama
    FOR UPDATE;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: la rama "%s" no existe en el repositorio', p_rama); RETURN;
    END IF;
    v_checksum := encode(sha256(convert_to(rtrim(replace(p_sql_up, E'\r\n', E'\n'), E' \t\n') || E'\n', 'UTF8')), 'hex');
    IF EXISTS (SELECT 1 FROM commit WHERE repositorio_id = p_repo AND checksum = v_checksum) THEN
        p_resultado := 'ERROR: ya existe un commit con el mismo SQL en este repositorio'; RETURN;
    END IF;

    -- Modificaciones: todo o nada
    BEGIN
        v_fecha := clock_timestamp();
        p_hash := encode(sha256(convert_to(concat_ws('|', v_padre, p_repo, p_autor, v_fecha, p_mensaje, p_sql_up, p_sql_down), 'UTF8')), 'hex');

        INSERT INTO commit (hash_id, repositorio_id, mensaje, fecha, autor_id, branch_id, padre_hash, sql_up, sql_down, checksum)
        VALUES (p_hash, p_repo, btrim(p_mensaje), v_fecha, p_autor, v_branch, v_padre, p_sql_up, COALESCE(p_sql_down, ''), v_checksum);

        UPDATE branch SET ultimo_commit_hash = p_hash WHERE branch_id = v_branch;

        INSERT INTO auditoria (usuario_id, repositorio_id, accion, parametros)
        VALUES (p_autor, p_repo, 'commit.crear', jsonb_build_object('hash', p_hash, 'rama', p_rama, 'mensaje', btrim(p_mensaje)));

        p_resultado := 'OK';
    EXCEPTION WHEN OTHERS THEN
        p_hash := NULL;
        p_resultado := 'ERROR: ' || SQLERRM;
    END;
END;
$$;

-- 4.2 sp_transferir_repositorio: cambia el dueño de un repositorio.
--     Tablas: repositorio (UPDATE), colaborador (INSERT/UPDATE y DELETE), auditoria (INSERT).
CREATE PROCEDURE sp_transferir_repositorio(
    p_repo        BIGINT,
    p_nuevo_dueno BIGINT,
    p_actor       BIGINT,
    INOUT p_resultado TEXT DEFAULT NULL)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_dueno     BIGINT;
    v_slug      VARCHAR;
    v_rol_nuevo VARCHAR;
    v_rol_actor VARCHAR;
BEGIN
    SELECT propietario_id, slug INTO v_dueno, v_slug
    FROM repositorio WHERE repositorio_id = p_repo
    FOR UPDATE;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: el repositorio %s no existe', p_repo); RETURN;
    END IF;
    SELECT rol INTO v_rol_actor FROM usuario WHERE usuario_id = p_actor;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: el usuario %s (quien transfiere) no existe', p_actor); RETURN;
    END IF;
    SELECT rol INTO v_rol_nuevo FROM usuario WHERE usuario_id = p_nuevo_dueno;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: el nuevo dueño %s no existe', p_nuevo_dueno); RETURN;
    END IF;
    IF p_actor <> v_dueno AND v_rol_actor <> 'admin' THEN
        p_resultado := 'ERROR: solo el dueño o un administrador puede transferir el repositorio'; RETURN;
    END IF;
    IF p_nuevo_dueno = v_dueno THEN
        p_resultado := 'ERROR: ese usuario ya es el dueño del repositorio'; RETURN;
    END IF;
    IF v_rol_nuevo = 'lector' THEN
        p_resultado := 'ERROR: un usuario con rol lector no puede ser dueño de un repositorio'; RETURN;
    END IF;
    IF EXISTS (SELECT 1 FROM repositorio WHERE propietario_id = p_nuevo_dueno AND slug = v_slug) THEN
        p_resultado := format('ERROR: el nuevo dueño ya tiene un repositorio con el slug "%s"', v_slug); RETURN;
    END IF;

    BEGIN
        UPDATE repositorio SET propietario_id = p_nuevo_dueno WHERE repositorio_id = p_repo;

        -- El dueño anterior se queda como colaborador administrador
        INSERT INTO colaborador (usuario_id, repositorio_id, permiso)
        VALUES (v_dueno, p_repo, 'admin')
        ON CONFLICT (usuario_id, repositorio_id) DO UPDATE SET permiso = 'admin';

        -- El nuevo dueño ya no necesita ser colaborador
        DELETE FROM colaborador WHERE usuario_id = p_nuevo_dueno AND repositorio_id = p_repo;

        INSERT INTO auditoria (usuario_id, repositorio_id, accion, parametros)
        VALUES (p_actor, p_repo, 'repo.transferir', jsonb_build_object('de', v_dueno, 'a', p_nuevo_dueno));

        p_resultado := 'OK';
    EXCEPTION WHEN OTHERS THEN
        p_resultado := 'ERROR: ' || SQLERRM;
    END;
END;
$$;

-- 4.3 sp_registrar_migracion: registra que una migración se aplicó en un entorno.
--     Tablas: migracion_aplicada (INSERT), entorno_bd (UPDATE), auditoria (INSERT).
--     Regla de negocio: en un entorno protegido (prod) la migración necesita un
--     commit aprobado por alguien distinto de su autor.
CREATE PROCEDURE sp_registrar_migracion(
    p_entorno     BIGINT,
    p_version     VARCHAR,
    p_nombre      TEXT,
    p_checksum    CHAR(64),
    p_commit_hash CHAR(64),
    p_usuario     BIGINT,
    p_duracion_ms INTEGER,
    INOUT p_resultado TEXT DEFAULT NULL)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_repo      BIGINT;
    v_entorno   VARCHAR;
    v_protegido BOOLEAN;
    v_quien     VARCHAR;
    v_c_repo    BIGINT;
    v_c_check   CHAR(64);
    v_c_autor   BIGINT;
BEGIN
    SELECT repositorio_id, nombre, requiere_aprobacion INTO v_repo, v_entorno, v_protegido
    FROM entorno_bd WHERE entorno_bd_id = p_entorno
    FOR UPDATE;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: el entorno %s no existe', p_entorno); RETURN;
    END IF;
    SELECT nombre INTO v_quien FROM usuario WHERE usuario_id = p_usuario;
    IF NOT FOUND THEN
        p_resultado := format('ERROR: el usuario %s no existe', p_usuario); RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = v_repo AND propietario_id = p_usuario)
       AND NOT EXISTS (SELECT 1 FROM colaborador WHERE repositorio_id = v_repo AND usuario_id = p_usuario
                                                   AND permiso IN ('escritura', 'admin')) THEN
        p_resultado := 'ERROR: el usuario no tiene permiso de escritura en el repositorio del entorno'; RETURN;
    END IF;
    IF p_version IS NULL OR p_version !~ '^[0-9]{1,32}$' THEN
        p_resultado := 'ERROR: la versión debe ser numérica (por ejemplo 0003)'; RETURN;
    END IF;
    IF p_nombre IS NULL OR btrim(p_nombre) = '' THEN
        p_resultado := 'ERROR: el nombre de la migración es obligatorio'; RETURN;
    END IF;
    IF p_checksum IS NULL OR p_checksum !~ '^[0-9a-f]{64}$' THEN
        p_resultado := 'ERROR: el checksum debe ser un SHA-256 en hexadecimal (64 caracteres)'; RETURN;
    END IF;
    IF p_duracion_ms IS NULL OR p_duracion_ms < 0 THEN
        p_resultado := 'ERROR: la duración no puede ser negativa'; RETURN;
    END IF;
    IF EXISTS (SELECT 1 FROM migracion_aplicada WHERE entorno_bd_id = p_entorno AND version = p_version) THEN
        p_resultado := format('ERROR: la versión %s ya está aplicada en el entorno %s', p_version, v_entorno); RETURN;
    END IF;
    IF p_commit_hash IS NOT NULL THEN
        SELECT repositorio_id, checksum, autor_id INTO v_c_repo, v_c_check, v_c_autor
        FROM commit WHERE hash_id = p_commit_hash;
        IF NOT FOUND OR v_c_repo <> v_repo THEN
            p_resultado := 'ERROR: el commit no existe en el repositorio del entorno'; RETURN;
        END IF;
        IF v_c_check <> p_checksum THEN
            p_resultado := 'ERROR: el checksum no coincide con el del commit (el archivo se modificó)'; RETURN;
        END IF;
    END IF;
    IF v_protegido AND (p_commit_hash IS NULL OR NOT EXISTS (
            SELECT 1 FROM aprobacion a
            WHERE a.commit_hash = p_commit_hash AND a.estado = 'aprobado'
              AND a.usuario_id IS DISTINCT FROM v_c_autor)) THEN
        p_resultado := format('ERROR: el entorno %s exige que otra persona apruebe el commit antes de aplicarlo', v_entorno); RETURN;
    END IF;

    BEGIN
        INSERT INTO migracion_aplicada (entorno_bd_id, version, nombre, checksum, commit_hash, aplicada_en, duracion_ms, aplicada_por)
        VALUES (p_entorno, p_version, btrim(p_nombre), p_checksum, p_commit_hash, now(), p_duracion_ms, v_quien);

        UPDATE entorno_bd SET reportado_en = now(), reportado_por = p_usuario WHERE entorno_bd_id = p_entorno;

        INSERT INTO auditoria (usuario_id, repositorio_id, accion, parametros)
        VALUES (p_usuario, v_repo, 'migracion.registrar',
                jsonb_build_object('entorno', v_entorno, 'version', p_version, 'commit', p_commit_hash));

        p_resultado := 'OK';
    EXCEPTION WHEN OTHERS THEN
        p_resultado := 'ERROR: ' || SQLERRM;
    END;
END;
$$;

-- =====================================================================
--  5. FUNCIONES
-- =====================================================================

-- 5.1 fn_registrar_aprobacion: un revisor aprueba un commit o pide cambios.
CREATE FUNCTION fn_registrar_aprobacion(
    p_hash       CHAR(64),
    p_usuario    BIGINT,
    p_estado     VARCHAR,
    p_comentario TEXT DEFAULT '')
RETURNS TEXT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_repo  BIGINT;
    v_autor BIGINT;
BEGIN
    SELECT repositorio_id, autor_id INTO v_repo, v_autor FROM commit WHERE hash_id = p_hash;
    IF NOT FOUND THEN
        RETURN 'ERROR: el commit no existe';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM usuario WHERE usuario_id = p_usuario) THEN
        RETURN format('ERROR: el usuario %s no existe', p_usuario);
    END IF;
    IF p_estado IS NULL OR p_estado NOT IN ('aprobado', 'cambios') THEN
        RETURN 'ERROR: el estado debe ser "aprobado" o "cambios"';
    END IF;
    IF p_estado = 'cambios' AND btrim(COALESCE(p_comentario, '')) = '' THEN
        RETURN 'ERROR: para pedir cambios hay que escribir un comentario';
    END IF;
    IF p_usuario = v_autor THEN
        RETURN 'ERROR: el autor de un commit no puede revisarlo';
    END IF;

    -- Si ya lo había revisado, se actualiza su revisión (una por persona).
    -- trg_aprobacion_validar vuelve a revisar las reglas al escribir.
    INSERT INTO aprobacion (commit_hash, usuario_id, estado, comentario)
    VALUES (p_hash, p_usuario, p_estado, btrim(COALESCE(p_comentario, '')))
    ON CONFLICT (commit_hash, usuario_id)
    DO UPDATE SET estado = EXCLUDED.estado, comentario = EXCLUDED.comentario, fecha = now();
    RETURN 'OK';
EXCEPTION WHEN OTHERS THEN
    RETURN 'ERROR: ' || SQLERRM;
END;
$$;

-- 5.2 fn_crear_rama: crea una rama nueva a partir de otra (apunta a su último commit).
CREATE FUNCTION fn_crear_rama(
    p_repo    BIGINT,
    p_nombre  VARCHAR,
    p_desde   VARCHAR,
    p_usuario BIGINT)
RETURNS TEXT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_head CHAR(64);
BEGIN
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = p_repo) THEN
        RETURN format('ERROR: el repositorio %s no existe', p_repo);
    END IF;
    IF p_nombre IS NULL OR p_nombre !~ '^[A-Za-z0-9][A-Za-z0-9._/-]{0,119}$' THEN
        RETURN 'ERROR: nombre de rama inválido (letras, números, punto, guion, guion bajo y /; máximo 120)';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = p_repo AND propietario_id = p_usuario)
       AND NOT EXISTS (SELECT 1 FROM colaborador WHERE repositorio_id = p_repo AND usuario_id = p_usuario
                                                   AND permiso IN ('escritura', 'admin')) THEN
        RETURN 'ERROR: el usuario no tiene permiso de escritura en el repositorio';
    END IF;
    IF EXISTS (SELECT 1 FROM branch WHERE repositorio_id = p_repo AND nombre = p_nombre) THEN
        RETURN format('ERROR: la rama "%s" ya existe', p_nombre);
    END IF;
    SELECT ultimo_commit_hash INTO v_head FROM branch WHERE repositorio_id = p_repo AND nombre = p_desde;
    IF NOT FOUND THEN
        RETURN format('ERROR: la rama de origen "%s" no existe', p_desde);
    END IF;

    INSERT INTO branch (nombre, repositorio_id, ultimo_commit_hash) VALUES (p_nombre, p_repo, v_head);
    RETURN 'OK';
EXCEPTION WHEN OTHERS THEN
    RETURN 'ERROR: ' || SQLERRM;
END;
$$;

-- =====================================================================
--  6. TRIGGERS
-- =====================================================================

-- 6.1 trg_bitacora_repositorio: auditoría automática de los repositorios
--     (quién, fecha y hora, operación, tabla, llave y valores antes/después).
--     Registra altas, bajas y cambios, como la transferencia de dueño.
--     El argumento es la columna de la llave primaria.
CREATE FUNCTION trg_bitacora() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_antes   JSONB;
    v_despues JSONB;
    v_id      TEXT := '';
    i         INT;
BEGIN
    IF TG_OP <> 'INSERT' THEN v_antes   := to_jsonb(OLD); END IF;
    IF TG_OP <> 'DELETE' THEN v_despues := to_jsonb(NEW); END IF;
    IF TG_OP = 'UPDATE' AND v_antes = v_despues THEN
        RETURN NULL;                      -- un UPDATE que no cambió nada no se registra
    END IF;
    FOR i IN 0 .. TG_NARGS - 1 LOOP
        v_id := v_id || CASE WHEN i > 0 THEN '/' ELSE '' END || (COALESCE(v_despues, v_antes) ->> TG_ARGV[i]);
    END LOOP;
    INSERT INTO bitacora (usuario, usuario_app, operacion, tabla, registro_id, valores_antes, valores_despues)
    VALUES (session_user, NULLIF(current_setting('marga.usuario', true), ''), TG_OP, TG_TABLE_NAME, v_id, v_antes, v_despues);
    RETURN NULL;                          -- AFTER: el valor de retorno se ignora
END;
$$;

CREATE TRIGGER trg_bitacora_repositorio AFTER INSERT OR UPDATE OR DELETE ON repositorio
    FOR EACH ROW EXECUTE FUNCTION trg_bitacora('repositorio_id');

-- 6.2 trg_aprobacion_validar: reglas de una revisión, aunque se escriba sin la función.
--     El autor no puede aprobar su propio commit y el revisor debe tener
--     permiso de escritura en el repositorio (dueño o colaborador).
CREATE FUNCTION trg_aprobacion_validar() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    v_repo  BIGINT;
    v_autor BIGINT;
BEGIN
    SELECT repositorio_id, autor_id INTO v_repo, v_autor FROM commit WHERE hash_id = NEW.commit_hash;
    IF NEW.usuario_id = v_autor THEN
        RAISE EXCEPTION 'el autor de un commit no puede revisarlo (commit %, usuario %)',
            left(NEW.commit_hash, 8), NEW.usuario_id USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM repositorio WHERE repositorio_id = v_repo AND propietario_id = NEW.usuario_id)
       AND NOT EXISTS (SELECT 1 FROM colaborador WHERE repositorio_id = v_repo AND usuario_id = NEW.usuario_id
                                                   AND permiso IN ('escritura', 'admin')) THEN
        RAISE EXCEPTION 'el usuario % no tiene permiso de escritura en el repositorio del commit', NEW.usuario_id
            USING ERRCODE = 'check_violation';
    END IF;
    IF TG_OP = 'UPDATE' THEN
        NEW.fecha := now();                -- la fecha es la de la última revisión
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_aprobacion_validar BEFORE INSERT OR UPDATE ON aprobacion
    FOR EACH ROW EXECUTE FUNCTION trg_aprobacion_validar();

-- 6.3 trg_commit_inmutable: un commit publicado no se reescribe (como en git):
--     su hash depende de su contenido. Solo se permiten los cambios que hacen
--     las llaves foráneas (autor o rama borrados → NULL).
CREATE FUNCTION trg_commit_inmutable() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.hash_id          IS DISTINCT FROM OLD.hash_id
    OR NEW.repositorio_id   IS DISTINCT FROM OLD.repositorio_id
    OR NEW.mensaje          IS DISTINCT FROM OLD.mensaje
    OR NEW.fecha            IS DISTINCT FROM OLD.fecha
    OR NEW.padre_hash       IS DISTINCT FROM OLD.padre_hash
    OR NEW.padre_merge_hash IS DISTINCT FROM OLD.padre_merge_hash
    OR NEW.sql_up           IS DISTINCT FROM OLD.sql_up
    OR NEW.sql_down         IS DISTINCT FROM OLD.sql_down
    OR NEW.checksum         IS DISTINCT FROM OLD.checksum THEN
        RAISE EXCEPTION 'el commit % es inmutable: crea un commit nuevo en lugar de modificarlo', left(OLD.hash_id, 8)
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_commit_inmutable BEFORE UPDATE ON commit
    FOR EACH ROW EXECUTE FUNCTION trg_commit_inmutable();

-- =====================================================================
--  7. ROLES Y PERMISOS
--   marga_lector        solo consulta (sin datos personales)
--   marga_desarrollador lector + escribe solo mediante funciones y procedimientos
--   marga_admin         desarrollador + administra tablas y transfiere repositorios;
--                       lee la bitácora pero no puede modificarla
-- =====================================================================
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'marga_lector')        THEN CREATE ROLE marga_lector NOLOGIN;        END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'marga_desarrollador') THEN CREATE ROLE marga_desarrollador NOLOGIN; END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'marga_admin')         THEN CREATE ROLE marga_admin NOLOGIN;         END IF;
END
$$;
GRANT marga_lector        TO marga_desarrollador;
GRANT marga_desarrollador TO marga_admin;

REVOKE ALL     ON DATABASE marga FROM PUBLIC;
REVOKE ALL     ON SCHEMA public FROM PUBLIC;
REVOKE ALL     ON ALL TABLES    IN SCHEMA public FROM PUBLIC;
REVOKE ALL     ON ALL SEQUENCES IN SCHEMA public FROM PUBLIC;
REVOKE EXECUTE ON ALL ROUTINES  IN SCHEMA public FROM PUBLIC;
GRANT CONNECT ON DATABASE marga TO marga_lector;
GRANT USAGE   ON SCHEMA public  TO marga_lector;

CREATE VIEW v_usuario_publico WITH (security_barrier) AS
    SELECT usuario_id, nombre, rol, equipo_id, creado_en FROM usuario;
REVOKE ALL ON v_usuario_publico FROM PUBLIC;

-- marga_lector: solo lectura de lo que no es sensible
GRANT SELECT ON equipo, repositorio, colaborador, branch, commit, aprobacion, snapshot_esquema,
                indice_busqueda_commit, entorno_bd, migracion_aplicada, v_usuario_publico
    TO marga_lector;

-- marga_desarrollador: escribe solo mediante funciones y procedimientos
GRANT EXECUTE ON FUNCTION  fn_registrar_aprobacion(CHAR, BIGINT, VARCHAR, TEXT)                          TO marga_desarrollador;
GRANT EXECUTE ON FUNCTION  fn_crear_rama(BIGINT, VARCHAR, VARCHAR, BIGINT)                                TO marga_desarrollador;
GRANT EXECUTE ON PROCEDURE sp_crear_commit(BIGINT, VARCHAR, TEXT, TEXT, TEXT, BIGINT, CHAR, TEXT)        TO marga_desarrollador;
GRANT EXECUTE ON PROCEDURE sp_registrar_migracion(BIGINT, VARCHAR, TEXT, CHAR, CHAR, BIGINT, INTEGER, TEXT) TO marga_desarrollador;

-- marga_admin: administra las tablas y transfiere repositorios
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO marga_admin;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO marga_admin;
GRANT EXECUTE ON PROCEDURE sp_transferir_repositorio(BIGINT, BIGINT, BIGINT, TEXT) TO marga_admin;
-- …pero la bitácora es de solo lectura incluso para él
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON bitacora FROM marga_admin;

-- =====================================================================
--  8. CASOS DE PRUEBA
--   8.0 Datos de ejemplo     8.3 Triggers
--   8.1 Procedimientos       8.4 Roles
--   8.2 Funciones
--  Desde aquí un error ya no detiene el script: los casos de ERROR son
--  esperados. Esta parte se puede volver a correr sola (vacía las tablas).
-- =====================================================================
\connect marga
\set ON_ERROR_STOP off
\set VERBOSITY terse
SET client_min_messages = warning;
\pset footer off

-- =====================================================================
--  8.0 DATOS DE EJEMPLO
-- =====================================================================
TRUNCATE equipo, usuario, sesion, token_api, restablecimiento, repositorio, colaborador,
         auditoria, branch, commit, aprobacion, snapshot_esquema, cache_diff,
         indice_busqueda_commit, entorno_bd, migracion_aplicada, bitacora
    RESTART IDENTITY CASCADE;

INSERT INTO equipo (nombre) VALUES ('Backend');

-- 1 Ana (admin) · 2 Beto (desarrollador) · 3 Carla (lector) · 4 Diego (desarrollador)
INSERT INTO usuario (nombre, email, password_hash, rol, equipo_id) VALUES
    ('Ana',   'ana@marga.dev',   '$2a$10$hashDeEjemploAna',   'admin',         1),
    ('Beto',  'beto@marga.dev',  '$2a$10$hashDeEjemploBeto',  'desarrollador', 1),
    ('Carla', 'carla@marga.dev', '$2a$10$hashDeEjemploCarla', 'lector',        1),
    ('Diego', 'diego@marga.dev', '$2a$10$hashDeEjemploDiego', 'desarrollador', 1);

-- Repositorio 1 "tienda", dueño Beto
INSERT INTO repositorio (nombre, slug, descripcion, propietario_id)
VALUES ('Tienda', 'tienda', 'Base de datos de la tienda', 2);

-- Diego escribe en el repositorio; Carla solo lee
INSERT INTO colaborador (usuario_id, repositorio_id, permiso) VALUES
    (4, 1, 'escritura'),
    (3, 1, 'lectura');

INSERT INTO branch (nombre, repositorio_id) VALUES ('main', 1);

-- Entorno 1 "dev" (libre) · entorno 2 "prod" (requiere aprobación)
INSERT INTO entorno_bd (repositorio_id, nombre, requiere_aprobacion) VALUES
    (1, 'dev',  false),
    (1, 'prod', true);

\echo
\echo '=================== 8.1 PROCEDIMIENTOS ==================='

\echo
\echo '--- 1.1 sp_crear_commit: Beto publica un commit en main  ·  Esperado: OK'
CALL sp_crear_commit(1, 'main', 'Crea la tabla producto',
                     'CREATE TABLE producto (id INT PRIMARY KEY, nombre TEXT);',
                     'DROP TABLE producto;', 2);
SELECT hash_id AS h1, checksum AS c1 FROM commit WHERE mensaje = 'Crea la tabla producto' \gset
SELECT nombre, left(ultimo_commit_hash, 12) AS apunta_a FROM branch WHERE nombre = 'main';

\echo
\echo '--- 1.2 sp_crear_commit: Carla (solo lectura) intenta publicar  ·  Esperado: ERROR sin permiso'
CALL sp_crear_commit(1, 'main', 'Commit de Carla', 'CREATE TABLE x (id INT);', '', 3);

\echo
\echo '--- 1.3 sp_crear_commit: el mismo SQL otra vez  ·  Esperado: ERROR commit duplicado'
CALL sp_crear_commit(1, 'main', 'Repetido',
                     'CREATE TABLE producto (id INT PRIMARY KEY, nombre TEXT);', '', 2);

\echo
\echo '--- 1.4 sp_crear_commit: falla provocada a la mitad  ·  Esperado: ERROR y NO queda nada'
\echo '        (se fuerza que el INSERT en auditoria falle; el commit y la rama se deshacen)'
BEGIN;
ALTER TABLE auditoria ADD CONSTRAINT falla_provocada CHECK (accion <> 'commit.crear') NOT VALID;
CALL sp_crear_commit(1, 'main', 'Commit que va a fallar', 'CREATE TABLE falla (id INT);', '', 2);
SELECT count(*) AS commits_con_ese_mensaje FROM commit WHERE mensaje = 'Commit que va a fallar';
SELECT left(ultimo_commit_hash, 12) AS main_sigue_en FROM branch WHERE nombre = 'main';
ROLLBACK;

\echo
\echo '--- 1.5 sp_transferir_repositorio: Ana (admin) pasa el repo de Beto a Diego  ·  Esperado: OK'
CALL sp_transferir_repositorio(1, 4, 1);
SELECT r.nombre, u.nombre AS nuevo_dueno FROM repositorio r JOIN usuario u ON u.usuario_id = r.propietario_id;
\echo '        Beto queda como colaborador admin y Diego deja de ser colaborador:'
SELECT u.nombre, c.permiso FROM colaborador c JOIN usuario u USING (usuario_id) ORDER BY u.nombre;

\echo
\echo '--- 1.6 sp_transferir_repositorio: pasarlo a Carla (rol lector)  ·  Esperado: ERROR'
CALL sp_transferir_repositorio(1, 3, 1);

\echo
\echo '--- 1.7 sp_transferir_repositorio: Carla intenta transferirlo  ·  Esperado: ERROR solo dueño o admin'
CALL sp_transferir_repositorio(1, 2, 3);

\echo
\echo '--- 1.8 sp_registrar_migracion: aplicar en dev  ·  Esperado: OK'
CALL sp_registrar_migracion(1, '0001', 'crea_producto', :'c1', :'h1', 2, 35);

\echo
\echo '--- 1.9 sp_registrar_migracion: la misma versión otra vez en dev  ·  Esperado: ERROR ya aplicada'
CALL sp_registrar_migracion(1, '0001', 'crea_producto', :'c1', :'h1', 2, 35);

\echo
\echo '--- 1.10 sp_registrar_migracion: aplicar en prod sin aprobación  ·  Esperado: ERROR exige aprobación'
CALL sp_registrar_migracion(2, '0001', 'crea_producto', :'c1', :'h1', 2, 40);
\echo '        (se repite en 2.1 después de aprobar el commit)'

\echo
\echo '=================== 8.2 FUNCIONES ==================='

\echo
\echo '--- 2.1 fn_registrar_aprobacion: Diego aprueba el commit de Beto  ·  Esperado: OK'
SELECT fn_registrar_aprobacion(:'h1', 4, 'aprobado', 'Se ve bien') AS resultado;
\echo '        Ahora sí se puede aplicar en prod  ·  Esperado: OK'
CALL sp_registrar_migracion(2, '0001', 'crea_producto', :'c1', :'h1', 2, 40);

\echo
\echo '--- 2.2 fn_registrar_aprobacion: Beto aprueba su propio commit  ·  Esperado: ERROR'
SELECT fn_registrar_aprobacion(:'h1', 2, 'aprobado') AS resultado;

\echo
\echo '--- 2.3 fn_registrar_aprobacion: pedir cambios sin comentario  ·  Esperado: ERROR'
SELECT fn_registrar_aprobacion(:'h1', 4, 'cambios', '') AS resultado;

\echo
\echo '--- 2.4 fn_registrar_aprobacion: estado inválido  ·  Esperado: ERROR'
SELECT fn_registrar_aprobacion(:'h1', 4, 'rechazado', 'no') AS resultado;

\echo
\echo '--- 2.5 fn_crear_rama: Beto crea feature/login desde main  ·  Esperado: OK'
SELECT fn_crear_rama(1, 'feature/login', 'main', 2) AS resultado;
SELECT nombre, left(ultimo_commit_hash, 12) AS apunta_a FROM branch ORDER BY branch_id;

\echo
\echo '--- 2.6 fn_crear_rama: la misma rama otra vez  ·  Esperado: ERROR ya existe'
SELECT fn_crear_rama(1, 'feature/login', 'main', 2) AS resultado;

\echo
\echo '--- 2.7 fn_crear_rama: Carla (solo lectura)  ·  Esperado: ERROR sin permiso'
SELECT fn_crear_rama(1, 'carla', 'main', 3) AS resultado;

\echo
\echo '--- 2.8 fn_crear_rama: nombre inválido  ·  Esperado: ERROR'
SELECT fn_crear_rama(1, 'mi rama!', 'main', 2) AS resultado;

\echo
\echo '=================== 8.3 TRIGGERS ==================='

\echo
\echo '--- 3.1 trg_bitacora_repositorio: lo que quedó registrado de forma automática'
\echo '        Esperado: el INSERT del repositorio y el UPDATE de la transferencia (Beto -> Diego)'
SELECT bitacora_id, usuario, operacion, tabla, registro_id,
       valores_antes ->> 'propietario_id'   AS dueno_antes,
       valores_despues ->> 'propietario_id' AS dueno_despues
FROM bitacora ORDER BY bitacora_id;

\echo
\echo '--- 3.2 trg_aprobacion_validar: INSERT directo del autor, sin usar la función  ·  Esperado: ERROR'
INSERT INTO aprobacion (commit_hash, usuario_id, estado) VALUES (:'h1', 2, 'aprobado');

\echo
\echo '--- 3.3 trg_aprobacion_validar: INSERT directo de Carla (sin escritura)  ·  Esperado: ERROR'
INSERT INTO aprobacion (commit_hash, usuario_id, estado) VALUES (:'h1', 3, 'aprobado');

\echo
\echo '--- 3.4 trg_commit_inmutable: cambiar el mensaje de un commit publicado  ·  Esperado: ERROR'
UPDATE commit SET mensaje = 'Mensaje cambiado' WHERE hash_id = :'h1';

\echo
\echo '--- 3.5 trg_commit_inmutable: cambiar el SQL de un commit publicado  ·  Esperado: ERROR'
UPDATE commit SET sql_up = 'DROP TABLE producto;' WHERE hash_id = :'h1';

\echo
\echo '=================== 8.4 ROLES ==================='

\echo
\echo '--- 4.1 marga_lector: consulta repositorios  ·  Esperado: OK'
SET ROLE marga_lector;
SELECT repositorio_id, nombre, slug FROM repositorio;

\echo
\echo '--- 4.2 marga_lector: ve usuarios por la vista, sin correo ni contraseña  ·  Esperado: OK'
SELECT * FROM v_usuario_publico ORDER BY usuario_id;

\echo
\echo '--- 4.3 marga_lector: lee la tabla usuario directamente  ·  Esperado: ERROR permiso denegado'
SELECT email, password_hash FROM usuario;

\echo
\echo '--- 4.4 marga_lector: intenta crear una rama  ·  Esperado: ERROR permiso denegado'
SELECT fn_crear_rama(1, 'hotfix', 'main', 2);
RESET ROLE;

\echo
\echo '--- 4.5 marga_desarrollador: crea una rama con la función  ·  Esperado: OK'
SET ROLE marga_desarrollador;
SELECT fn_crear_rama(1, 'hotfix', 'main', 2) AS resultado;

\echo
\echo '--- 4.6 marga_desarrollador: INSERT directo en branch  ·  Esperado: ERROR permiso denegado'
INSERT INTO branch (nombre, repositorio_id) VALUES ('directa', 1);

\echo
\echo '--- 4.7 marga_desarrollador: transferir un repositorio  ·  Esperado: ERROR permiso denegado'
CALL sp_transferir_repositorio(1, 2, 2);
RESET ROLE;

\echo
\echo '--- 4.8 marga_admin: edita un repositorio directamente  ·  Esperado: OK (y queda en la bitácora)'
SET ROLE marga_admin;
UPDATE repositorio SET descripcion = 'Tienda en línea' WHERE repositorio_id = 1;
SELECT operacion, tabla, valores_despues ->> 'descripcion' AS descripcion_nueva
FROM bitacora ORDER BY bitacora_id DESC LIMIT 1;

\echo
\echo '--- 4.9 marga_admin: lee la bitácora  ·  Esperado: OK'
SELECT count(*) AS registros_en_bitacora FROM bitacora;

\echo
\echo '--- 4.10 marga_admin: intenta borrar la bitácora  ·  Esperado: ERROR permiso denegado'
DELETE FROM bitacora;
RESET ROLE;

\echo
\echo '=================== FIN DE LAS PRUEBAS ==================='
