-- =====================================================================
--  MARGA · Casos de prueba
--  Requiere haber corrido antes Marga_BD.sql. Ejecutar como superusuario:
--      psql -U postgres -f Marga_Pruebas.sql
--
--  Cada caso imprime lo que se espera (OK o ERROR) antes del resultado.
--  Los ERROR son a propósito: demuestran que la regla se cumple.
--  Se puede correr varias veces: al inicio vacía las tablas.
--
--   0. Datos de ejemplo
--   1. Procedimientos   (sp_crear_commit, sp_transferir_repositorio,
--                        sp_registrar_migracion)
--   2. Funciones        (fn_registrar_aprobacion, fn_crear_rama)
--   3. Triggers         (trg_bitacora_repositorio, trg_aprobacion_validar,
--                        trg_commit_inmutable)
--   4. Roles            (marga_lector, marga_desarrollador, marga_admin)
-- =====================================================================
\connect marga
\set ON_ERROR_STOP off
\set VERBOSITY terse
SET client_min_messages = warning;
\pset footer off

-- =====================================================================
--  0. DATOS DE EJEMPLO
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
\echo '=================== 1. PROCEDIMIENTOS ==================='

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
\echo '=================== 2. FUNCIONES ==================='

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
\echo '=================== 3. TRIGGERS ==================='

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
\echo '=================== 4. ROLES ==================='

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
