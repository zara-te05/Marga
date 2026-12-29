# `marga` · la CLI

Control de versiones para bases de datos. Aplica, revierte y sincroniza migraciones
de PostgreSQL, MySQL y SQL Server, y las comparte con tu equipo a través del servidor de Marga (`marga-server`).

¿Primera vez? Sigue el [inicio rápido](inicio-rapido.md): de cero a tu primera migración en 5 minutos.

**Instalar** en un paso:

```
winget install zara-te05.Marga                 # Windows
scoop bucket add marga https://github.com/zara-te05/scoop-marga; scoop install marga
brew install zara-te05/tap/marga               # macOS y Linux
```

Sin gestor de paquetes: `irm https://raw.githubusercontent.com/zara-te05/Marga/main/scripts/instalar.ps1 | iex`
(Windows) o `curl -fsSL https://raw.githubusercontent.com/zara-te05/Marga/main/scripts/instalar.sh | sh`.
O compílala desde la raíz del repositorio: `go build -o marga.exe ./cmd/marga`.

`marga version` dice qué versión tienes, desde dónde se ejecuta, si hay otro `marga` más viejo
que la terminal use antes (el clásico `marga.exe` olvidado en `go\bin`) y si hay una versión
nueva, con el comando para actualizar (`winget upgrade`, `scoop update`, `brew upgrade`…).

- `marga <comando>` → la CLI, en tu terminal (PowerShell, bash…), en scripts y en CI. `marga` sin
  argumentos muestra la ayuda. Para autocompletar comandos: `marga completion powershell` (o bash, zsh, fish).
- `marga ui` → panel interactivo: entornos, migraciones, SQL, riesgo y drift (ver abajo).
- `marga sql` → consola de SQL en tu base, con historial y autocompletado.
- `marga desktop` → la app: lo mismo en una ventana, con editor de SQL (ver abajo).

## `marga desktop`: la app

`marga desktop` abre Marga en una ventana. No necesita servidor ni internet. Desde cualquier carpeta sirve:
si no hay un proyecto ahí, eliges uno o lo creas en la ventana.

- **Bases:** un mosaico. Cada base es una hilera con su propio color y cada migración, un cuadro: lleno si está
  aplicada, vacío si le falta. Un cuadro inclinado dice cuántos cambios se hicieron a mano, sin migración, y uno
  con marco, que el archivo cambió después de aplicarse. Si son muchas, las que ya tienen todas las bases se
  juntan en un bloque, que se abre con un clic. Abajo está la base elegida: qué le pasa y sus botones (aplicar,
  revertir, probar todas o adoptar una que ya tenía tablas).
- **Editor:** los archivos de `migrations/`, `sql/` y `seeds/`, las tablas de tu base y una pestaña *Consulta*
  para probar SQL. Autocompleta tus tablas y columnas. Ctrl+Enter ejecuta lo seleccionado (o todo) y Ctrl+S
  guarda. Lo que no guardes se recupera al volver a abrir.
- **Cambios:** lo que cambiaste en tu base dicho en palabras («Agregaste la columna telefono en clientes»), el SQL
  para aplicarlo y deshacerlo, los renombres que Marga sospecha y un botón para crear la migración
  (`marga commit`). El nombre viene sugerido; puedes cambiarlo.
- **Esquema:** el diagrama de las tablas; las que sostienen a otras quedan abajo. Al elegir una se ve su SQL y qué
  depende de ella.
- **Sandbox:** crear una base desechable, trabajar en ella, probarla y aceptarla o descartarla. Se ve junto a la
  base de la que salió.
- **Equipo:** entrar a tu servidor, vincular el proyecto, enviar (`push`) y bajar (`pull`).

El color de la base elegida la acompaña en toda la app, para no confundir dónde estás: `dev` es rosa, `staging`
naranja, `sandbox` morado y producción amarilla. Se cambia en *Cambiar su color* y se guarda en tu computadora.
El botón de arriba a la derecha pasa de modo oscuro a claro.

Lo que conviene saber:

- **El SQL se deshace al terminar**, como en `marga sql`, salvo que marques *Guardar en la base*.
- **En las bases compartidas solo se consulta** (la transacción es de solo lectura; en SQL Server, que no tiene,
  lo que cambie se deshace). Aplicar o revertir ahí pide escribir el nombre del entorno.
- Los botones corren el comando real de la CLI y enseñan su salida: da igual si usas la app o la terminal.
- Si otro programa o git cambió un archivo que tienes abierto, la app avisa antes de pisarlo.
- La app corre en `127.0.0.1` y solo la usa la ventana que se abre: su dirección lleva una clave que cambia
  cada vez. No la compartas.

En Windows es una ventana propia (usa WebView2, que viene con Windows 11 y con Edge) y la app termina al
cerrarla. En Linux y macOS, o si falta WebView2, usa Edge, Chrome, Brave o Chromium en modo app, o tu navegador
de siempre, y se cierra con Ctrl+C en la terminal. Con
`--navegador` se abre en una pestaña y con `--sin-abrir` solo muestra la dirección.

## `marga ui`: el panel

```
╭─ Entornos ──────────────────────────╮╭─ 0005_agregar_rfc ─────────────────────────────╮
│ › dev       personal    1 pend.     ││  1 UP   2 DOWN   3 Riesgo   4 Drift             │
│   staging   compartido  ✓ al día    ││                                                 │
│   prod      producción  drift       ││ ALTER TABLE clientes ADD COLUMN rfc text;       │
╰─────────────────────────────────────╯│                                                 │
╭─ Migraciones en dev ────────────────╮│                                                 │
│ ✓ 0004_crear_pedidos     hace 2d    ││                                                 │
│ · 0005_agregar_rfc     ● pendiente  ││                                                 │
╰─────────────────────────────────────╯╰─────────────────────────────────────────────────╯
/ buscar  u up  d down  s sql  e editar  c commit  n new  a drift  t tema  q salir
```

Con `/` buscas migraciones: la lista se filtra mientras escribes, por versión, nombre o cualquier
texto del SQL (UP o DOWN), y lo que coincide queda subrayado. Enter deja el filtro puesto y Esc lo quita.

Muestra cada entorno con su estado (pendientes, drift, sin conexión), sus migraciones (✓ aplicada,
· pendiente, ! cambió tras aplicarse; el punto rojo o amarillo es su riesgo) y, de la elegida, el UP,
el DOWN, el análisis de riesgo o el drift del entorno.

Las acciones no se reimplementan en el panel: se suspende, corre el comando real (`marga up --env …`,
`marga down`, `marga sql`, `marga commit …`, `marga new …`, `marga drift --aceptar`) en la terminal, con su
salida y sus confirmaciones, y al pulsar Enter vuelves al panel ya recargado. `u`, `d` y `a` preguntan
antes; en producción esa respuesta cuenta como `--si`. `e` abre la migración (o su DOWN, en la pestaña 2)
en tu editor.

El panel solo mira: si la base de tu rama de git todavía no existe, lo dice y la crea `u` (como `marga up`).

**Temas.** El panel, la consola de `marga sql` y el DDL que imprime `marga esquema` usan el mismo tema
de colores. Hay seis: `marga` (el de siempre), `noche`, `bosque`, `atardecer`, `papel` (para terminales con
fondo claro) y `mono` (sin colores). En el panel, `t` pasa al siguiente y lo guarda; `?` muestra la ayuda
con una muestra de cada uno. También: `marga ui --tema noche`, `marga sql --tema noche` o
`$env:MARGA_TEMA = "noche"`.

Cada color se puede cambiar en `~/.marga/tema.json` (en Windows, `C:\Users\<tú>\.marga\tema.json`):

```json
{
  "tema": "noche",
  "colores": {
    "clave": "#FF79C6",
    "cadena": "#F1FA8C",
    "parentesis": "#FFB86C #8BE9FD #BD93F9"
  }
}
```

| Color | Qué pinta |
|---|---|
| `acento`, `sobre_acento` | títulos, foco, la marca y las pestañas (y el texto encima de ellas) |
| `texto`, `tenue`, `borde`, `seleccion` | texto normal, secundario, bordes y fondo de la fila elegida |
| `ok`, `aviso`, `error` | al día / pendiente o drift / sin conexión y riesgo alto |
| `clave` | palabras reservadas: `SELECT`, `CREATE`, `WHERE`… |
| `tipo` | tipos: `integer`, `text`, `numeric`… |
| `cadena`, `numero`, `comentario` | `'texto'` y cuerpos `$$…$$`, `42`, `-- notas` |
| `funcion`, `operador`, `puntuacion` | `coalesce(`, `= <> :: \|\|`, `, ; .` |
| `comillas`, `parametro` | `"Identificador"`, `$1` |
| `parentesis` | `( [ {`: un color por nivel de anidación, separados por espacios |

**Tu editor.** `e` (y `\e` en `marga sql`) usan `$VISUAL` o `$EDITOR`, como git. Si no hay, el Bloc de
notas en Windows. En PowerShell: `$env:EDITOR = "code --wait"` (o `"nvim"`); para dejarlo fijo,
agrégalo a tu perfil (`notepad $PROFILE`).

## `marga init`: crear el proyecto

En una terminal, `marga init` sin opciones te guía: pregunta el nombre del proyecto y la
cadena de conexión de tu base (y la prueba en ese momento), si usarás un servidor de Marga
(si dices que sí, inicia sesión y crea o vincula el proyecto ahí) y, si la base ya tiene
tablas, si quieres adoptarla en el mismo paso (ver `marga adoptar`).

Con cualquier opción no pregunta nada, igual que antes, para scripts y CI:

| Comando | Qué hace |
|---|---|
| `marga init --local` | proyecto sin servidor; no pide login |
| `marga init --crear "Tienda"` | crea el proyecto en el servidor y lo vincula (necesita `marga login`) |
| `marga init --repo 7` | vincula un proyecto que ya existe en el servidor |
| `--servidor URL`, `--motor`, `--dir`, `--nombre` | servidor, motor, carpeta de migraciones y nombre del proyecto |

Fuera de una terminal, con la variable `CI` o con `MARGA_NO_INTERACTIVO=1`, `marga init` sin
opciones es lo mismo que `marga init --local`.

### Modo local (sin servidor)

Un proyecto sin servidor funciona completo: `new`, `commit`, `up`, `down`, `status`, `drift`,
`adoptar`, `verificar`, las bases por rama… El historial vive en git (la carpeta
`migrations/`) y en la tabla `marga_history` de cada base. `marga push` y `marga pull` lo
dicen y terminan sin error; `log`, `branch`, `checkout` y `merge` explican que son del
servidor. Para pasar a usar un servidor: `marga login` y `marga link --repo ID`.

## Errores: siempre con el siguiente paso

Cada error termina con una línea `prueba:` con lo que conviene hacer:

```
Error: http://localhost:8080 respondió 404 en /api/health: ahí no hay un servidor de Marga (¿está apagado o es otra URL?)
  prueba: levanta el servidor con marga-server y comprueba que abra http://localhost:8080/api/health; o usa --servidor con la URL correcta
```

Para un comando o una opción que no existe, además avisa si la terminal está usando otro
`marga` (probablemente uno viejo) antes que este.

## Flujo de trabajo

```powershell
# 1. Crear el proyecto en la carpeta de tu app
marga init                                          # te guía (o: marga init --local, sin servidor)
marga login --servidor http://localhost:8080        # con servidor: pide email y contraseña (oculta)
marga init --crear "Tienda Online"                  # …y crea el proyecto ahí (o --repo 7 para uno que ya existe)

# 2. Decir dónde está la base de datos
marga env add dev "postgres://usuario:clave@localhost:5432/tienda?sslmode=disable"
marga env probar dev
marga adoptar                             # solo si esa base YA tenía tablas: la 0001 es su esquema actual

# 3. Escribir una migración (dos formas)
marga new crear tabla clientes            # a mano: crea los archivos vacíos
#   -> migrations/0001_crear_tabla_clientes.up.sql    (el cambio)
#   -> migrations/0001_crear_tabla_clientes.down.sql  (cómo deshacerlo)
marga commit crear tabla clientes         # automática: cambia tu base dev y Marga escribe el SQL
marga revisar                             # análisis de riesgo de lo que aún no envías

# 4. Aplicarla
marga status           # qué está aplicado y qué falta
marga up --dry-run     # ver el SQL sin ejecutarlo
marga up               # aplicar
marga down             # revertir la última
marga drift            # cambios hechos a mano en la base (fuera de Marga)
marga esquema [tabla]  # el esquema real, o el DDL de una tabla

# 5. Compartirla con el equipo
marga push             # sube tus migraciones al servidor
marga pull             # baja las de tus compañeros
marga log              # historial de la rama en el servidor

# 6. Trabajar en ramas (Marga sigue la rama de git)
git checkout -b feature/facturas   # marga up usa tienda__feature_facturas (copia de la de main)
marga commit crear facturas        # …cambias la base, commit, push (crea la rama en el servidor)
marga push
marga verificar                    # antes del PR: ¿se aplican desde cero y se revierten limpio?
git checkout main                  # marga up vuelve a usar tienda
git merge feature/facturas         # juntas en git (o con el PR)…
marga renumerar                    # …si las dos ramas crearon la misma versión
marga push                         # …y push fusiona también en el servidor: un solo merge
marga url --escribir .env          # que tu app use la base de la rama actual
marga ramas                        # las bases por rama: tamaño, último uso
marga ramas borrar feature/facturas
```

## `marga adoptar`: empezar con una base que ya existe

En un proyecto real la base casi nunca está vacía. `marga adoptar` toma el esquema
que ya tiene y lo convierte en la migración `0001`:

```powershell
marga init --crear "Mi app"
marga env add dev "postgres://usuario:clave@localhost:5432/miapp?sslmode=disable"
marga adoptar                  # o: marga adoptar "esquema heredado"
marga adoptar --simular        # ver qué escribiría, sin escribir nada
```

- Incluye tablas, índices, llaves, CHECK, tipos ENUM, funciones, procedimientos, vistas,
  triggers, y además los esquemas, extensiones y secuencias sueltas que use.
- Antes de escribir nada lo comprueba en una base temporal: aplica la 0001 sobre una base
  vacía, verifica que sale idéntica a la tuya, y que el DOWN la deja vacía otra vez.
  Si algo no cuadra se detiene y te dice qué; `--forzar` escribe la migración de todos
  modos para que la corrijas a mano.
- No toca tus datos: en esa base la 0001 queda marcada como aplicada.
- Solo se usa al empezar: si el proyecto ya tiene migraciones o la base ya tiene historial,
  se niega. `marga status`, `marga drift` y `marga commit` te lo sugieren cuando detectan
  una base con tablas y un proyecto sin migraciones.

Tus compañeros clonan el repo, apuntan `marga env add dev …` a una base vacía y
`marga up` les reconstruye todo.

## Qué guarda y dónde

| Archivo | ¿Va a git? | Contenido |
|---|---|---|
| `.marga/config.json` | sí | servidor, ID del proyecto, rama, motor, carpeta de migraciones |
| `.marga/remoto/<migración>` | sí | qué commit del servidor es cada migración local (un archivo por migración, para que git no choque al juntar ramas; antes era `.marga/remoto.json`) |
| `.marga/entornos.json` | **no** (`.marga/.gitignore`) | cadenas de conexión con contraseña |
| `.marga/local.json` | **no** | qué base usa cada rama de git en tus entornos personales |
| `.marga/snapshots/<entorno>/*.json` | **no** | esquema que dejó cada migración (lo usa `push`); las bases de rama usan `<entorno>@<base>/` |
| `migrations/*.sql` | sí | tus migraciones |
| `sql/**/*.sql` | sí | objetos repetibles: vistas, funciones… (se reaplican al cambiar) |
| `seeds/**/*.sql` | sí | datos de prueba para dev/local (`marga seed`) |
| `~/.marga/credenciales.json` | — | token de acceso por servidor (permisos 600). Tu contraseña nunca se guarda |
| tabla `marga_history` en **tu** BD | — | qué se aplicó, cuándo, cuánto tardó, quién y con qué checksum |
| tabla `marga_esquema` en **tu** BD | — | el esquema tal como lo dejó Marga (línea base para detectar drift) |
| tabla `marga_scripts` en **tu** BD | — | qué versión de cada repetible y seed se aplicó |

## Garantías

- **Cada migración corre en una transacción** junto con su registro en `marga_history`: si falla, no queda nada a medias.
  Para SQL que no puede ir en transacción (p. ej. `CREATE INDEX CONCURRENTLY`) agrega el comentario `-- marga:sin-transaccion`.
- **Bloqueo**: dos personas no pueden aplicar migraciones a la vez en la misma base.
- **Checksums**: si editas una migración que ya se aplicó, `status` lo marca y `up` se niega a seguir.
  La regla es la de git: lo publicado no se reescribe; crea una migración nueva.
- **Producción**: los entornos llamados `prod`/`produccion` exigen `--si` en `up` y `down`.
- **Errores legibles**: los errores de PostgreSQL y SQL Server muestran la línea del archivo donde
  ocurrieron (en MySQL, los de sintaxis).
- **En MySQL** el DDL (`CREATE`, `ALTER`, `DROP`) no se puede deshacer: ver [MySQL](#mysql).
  En SQL Server sí, como en PostgreSQL: ver [SQL Server](#sql-server).
- **Equipos**: si tú y un compañero crean la misma versión (p. ej. `0006`) sin saberlo, `push` te pide
  hacer `pull` primero y `pull` renumera **tu** migración sin enviar. Así todos tienen la misma numeración.

## Drift: cambios hechos fuera de Marga

Después de cada `up`/`down`, Marga guarda el esquema resultante en `marga_esquema`.
`marga status` lo compara con el esquema real y lista cualquier diferencia:

```
! 2 cambios hechos fuera de Marga en staging:
    + columna cupones.vence date
    + índice idx_pedidos_total en pedidos
```

El drift cubre tablas, columnas, llaves, índices y CHECK; y, en el esquema `public`, funciones y
procedimientos (identificados por su firma: `calcular_total(integer)` y `calcular_total(integer, date)`
son dos), vistas y vistas materializadas, triggers y tipos ENUM. Lo que pertenece a una extensión
(pgcrypto, postgis…) no cuenta.

Mientras haya drift, `up` y `down` no hacen nada (para no construir sobre algo desconocido).
Si los cambios son correctos: `marga drift --aceptar --env staging`. La primera vez que Marga ve
una base, toma su estado actual como línea base.

**Al actualizar desde una versión que solo seguía tablas:** la línea base guardada no tiene funciones,
vistas, triggers, ENUM ni CHECK (es `version: 1`). La primera vez que la nueva versión la lee, toma los
que ya hay en la base como punto de partida, sin reportarlos como drift, y lista cuáles incorporó.
Conviene correr `marga status` o `marga drift` en cada base **antes** de hacer cambios nuevos a mano:
si haces el cambio primero y después `marga commit`, ese objeto se incorpora y no entra en la migración
(Marga lo avisa).

## Entornos y la web

Cada `status`, `up`, `down` y `drift` envía al servidor el estado del entorno: qué tiene aplicado,
su esquema real y su drift. Con eso la web muestra la pestaña **Entornos** (aplicadas y pendientes
por entorno), el **diagrama ER real** en Esquema y en qué entornos está cada commit.

- `dev` y `local` son **personales**: se reportan como `dev@tu-usuario`, para no mezclar la base de cada quien.
- El resto (`staging`, `prod`…) son **compartidos**. Se puede forzar con `env add --personal` o `--compartido`.
- Si no hay sesión o el proyecto no está vinculado, simplemente no se reporta.

`marga up` también guarda el esquema que dejó cada migración; `marga push` lo usa para enviar el
DDL de los objetos que cambió (tablas, funciones, vistas, triggers, tipos). Por eso conviene aplicar
(`up`) antes de hacer `push`.

## `marga commit`: la migración se escribe sola

1. Cambia tu base de desarrollo como quieras (SQL, pgAdmin, DBeaver…).
2. `marga commit agregar telefono a clientes` compara la base con lo que dejó la última
   migración y escribe el `.up.sql` y el `.down.sql`. Como los cambios ya están en tu base,
   la migración queda registrada como aplicada ahí.
3. Revisa los archivos (sobre todo los avisos) y súbelos con `marga push`.

Genera tablas (incluidas `serial` e `IDENTITY`), columnas (tipo, NULL, DEFAULT), llave primaria,
llaves foráneas, índices y CHECK; funciones y procedimientos, vistas y vistas materializadas (con sus
índices), triggers y tipos ENUM.

**Renombres.** Para una base, renombrar se ve igual que borrar y crear, y así se perderían los datos en
los demás entornos. En una terminal, Marga pregunta cuando algo parece un renombre; en CI solo sugiere la
opción exacta. Nunca lo asume. También se lo puedes decir (la opción se puede repetir):

```
marga commit "renombrar telefono" --renombrar clientes.tel=telefono
marga commit "renombrar tabla" --renombrar clientes=personas
marga commit "renombrar estado" --renombrar tipo:estado.nuevo=creado     # valor de un ENUM
```

En MySQL y SQL Server no se puede renombrar una columna que usa un CHECK o una columna calculada (en SQL
Server tampoco si la usa un índice filtrado o algo con `SCHEMABINDING`): Marga lo dice y se escribe a mano.

**Índices sin bloquear (PostgreSQL).** `marga commit "indice por correo" --concurrente` escribe
`CREATE INDEX CONCURRENTLY` fuera de una transacción. Solo si el índice es el único cambio.

**El orden.** PostgreSQL no deja cambiar el tipo de una columna que usa una vista, ni borrar una
función que usa un trigger. Marga lee las dependencias (`pg_depend`) y escribe el SQL así:

1. quita los triggers afectados;
2. quita las vistas dependientes, las más externas primero;
3. cambia tipos, funciones y tablas;
4. vuelve a crear las vistas, las más internas primero;
5. vuelve a crear los triggers.

El DOWN hace exactamente lo inverso. Detalles:

- **Funciones:** `CREATE OR REPLACE` si no cambian los argumentos ni el tipo de retorno; si cambian,
  `DROP` + `CREATE` (y se recrean las vistas y triggers que la usan). El archivo empieza con
  `SET LOCAL check_function_bodies = off` (como `pg_dump`): el cuerpo puede usar tablas creadas más abajo.
- **Vistas:** una vista se quita y se vuelve a crear si cambia ella, o algo de lo que depende (una
  columna que cambia de tipo o desaparece, una función que se recrea, otra vista). Pierde sus `GRANT`.
- **ENUM:** agregar valores usa `ADD VALUE … BEFORE …`, en su lugar. Quitar o reordenar valores recrea el
  tipo y convierte las columnas que lo usan (reescribe esas tablas). Si alguna fila todavía tiene un valor
  que se quita, la migración falla y se deshace completa: actualiza esas filas antes.
- **Fuera de alcance por ahora:** secuencias sueltas, extensiones y esquemas distintos de `public`
  (las tablas de otros esquemas sí se siguen, como antes).

**Comentarios, permisos, seguridad por filas, dominios y particiones.** `commit`, `drift`, `adoptar` y
`esquema` también los siguen:

| | PostgreSQL | MySQL | SQL Server |
|---|---|---|---|
| Comentarios | tablas, columnas, vistas, funciones, dominios | tablas y columnas | tablas, columnas y vistas (`MS_Description`) |
| Permisos | tablas, columnas, vistas, funciones y secuencias de sus columnas | tablas, columnas y vistas | los dados a **roles** (`GRANT` y `DENY`) sobre tablas, vistas, funciones y procedimientos |
| Seguridad por filas (RLS) | políticas, `ENABLE` y `FORCE` | no existe | `SECURITY POLICY` |
| Dominios | `CREATE DOMAIN` | no existen | tipos alias (`CREATE TYPE … FROM`) |
| Particiones | `PARTITION BY`, `PARTITION OF`, unir y separar | `PARTITION BY` | funciones y esquemas de partición, y las tablas creadas sobre ellos |

- **Roles y usuarios:** en PostgreSQL y MySQL Marga no los crea; deben existir en cada entorno, y la
  migración falla con un mensaje claro si falta uno. En SQL Server los roles son de cada base, así que se
  crean si faltan (vacíos). Los permisos del dueño, los de toda la base y los de un esquema no se siguen.
- Una vista o función que se tiene que rehacer **recupera sus permisos y su comentario**.
- **Particiones en PostgreSQL:** separar una partición (`DETACH`) conserva sus datos. No se puede particionar
  una tabla que ya existe ni cambiar su llave de partición: Marga lo avisa y se hace a mano. Si otro programa
  crea particiones (pg_partman), `drift` las mostrará.
- **Particiones en MySQL:** cualquier cambio reescribe la tabla completa.
- `revisar` avisa si una migración desactiva RLS, borra una política o da permisos a `PUBLIC`.
- Cambiar el tipo base de un dominio se hace a mano.

En **SQL Server** también se siguen las secuencias, los sinónimos y los tipos de tabla (`CREATE TYPE … AS TABLE`):

- Para cambiar un tipo de tabla, Marga quita y vuelve a crear los procedimientos y funciones que lo reciben.
- Una secuencia nunca se reinicia sola en otros entornos, porque podría repetir números: Marga lo avisa.
- Agregar o quitar límites de una función de partición usa `SPLIT` y `MERGE`. Particionar una tabla que ya
  existe, o cambiar sus grupos de archivos, se hace a mano.
- Una política de seguridad se quita y se vuelve a crear cuando cambia algo que usa.

## Análisis de riesgo

`marga revisar`, `marga up` y la web avisan del SQL peligroso: `DROP TABLE`/`DROP COLUMN`,
`NOT NULL` sin `DEFAULT` en tablas existentes, cambios de tipo, `SET NOT NULL`, índices sin
`CONCURRENTLY`, llaves foráneas sin `NOT VALID`, renombres, `DELETE`/`UPDATE` sin `WHERE`,
`CONCURRENTLY` sin `-- marga:sin-transaccion`, y migraciones sin `DOWN`. Y en funciones, vistas y tipos:
`DROP FUNCTION` de una función que ejecuta un trigger (o con `CASCADE`), `DROP VIEW` (o solo un aviso
bajo si la misma migración la vuelve a crear), quitar o renombrar un valor de un ENUM, y funciones
`SECURITY DEFINER` sin `SET search_path` (un agujero de seguridad clásico). El SQL dentro del cuerpo
de una función (`$$ … $$`, `$function$ … $function$`) no cuenta.

## Dónde se escribe el SQL

Todo el SQL vive en tu proyecto (va a git) y se prueba en tu base de desarrollo, que en
cada rama es una copia propia. Hay cuatro tipos de archivo:

| Qué | Dónde | Cómo se crea | Cuándo se ejecuta |
|---|---|---|---|
| Migración: un cambio, una vez | `migrations/0007_….up.sql` + `.down.sql` | `marga new …` o `marga commit …` | `marga up`, una sola vez por base |
| Objeto repetible: una vista o función completa | `sql/vistas/ventas.sql` | `marga new --repetible vistas/ventas` | `marga up`, cada vez que el archivo cambia |
| Datos de prueba | `seeds/0001_clientes.sql` | `marga new --seed clientes` | `marga seed`, solo en dev/local |
| SQL para probar | donde quieras, o `-c "…"` | — | `marga sql`: se deshace al terminar |

### Objetos repetibles (`sql/`)

`marga commit` ya genera vistas y funciones, pero si prefieres, escribe el objeto **completo** en
un archivo de `sql/` (`CREATE OR REPLACE VIEW …`) y edítalo ahí cada vez, en lugar de crear una
migración por cada ajuste. Aplicar un repetible actualiza la línea base, así que no se cuela en el
siguiente `marga commit`. `marga up` aplica primero las
migraciones y después los repetibles nuevos o cambiados, cada uno en su transacción.

- Se aplican en orden alfabético de ruta: si uno depende de otro, numéralos (`01_funciones/…`, `02_vistas/…`).
- `marga status` muestra cuáles están al día, cuáles cambiaron y cuáles son nuevos; `up --dry-run` muestra su SQL.
- Si borras el archivo, el objeto **sigue en la base**: Marga avisa y deja de seguirlo. Quítalo con una migración (`DROP VIEW …`).
- Viajan con git, y `marga push` envía además su contenido al servidor: la pestaña **Repetibles** de la web
  muestra los de cada rama, qué cambió desde la última versión aprobada y su análisis de riesgo.
- En entornos que requieren aprobación, `marga up` solo los aplica si otra persona aprobó **esa versión** del
  archivo. Si lo editas después, hay que aprobarlo de nuevo; una versión ya aprobada vale en cualquier rama.

### Datos de prueba (`seeds/`)

`marga seed` ejecuta los archivos de `seeds/` en tu base personal (la de tu rama), nunca en
`staging` ni `prod`. Útil cuando una rama se creó con `--vacia` y quedó sin datos.

- Cada seed corre una vez por base. Si lo editas no se repite solo (duplicaría datos):
  `marga seed 0001_clientes.sql` lo fuerza, `marga seed --todo` corre todos otra vez.
- Primero aplica las migraciones (`marga up`): los seeds esperan el esquema completo.

### Probar SQL sin compromiso (`marga sql`)

```
marga sql -c "SELECT * FROM clientes LIMIT 5"
marga sql -c "DELETE FROM clientes WHERE id = 3"     # ves qué pasa; al final se deshace
marga sql prueba.sql                                  # un archivo, una o varias sentencias
marga sql                                             # consola (abajo)
marga sql -c "ALTER TABLE clientes ADD COLUMN rfc text" --guardar
```

Todo corre en una transacción que se **deshace** al final, así que puedes probar un `ALTER` o un
`DELETE` y ver el resultado sin cambiar nada. Con `--guardar` los cambios se quedan; si cambiaste
tablas, conviértelos en migración con `marga commit`. En un entorno compartido, `--guardar` pide `--si`.

**La consola** (`marga sql` sin `-c` ni archivo):

| Tecla o comando | Qué hace |
|---|---|
| Enter | ejecuta si la sentencia termina en `;`; si no, agrega una línea |
| ↑ ↓ | historial (se guarda entre sesiones en `~/.marga/historial_sql.jsonl`) |
| Tab | completa tablas, columnas, vistas, funciones, tipos y palabras clave |
| (al escribir) | el SQL se colorea mientras lo escribes, con el mismo tema que `marga ui` |
| Ctrl+C | borra lo escrito; con la línea vacía, sale |
| `\d` · `\d NOMBRE` | lista los objetos de la base · muestra el DDL de uno |
| `\e` | abre la última sentencia en tu editor; al guardar vuelve a la consola para ejecutarla |
| `\i ARCHIVO` | ejecuta un archivo `.sql` |
| `\?` · `\q` | ayuda · salir |

Con la entrada redirigida (`Get-Content x.sql | marga sql`) lee línea por línea, sin editor.

## Juntar ramas: un solo merge

El merge lo haces en git (o con el botón del PR). Marga se adapta:

1. **Versiones repetidas.** Si tú y un compañero crearon una `0007` en ramas distintas, al juntarlas quedan
   dos archivos `0007` y Marga se detiene. `marga renumerar` deja la versión a la que ya estaba en la rama
   principal (en el servidor, o en git antes de juntar) y mueve las demás al final. `--simular` muestra
   el cambio sin hacerlo. Si ya habías aplicado la que se movió, `marga up` solo actualiza el historial.
2. **El servidor.** En la rama principal, `marga push` nota que las migraciones nuevas ya existen en otra rama
   del servidor (es la que juntaste en git) y la **fusiona en el servidor** en vez de subirlas como commits
   nuevos. Si el servidor las renumera, renombra tus archivos para que coincidan. Si ambas ramas tocaron
   los mismos objetos (la misma tabla, función, vista, trigger o tipo) se detiene: revisa con `marga verificar` y repite con `marga push --forzar`.
3. Haz commit en git de los archivos que se hayan renombrado.

`.marga/remoto/` guarda un archivo por migración (antes era un solo `remoto.json`), así dos ramas que
enviaron migraciones distintas no chocan en git al juntarse.

`marga merge` sigue existiendo para fusionar en el servidor a mano.

## `marga verificar`: ¿estas migraciones funcionan?

Crea una base vacía y temporal y en ella:

1. aplica cada migración desde cero, en orden;
2. revierte cada una, de la última a la primera, y comprueba que el `DOWN` deja la base **exactamente**
   como estaba antes de esa migración (si un `DOWN` olvida quitar una columna, lo dice);
3. las vuelve a aplicar todas;
4. aplica los objetos repetibles (dos veces: deben usar `CREATE OR REPLACE`) y, con `--seeds`, los seeds.

Al terminar borra la base y, si algo falló, sale con error. La base se crea en el servidor de `--url`,
de `MARGA_VERIFICAR_URL` o de tu entorno `dev`; el usuario necesita `CREATEDB`.
Una migración sin `DOWN` es un error, salvo con `--permitir-sin-down`.

En CI, en cada PR (GitHub Actions):

```yaml
jobs:
  migraciones:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:16
        env: { POSTGRES_PASSWORD: postgres }
        ports: ["5432:5432"]
        options: --health-cmd pg_isready --health-interval 5s --health-retries 10
    steps:
      - uses: actions/checkout@v4
      - run: curl -sL <url del release de marga> | tar xz   # o descárgalo como prefieras
      - run: ./marga verificar --seeds
        env:
          MARGA_VERIFICAR_URL: postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable
```

## `marga sandbox`: una base virtual para probar antes de subir

Como un contenedor desechable, pero para tu esquema: una base **aislada y temporal** donde
haces cambios sin tocar `dev`. Si todo funciona la aceptas; si no, la descartas. En los dos
casos la base virtual se destruye. Funciona con PostgreSQL, MySQL y SQL Server.

```
marga sandbox crear                        # base nueva con las migraciones que ya tiene dev
marga commit --env sandbox "agregar rfc"   # cambia la base virtual (marga sql -e sandbox) y genera la migración
marga sandbox probar                       # aplica, revierte y vuelve a aplicar; revisa el riesgo
marga sandbox aceptar                      # prueba, aplica en dev y destruye el sandbox
marga sandbox descartar                    # destruye el sandbox sin dejar rastro
```

- **Lo que se acepta es la migración**, es decir los archivos de `migrations/`, no la base
  virtual. El sandbox se crea **sin datos**: se arma aplicando las migraciones del entorno de
  origen (y los objetos repetibles de `sql/`). Con `--seeds` también carga `seeds/`.
- `crear` toma las migraciones aplicadas en el entorno de origen (`--env`, por defecto `dev`). Las
  que estén **pendientes** ahí cuentan como nuevas, así que también sirve para probar lo que
  trajiste con `pull` antes de hacer `marga up`.
- El sandbox es un entorno más, llamado `sandbox`: funcionan `commit`, `up`, `down`, `status`,
  `drift`, `sql` y `esquema` con `--env sandbox`. Sin `--env`, Marga sigue usando `dev`. Nunca
  se reporta al servidor.
- `probar`: (1) aplica lo pendiente, (2) revisa el riesgo, (3) revierte todo lo nuevo y comprueba
  que la base queda **idéntica** a como se creó el sandbox, (4) lo vuelve a aplicar y comprueba que
  el esquema es el mismo. Sale con error si algo falla (también por riesgo ALTO, salvo
  `--permitir-riesgo`).
- `aceptar` corre `probar` (se salta con `--sin-probar`), aplica las migraciones nuevas en el
  entorno de origen y destruye el sandbox. Si el origen es compartido o de producción **no lo toca**:
  te dice el `marga up` que falta. `--sin-aplicar` solo destruye; `--push` ejecuta `marga push` al final.
  Si las pruebas fallan no se acepta nada y el sandbox sigue ahí.
- `descartar` borra la base y el entorno. Las migraciones que generaste quedan en `migrations/`
  (git las puede deshacer); con `--borrar-migraciones` también se borran.
- `limpiar` borra las bases `marga_sbx_*` que hayan quedado huérfanas en el servidor (por ejemplo si
  se cerró la terminal a la mitad de `crear`). `--simular` solo las lista.
- Si cambiaste el sandbox y no hiciste `marga commit`, `probar` y `aceptar` se detienen: esos cambios se
  perderían. `aceptar` también se detiene si `dev` tiene drift.
- Solo hay un sandbox a la vez; `marga sandbox` sin subcomando muestra el estado.
- Necesita permiso para crear bases en el servidor, igual que `marga verificar`
  (PostgreSQL `CREATEDB`, MySQL `CREATE`/`DROP`, SQL Server `dbcreator`).
- Con MySQL, que no deshace el DDL, un `down` que falla deja el sandbox a medias: no importa, es
  desechable; es justo el momento de enterarse.

## Una base de datos por rama

Cambiar de rama en git también cambia tu base de desarrollo, como cambia el código.
Puedes romper `feature/facturas` sin tocar `main`.

- **Marga sigue la rama de git**: base de datos, `push`, `pull` y `log` usan la rama actual.
  `push` crea la rama en el servidor si no existe (desde la rama de la que saliste en git, o main).
  `marga checkout` queda solo para proyectos sin git.
- **Solo los entornos personales** (`dev`, `local`) se ramifican. `staging` y `prod` nunca.
- La rama principal (`main`, o `master`) usa la base de la cadena de conexión. Cada otra rama usa
  `<base>__<rama>` (máximo 63 caracteres; si no cabe se recorta y lleva un hash corto).
- **La primera vez que usas una rama** (`marga up`, `status`…) Marga crea su base como copia, con datos,
  de la base de la rama de la que saliste. Funciona en los tres motores:
  - **PostgreSQL**: `CREATE DATABASE … TEMPLATE`, tarda segundos.
  - **MySQL**: copia tabla por tabla dentro del servidor (una base grande tarda), con rutinas, vistas,
    triggers y permisos de tablas. Los eventos programados no se copian, para que no corran dos veces.
  - **SQL Server**: `BACKUP … COPY_ONLY` y `RESTORE` con otro nombre. El usuario necesita permiso para
    respaldar la base y el rol `dbcreator`. El respaldo se borra al terminar si se puede (SQL Server 2019+
    y `sysadmin`); si no, la siguiente copia lo sobrescribe. Azure SQL Database no lo permite: usa `--vacia`.

  `--vacia` la crea vacía y aplica todas las migraciones desde cero.
- **Base ocupada** (solo PostgreSQL): no deja copiar una base si alguien está conectado (pgAdmin, tu app).
  Marga dice quién está conectado; cierra esas conexiones o usa `marga up --vacia`.
- **Rama nacida de un main más viejo**: si la base de origen tiene migraciones que la rama no conoce,
  la copia tendría un historial roto. Marga lo detecta y crea la base vacía.
- Las **snapshots** y la **línea base del drift** van por base, no por entorno.
- En la web, el entorno aparece como **dev@zara · feature/facturas** y sus pendientes se cuentan
  contra esa rama del servidor.

```
marga ramas                          lista las bases por rama: tamaño, último uso
marga ramas borrar feature/facturas  borra la base de esa rama (--forzar si alguien está conectado)
marga ramas reiniciar                vuelve a crear la base de la rama actual (--vacia, --desde main)
marga ramas limpiar                  borra las bases de ramas que ya no existen en git (--simular)
```

**Que tu app también cambie de base**: Marga cambia la base con la que trabaja Marga, pero tu app
usa su propia cadena de conexión. `marga url` imprime la de la base de tu rama (y la crea si falta):

```
DATABASE_URL=$(marga url) npm run dev          # bash / zsh
$env:DATABASE_URL = marga url; dotnet run      # PowerShell
marga url --escribir .env                      # actualiza DATABASE_URL=… en .env (--variable PG_URL para otro nombre)
```

Solo la URL va a la salida estándar; los avisos van a la de errores.

**Seguridad al borrar**: Marga marca cada base que crea (`COMMENT ON DATABASE` en PostgreSQL, la tabla
`marga_rama` en MySQL, la propiedad extendida `marga_rama` en SQL Server)
y solo borra bases con esa marca. Nunca puede borrar tu base principal por error.

## Ramas y fusión

La historia de una base es lineal (las migraciones se aplican en orden), así que `marga merge`:

- si el destino no avanzó → **fast-forward**;
- si avanzó → **copia** las migraciones encima; si su número ya existe en el destino, las **renumera**;
- si ambas ramas tocaron el mismo objeto (tabla, función, vista, trigger o tipo) → **conflicto** (no fusiona
  salvo `--forzar`). Las funciones se comparan por nombre: dos sobrecargas cuentan como el mismo objeto.

La identidad de una migración es su **SQL** (checksum), no su número. Cuando una migración
que ya aplicaste cambia de número al fusionar, `marga pull` renombra tu archivo y `marga up`
actualiza `marga_history` sin volver a ejecutarla (`status` la muestra como `↻ renumerada`).

## Revisiones (entornos protegidos)

En la web, un admin puede marcar un entorno (p. ej. `prod`) como **Requiere aprobación**.
Entonces `marga up` en ese entorno solo aplica lo que está en el servidor y que **otra persona**
aprobó: las migraciones en *Commits → Revisiones* y los objetos de `sql/` en *Repetibles* (nadie
puede aprobar lo suyo). Si falta algo por aprobar, no se aplica nada y `marga up` dice qué es.

## En CI (GitHub Actions, GitLab…)

En CI no hace falta `marga login`: crea un token en la web (**Cuenta → Tokens de acceso**),
guárdalo como secreto y pásalo en `MARGA_TOKEN`. La URL de la base también puede venir de una variable:

```bash
export MARGA_TOKEN=marga_pat_...                  # secreto del CI
marga env add prod '$DATABASE_URL'                # se guarda el nombre; la URL se lee al ejecutar
marga up --env prod --si
```

| Variable | Para qué |
|---|---|
| `MARGA_TOKEN` | token de acceso personal; reemplaza a `marga login` |
| `MARGA_SERVIDOR` | servidor por defecto cuando no hay proyecto (en lugar de `http://localhost:8080`) |
| `MARGA_PASSWORD` | contraseña para `marga login` sin teclado |
| `MARGA_NO_INTERACTIVO` | `marga init` no pregunta nada (igual que en CI) |
| `MARGA_SIN_AVISO_VERSION` | `marga version` no consulta si hay una versión nueva |
| `EDITOR` / `VISUAL` | editor para `e` en `marga ui` y `\e` en `marga sql` (p. ej. `code --wait`, `nvim`) |

## MySQL

Todo lo de esta guía funciona igual con MySQL 8.0 (`commit`, `up`, `down`, `status`,
`drift`, `esquema`, `adoptar`, `verificar`, `revisar`, repetibles, seeds y `marga sql`).
La cadena puede ir en cualquiera de las dos formas comunes;
Marga reconoce el motor por ella:

```
marga env add dev "mysql://usuario:clave@localhost:3306/tienda"
marga env add dev "usuario:clave@tcp(localhost:3306)/tienda"
```

Lo que cambia respecto a PostgreSQL:

- **El DDL no se deshace.** En MySQL cada `CREATE`, `ALTER` o `DROP` confirma la transacción.
  Si una migración falla en la tercera sentencia, las dos primeras ya quedaron aplicadas:
  Marga lo dice al fallar (*la que falló pudo quedar a medias*) y sugiere `marga drift` para ver
  qué quedó. Por eso en MySQL conviene más que nunca correr `marga verificar` antes de un PR.
  Los cambios de datos (`INSERT`, `UPDATE`, `DELETE`) sí se deshacen.
- **`marga sql` no prueba DDL.** Sin `--guardar` se niega a ejecutar un `CREATE`, `ALTER` o
  `DROP` (no podría deshacerlo); las consultas y los cambios de datos sí se prueban y se deshacen.
- **`DELIMITER` funciona.** Los procedimientos, funciones y triggers se pueden escribir como en
  Workbench o en el cliente `mysql`, con `DELIMITER $$ … $$`. Marga lo interpreta al aplicar, y
  `commit`/`adoptar` los escriben así, para que el archivo también sirva fuera de Marga.
- **Sin `DEFINER`.** `commit` y `adoptar` quitan el `DEFINER=usuario@host` de rutinas y triggers:
  depende de quién los creó y en otro servidor ese usuario puede no existir.
- **Vistas portables.** MySQL guarda las vistas con el nombre de la base (`` `tienda`.`clientes` ``);
  Marga lo quita para que la migración sirva en cualquier base.
- **El análisis de riesgo es el de MySQL**: no sugiere `CONCURRENTLY` (MySQL 8 crea índices sin
  bloquear escrituras) y sí avisa que `MODIFY COLUMN` y las llaves foráneas nuevas copian la tabla.
- **Permisos**: `verificar` y `adoptar` crean una base temporal; el usuario necesita `CREATE` y `DROP`
  (`GRANT CREATE, DROP ON *.* TO usuario`). Para leer rutinas y vistas ajenas, `SHOW_ROUTINE` y `SHOW VIEW`.

No se probó con MariaDB (su `information_schema` tiene diferencias).

## SQL Server

Todo lo de esta guía funciona igual con SQL Server 2017 o posterior y Azure SQL (`commit`, `up`,
`down`, `status`, `drift`, `esquema`, `adoptar`, `verificar`, `revisar`, repetibles, seeds y
`marga sql` y bases por rama; en Azure SQL, estas solo con `--vacia`). Marga reconoce el motor por la cadena, en cualquiera de
las formas del driver de Microsoft:

```
marga env add dev "sqlserver://sa:Clave123@localhost:1433?database=tienda"
marga env add dev "sqlserver://sa:Clave123@localhost/SQLEXPRESS?database=tienda"
marga env add dev "server=localhost,1433;user id=sa;password=Clave123;database=tienda"
```

En la URL, la ruta (`/SQLEXPRESS`) es la **instancia**, no la base: la base va en `?database=`.
En un servidor de desarrollo con certificado propio agrega `&encrypt=disable` (o
`TrustServerCertificate=true` en la forma `server=…`).

Lo que conviene saber:

- **El DDL sí se deshace.** Como en PostgreSQL, cada migración va completa o no va: si falla la
  tercera sentencia, las dos primeras se deshacen. Marga activa `XACT_ABORT` para que el primer
  error detenga el lote. Lo que SQL Server no permite en una transacción (`CREATE DATABASE`, un
  índice `FULLTEXT`…) necesita `-- marga:sin-transaccion`.
- **`GO` funciona.** `CREATE VIEW`, `FUNCTION`, `PROCEDURE` y `TRIGGER` tienen que ir solos en su
  lote: sepáralos con una línea `GO`, como en SSMS o `sqlcmd` (`GO 3` repite el lote). Marga lo
  interpreta al aplicar, y `commit`/`adoptar` escriben así los archivos, para que también sirvan
  fuera de Marga. Los errores dicen la línea del archivo, no la del lote.
- **Restricciones sin nombre.** SQL Server inventa un nombre distinto en cada base para las
  `PRIMARY KEY`, `UNIQUE`, `CHECK`, `FOREIGN KEY` y `DEFAULT` sin nombre (`PK__clientes__3213E83F…`).
  Marga no guarda esos nombres: los compara por su definición y, para quitarlos, el SQL que genera
  los busca en el catálogo por tabla y columnas. Así la misma migración sirve en todas las bases.
  Los `DEFAULT` siempre se tratan así (aunque tengan nombre).
- **Lo que obliga a rehacer cosas.** `ALTER COLUMN` falla si un índice, una llave, un `CHECK`, un
  `DEFAULT` o una columna calculada usa la columna: `commit` los quita antes y los vuelve a poner
  después, en orden. Si cambia una vista o función, también rehace las que dependen de ella (por si
  usan `SCHEMABINDING`). El `IDENTITY` de una columna existente no se puede cambiar con `ALTER COLUMN`:
  `commit` lo avisa y deja un comentario para hacerlo a mano.
- **Esquemas.** Los objetos de `dbo` se nombran sin esquema (`clientes`); los demás, con él
  (`ventas.pedidos`). `commit` y `adoptar` crean los esquemas que hagan falta (no los borran en el DOWN).
- **`marga sql` prueba DDL**, como en PostgreSQL: el `ALTER` se deshace al terminar. También
  entiende `GO`: en un archivo o con `-c` separa lotes, y en la Consola una línea `GO` ejecuta lo
  escrito (útil para un `CREATE PROCEDURE` con `;` adentro: mientras un `BEGIN` no tenga su `END`,
  el `;` no lo ejecuta). La Consola resalta las palabras, tipos, `@variables` y `[nombres]` de T-SQL.
- **El análisis de riesgo es el de SQL Server**: para índices en tablas grandes sugiere
  `WITH (ONLINE = ON)` y para llaves foráneas `WITH NOCHECK` + `WITH CHECK CHECK CONSTRAINT`.
- **Permisos**: `verificar` y `adoptar` crean una base temporal; el usuario necesita el rol
  `dbcreator`. Para leer vistas, funciones y triggers ajenos, `VIEW DEFINITION`. Los módulos
  cifrados (`WITH ENCRYPTION`) no se pueden leer.

No sigue (todavía): índices XML, espaciales y
`FULLTEXT`, tablas temporales (`SYSTEM_VERSIONING`) ni el orden de los triggers (`sp_settriggerorder`).
Si la llave primaria es `NONCLUSTERED` y la tabla no tiene otro índice agrupado, al recrearla
queda agrupada.

## Limitaciones actuales

- Aplicar migraciones: PostgreSQL, MySQL y SQL Server.
- `marga checkout` solo existe para proyectos sin git; con git, Marga sigue la rama de git.
- Las bases por rama solo existen en entornos personales.
- Cada motor vive en `internal/datos/motor/<motor>/` detrás de la interfaz `Motor`;
  agregar SQLite es implementar esa interfaz (como `motor/sqlserver`).
