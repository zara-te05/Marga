# Estado de Marga

_Actualizado: 26 de diciembre de 2026_

Marga es control de versiones para el esquema de la base de datos, pensado para trabajar
junto a git: cada cambio al esquema es una migración (`up` / `down`) que se comparte con el
equipo, se revisa, se aplica por entorno y sigue a las ramas de git.

Tiene dos piezas:

- **`marga`**: la CLI (Go + Cobra). Es lo que usa cada desarrollador.
- **`marga-server`**: la API REST y la web, que guardan el historial compartido en PostgreSQL.

---

## Lo que ya está hecho

### Migraciones (núcleo)

- [x] `marga init`, `marga env add / ls / rm / probar`, `marga login / logout / whoami`.
- [x] `marga new` (migraciones a mano) y `marga commit` (Marga compara tu base contra el
      último snapshot y escribe el `up` y el `down` sola).
- [x] `marga up`, `down`, `status`, `up --dry-run`, con bloqueo para que dos personas
      no apliquen a la vez (advisory lock).
- [x] Checksums de cada migración aplicada; detecta archivos editados después de aplicarse.
      Normaliza CRLF/LF para que Windows y Linux den el mismo checksum.
- [x] `marga drift`: cambios hechos a mano en la base, fuera de Marga.
- [x] `marga esquema [objeto]`: el esquema real, o el DDL de un objeto.
- [x] `marga revisar`: análisis de riesgo (DROP, cambios de tipo, NOT NULL sin default,
      bloqueos largos, etc.).
- [x] `marga verificar`: aplica todas las migraciones desde cero en una base temporal y
      comprueba que se revierten limpio.

### Objetos del esquema (fase 2)

- [x] Tablas, columnas, índices, llaves primarias y foráneas, CHECK.
- [x] Tipos ENUM, funciones, procedimientos, vistas, vistas materializadas y triggers en
      `commit`, `drift` y `esquema`.
- [x] Orden por dependencias (pg_depend, incluso a nivel de columna) al crear y borrar.
- [x] Comentarios, permisos (`GRANT`), seguridad por filas, dominios y particiones, según lo que
      tiene cada motor (la tabla está en `docs/cli.md`).
- [x] SQL Server: secuencias, sinónimos, tipos de tabla, particiones y `SECURITY POLICY`.
- [x] PostgreSQL: comillas en los nombres con mayúsculas o reservados, y el nombre de la llave primaria.
- [x] Renombres sin perder datos (`commit --renombrar`, o la pregunta en la terminal). En MySQL y
      SQL Server no se puede si un CHECK o una columna calculada usa el nombre: Marga lo dice.
- [x] Quitar o reordenar valores de un ENUM: recrea el tipo y convierte las columnas.
- [x] `commit --concurrente`: un índice con `CONCURRENTLY`, fuera de transacción (PostgreSQL).
- [x] Snapshots versión 2; los de la versión 1 se actualizan solos.
- [x] Fusión por objeto al juntar ramas.

### Facilidad de uso (fase A)

- [x] `marga init` guiado: en una terminal y sin opciones pregunta nombre, URL de la base (y
      la prueba), si usarás servidor (inicia sesión, crea o vincula el proyecto) y ofrece
      `adoptar` si la base ya tiene tablas. Con opciones, en CI o con `MARGA_NO_INTERACTIVO`
      se comporta como antes.
- [x] Modo local oficial: `marga init --local`; `push` y `pull` explican que el proyecto no
      usa servidor y terminan sin error; `log`, `branch`, `checkout` y `merge` dicen cómo vincularlo.
- [x] Todos los errores terminan con `prueba: …` (paquete `internal/modelos/sugerencia`). Casos de
      las pruebas manuales: 404 de algo que no es Marga, servidor apagado, servidor viejo, sesión
      vencida, slug repetido (dice qué `--repo` usar), proyecto sin entornos, y un `marga` viejo
      antes en el PATH.
- [x] Instalación de un paso: Scoop, winget y Homebrew en `.goreleaser.yaml`, y scripts
      `scripts/instalar.ps1` / `scripts/instalar.sh`. `marga version` avisa si hay una versión
      nueva (y cómo actualizar) y si otro `marga` del PATH tapa a este.
- [x] [Inicio rápido](inicio-rapido.md): de cero a la primera migración en 5 minutos.

### Empezar con una base que ya existe

- [x] `marga adoptar`: convierte el esquema actual en la migración `0001` (incluye esquemas,
      extensiones y secuencias sueltas), la prueba en una base temporal (ida y vuelta) y la
      marca como aplicada sin tocar los datos.
- [x] `status`, `drift` y `commit` sugieren `marga adoptar` cuando ven una base con tablas y
      un proyecto sin migraciones.

### Trabajo en equipo y ramas

- [x] `marga push / pull / log`: el historial compartido en el servidor.
- [x] Marga sigue la rama de git; una base por rama (`tienda__feature_x`, copiada de la de main),
      en PostgreSQL, MySQL y SQL Server.
- [x] `marga ramas` (tamaño, último uso, borrar), `marga url --escribir .env`.
- [x] `marga renumerar` cuando dos ramas crean la misma versión; `pull` renombra y `up`
      actualiza el historial sin volver a ejecutar.
- [x] Un solo merge: `git merge` + `marga push` fusiona también en el servidor.
- [x] Entornos protegidos: en `prod`, solo se aplican migraciones aprobadas por otra persona.
- [x] Tokens de acceso (`MARGA_TOKEN`) y URLs desde variables de entorno para CI.

### Sandbox (base virtual)

- [x] `marga sandbox crear / probar / aceptar / descartar / limpiar`: una base desechable en el mismo
      servidor, armada con las migraciones del entorno de origen; se trabaja con `--env sandbox`.
      PostgreSQL, MySQL y SQL Server (interfaz opcional `motor.ConLimpieza`).
- [x] `probar`: riesgo, DOWN (la base vuelve idéntica al estado inicial) y volver a aplicar.
- [x] Se detiene ante cambios sin migración en el sandbox y ante drift en dev; Ctrl+C no deja bases.
- [x] `aceptar` aplica en el entorno personal de origen y destruye la base; `descartar` solo destruye.
- [ ] Clonar datos o el estado real de dev en el sandbox (hoy se arma desde las migraciones, sin datos).
- [ ] Backend con contenedores Docker (para fijar la versión exacta del motor).

### SQL y terminal

- [x] Objetos repetibles (`sql/`) y datos de prueba (`seeds/`, `marga seed`).
- [x] `marga sql`: consola interactiva con resaltado en vivo mientras escribes.
- [x] `marga desktop`: la app, un mosaico con un color por base: el estado de las bases, editor de SQL
      con autocompletado, migraciones a partir de tus cambios, esquema, sandboxes y equipo.
- [x] `marga ui`: panel en Bubble Tea con temas personalizables, colores de sintaxis y
      búsqueda de migraciones con `/`.
- [x] `marga` sin argumentos muestra la ayuda (se quitó la consola propia antigua).

### Servidor y web

- [x] API REST, cuentas, sesiones, equipos, colaboradores, auditoría, límite de intentos,
      restablecimiento de contraseña por correo.
- [x] Web embebida en el binario (Tailwind compilado): proyectos, commits, diffs, revisiones.
- [x] Objetos repetibles en la web: se revisan por versión y `marga up` exige su aprobación en
      entornos protegidos.
- [x] Despliegue con Docker Compose, HTTPS (Caddy) y respaldos diarios (`deploy/`).

### Arquitectura y pruebas

- [x] Carpetas por capas: `internal/modelos` (lógica pura), `datos` (bases, archivos, red),
      `servicios`, `controladores` (CLI y API), `vistas` (terminal y web).
- [x] Interfaz `Motor` (`internal/datos/motor`): lo que cambia de un motor de base de datos
      a otro. PostgreSQL es la primera implementación (`motor/postgres`); el modelo del
      esquema (`modelos/esquema`) no depende de ningún motor.
- [x] Pruebas en `tests/`: `unit` (sin base), `integracion` y `e2e` (necesitan PostgreSQL,
      `MARGA_TEST_DB_URL`). `make probar`, `probar-integracion`, `probar-e2e`, `probar-todo`.
- [x] La web se prueba en un navegador con Playwright (`tests/web`, `make probar-web`): todas las
      pantallas, el modo demo y el recorrido `push` → aprobar en la web → `up`.
- [x] CI en GitHub Actions con las tres etapas separadas; releases con GoReleaser.

---

## Lo que falta

### Más motores de base de datos (plan en marcha)

1. ~~`marga adoptar` para bases PostgreSQL existentes~~ ✔
2. ~~Separar el modelo del esquema y crear la interfaz `Motor`~~ ✔
3. ~~**MySQL**: `Motor` en `internal/datos/motor/mysql`~~ ✔ (MySQL 8.0)
   - Lee `information_schema`: tablas, columnas (generadas, `ON UPDATE`, `AUTO_INCREMENT`),
     llaves, índices (con prefijo, `DESC`, funcionales, `FULLTEXT`), `CHECK`, funciones,
     procedimientos, vistas y triggers (con su orden, `FOLLOWS`).
   - Genera UP/DOWN en orden seguro (quita y vuelve a poner las FK de columnas que cambian de tipo).
   - `GET_LOCK` por base, `DELIMITER` en los scripts, fechas de Marga en UTC.
   - Como MySQL no deshace DDL (`DDLEnTransaccion() = false`), la CLI ya no promete que una
     migración fallida se deshizo, y `marga sql` no "prueba" DDL sin `--guardar`.
   - `verificar` y `adoptar` con base temporal; riesgo con reglas de MySQL.
   - Pruebas: `tests/integracion/mysql`, `…/migrador/mysql_test.go`, `…/cli/mysql_test.go`
     (`MARGA_TEST_MYSQL_URL`). En CI corre contra `mysql:8.0`.
   - Falta: probar MariaDB.
4. ~~**SQL Server**: `Motor` en `internal/datos/motor/sqlserver`~~ ✔ (SQL Server 2017+ y Azure SQL)
   - Lee `sys.*`: tablas, columnas (IDENTITY con semilla, calculadas y `PERSISTED`, `DEFAULT`),
     llaves, `UNIQUE`, índices (`INCLUDE`, filtrados, `DESC`, agrupados, columnstore), `CHECK`,
     funciones escalares y de tabla, procedimientos, vistas (también indexadas) y triggers
     (también desactivados). Objetos fuera de `dbo` como `esquema.objeto`.
   - Restricciones sin nombre (SQL Server les inventa uno distinto en cada base): se comparan por
     su definición y el SQL generado las busca en el catálogo para quitarlas.
   - Genera UP/DOWN en orden seguro: quita y vuelve a poner índices, llaves, `CHECK`, `DEFAULT` y
     columnas calculadas que usan una columna que cambia; rehace vistas y funciones dependientes.
   - Lotes con `GO` (como SSMS y sqlcmd), `XACT_ABORT`, `sp_getapplock` por base, fechas de Marga
     en UTC, errores con la línea del archivo. El DDL sí se deshace (`DDLEnTransaccion() = true`).
   - `verificar` y `adoptar` con base temporal; riesgo con reglas de SQL Server (`ONLINE = ON`,
     `WITH NOCHECK`, `ALTER COLUMN`).
   - Pruebas: `tests/unit/motor/sqlserver_test.go`, `tests/unit/riesgo/sqlserver_test.go`,
     `tests/integracion/sqlserver`, `…/migrador/sqlserver_test.go`, `…/cli/sqlserver_test.go`
     (`MARGA_TEST_SQLSERVER_URL`). En CI corre contra `mssql/server:2022-latest`.
   - SQL Server 2017 y 2019 se prueban aparte (`.github/workflows/sqlserver.yml`). Falta probar Azure SQL.
5. [ ] **SQLite**.
6. [ ] **MongoDB** (al final): no tiene esquema fijo; habría que versionar validadores e
       índices, no tablas.

### Facilidad de uso en proyectos reales

- [ ] Publicar el primer release con Scoop, winget y Homebrew: la configuración está en
      `.goreleaser.yaml`; falta crear los repos `scoop-marga` y `homebrew-tap`, el fork de
      `winget-pkgs` y el secreto `MARGA_PUBLICAR_TOKEN` (ver el comentario al inicio del archivo).

### Esquema

- [ ] En SQL Server: tablas temporales (`SYSTEM_VERSIONING`), índices XML, espaciales y `FULLTEXT`.
- [ ] Permisos por esquema o por base, y `ALTER DEFAULT PRIVILEGES`.
- [ ] Migraciones de datos largas por lotes.

### Ramas y entornos

- [ ] `marga checkout` solo existe en proyectos sin git (con git, Marga sigue la rama de git).

### Editor

- [ ] `marga desktop` en ventana propia también en Linux y macOS, y con acceso directo.
- [ ] El editor estilo NeoVim dentro de `marga ui` (opcional: ya está el de `marga desktop`).

### Calidad

- [ ] Pruebas de integración en Windows (hoy ahí corren solo las unitarias; en macOS solo se compila).

---

## Cómo probar lo último

```powershell
go build -o $HOME\go\bin\marga.exe .\cmd\marga
mkdir C:\temp\adoptar-prueba; cd C:\temp\adoptar-prueba
marga init --crear "Adoptar prueba"
marga env add dev "postgres://postgres:postgres@localhost:5432/biblioteca?sslmode=disable"
marga adoptar --simular
marga adoptar
marga drift
marga verificar
```

Con SQL Server (el de `docker-compose.dev.yml`):

```powershell
mkdir C:\temp\sqlserver-prueba; cd C:\temp\sqlserver-prueba
marga init --local
marga env add dev "sqlserver://sa:Marga_Clave123@localhost:1433?database=tienda&encrypt=disable"
marga env probar dev
marga adoptar --simular      # si la base ya tiene tablas
marga commit "mi cambio"     # o crea tablas a mano en SSMS y deja que Marga escriba la migración
marga verificar
```

Pruebas automáticas: `make probar` (unitarias) y `make probar-todo` (necesita PostgreSQL,
MySQL y SQL Server: `make bd` levanta los tres).
