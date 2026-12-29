import { execFile, spawn } from 'node:child_process';
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test as base, expect, CLAVE } from '../apoyo.js';

const ejecutable = resolve('.salida', process.platform === 'win32' ? 'marga.exe' : 'marga');

/** Un proyecto en una carpeta nueva y la app corriendo sobre él. */
const test = base.extend({
  app: async ({ page, request }, usar) => {
    const dir = await mkdtemp(join(tmpdir(), 'marga-app-'));
    const carpeta = join(dir, 'tienda');
    await mkdir(carpeta);
    const env = { ...process.env, HOME: dir, USERPROFILE: dir, APPDATA: dir, MARGA_NO_INTERACTIVO: '1' };
    const nuevaBase = async () => (await (await request.post('/_pruebas/base')).json()).url;
    const app = {
      dir, carpeta, nuevaBase,
      marga: (...args) => new Promise((bien, mal) => execFile(ejecutable, args, { cwd: carpeta, env }, (e, out, err) => e ? mal(new Error(out + err)) : bien(out))),
      sql: async (url, q) => (await request.post('/_pruebas/consulta', { data: { url, sql: q } })).json(),
      escribir: async (ruta, texto) => { await mkdir(join(carpeta, ruta, '..'), { recursive: true }); await writeFile(join(carpeta, ruta), texto); },
      leer: (ruta) => readFile(join(carpeta, ruta), 'utf8'),
      async abrir() {
        const p = spawn(ejecutable, ['desktop', '--sin-abrir', '--puerto', '0'], { cwd: carpeta, env });
        app.proceso = p;
        app.url = await new Promise((bien, mal) => {
          let s = '';
          p.stdout.on('data', d => { s += d; const m = s.match(/http:\S+/); if (m) bien(m[0]); });
          p.on('exit', () => mal(new Error('la app se cerró: ' + s)));
        });
        await page.goto(app.url);
      },
      async conProyecto() {
        await app.marga('init', '--local', '--nombre', 'Tienda');
        app.dev = await nuevaBase();
        app.prod = await nuevaBase();
        await app.marga('env', 'add', 'dev', app.dev);
        await app.marga('env', 'add', 'prod', app.prod);
        await app.escribir('migrations/0001_crear_clientes.up.sql', 'CREATE TABLE clientes (id serial PRIMARY KEY, nombre text, email text);\n');
        await app.escribir('migrations/0001_crear_clientes.down.sql', 'DROP TABLE clientes;\n');
        await app.marga('up', '--env', 'dev');
        await app.abrir();
      },
    };
    await usar(app);
    if (app.proceso) {
      const fin = new Promise(r => app.proceso.on('exit', r));
      app.proceso.kill();
      await fin;
    }
    await rm(dir, { recursive: true, force: true });
  },
});

const escribirSQL = async (page, texto) => {
  await page.locator('.cm-content').click();
  await page.keyboard.press('ControlOrMeta+a');
  await page.keyboard.insertText(texto);
};
const enBase = (page, n) => page.locator(`[data-base="${n}"]`);
const estado = (page) => page.getByRole('region', { name: 'Estado' });
const resultado = (page) => page.locator('.resultado');

test('del editor a una migración aplicada en prod', async ({ page, app }) => {
  test.slow();
  await app.conProyecto();
  await expect(estado(page)).toContainText('Al día');

  // Probar no cambia nada; guardar sí.
  await page.getByRole('button', { name: 'Editor', exact: true }).click();
  const cambio = 'ALTER TABLE clientes RENAME COLUMN email TO correo;';
  await escribirSQL(page, cambio);
  await page.keyboard.press('ControlOrMeta+Enter');
  await expect(resultado(page)).toContainText('Se deshizo: dev no cambió');
  await expect(enBase(page, 'dev')).toHaveAttribute('title', 'Al día');
  await page.getByLabel('Guardar en la base').check();
  await page.getByRole('button', { name: 'Ejecutar' }).click();
  await expect(resultado(page)).toContainText('Guardado en dev');
  await expect(enBase(page, 'dev')).toHaveAttribute('title', '2 cambios a mano');

  // El renombre cambia el SQL que se va a escribir.
  await page.getByRole('button', { name: 'Cambios', exact: true }).click();
  const previa = page.locator('.previa');
  await expect(previa).toContainText('DROP COLUMN email');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Hiciste 2 cambios en dev');
  await expect(page.locator('.frases')).toContainText('Agregaste la columna correo en clientes');
  await page.getByLabel('columna clientes.email → correo').check();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Renombraste la columna email a correo en clientes');
  await expect(page.getByLabel('¿Qué cambiaste?'), 'el nombre se sugiere').toHaveValue('renombrar email a correo en clientes');
  await expect(previa).toContainText('RENAME COLUMN email TO correo');
  await expect(previa).not.toContainText('DROP COLUMN');
  await page.getByLabel('¿Qué cambiaste?').fill('renombrar email a correo');
  await page.getByRole('button', { name: 'Volver a comparar' }).click();
  await expect(page.getByLabel('¿Qué cambiaste?'), 'lo escrito se respeta').toHaveValue('renombrar email a correo');
  await page.getByRole('button', { name: 'Crear la migración 2' }).click();
  await expect(page.getByRole('tab', { name: '0002_renombrar_email_a_correo.up.sql' })).toBeVisible();
  await expect(page.locator('.nota')).toContainText('ya está aplicada en dev');
  expect(await app.leer('migrations/0002_renombrar_email_a_correo.up.sql')).toContain('RENAME COLUMN email TO correo');

  // En prod se confirma con su nombre.
  await page.getByRole('button', { name: 'Bases', exact: true }).click();
  await enBase(page, 'prod').click();
  await expect(estado(page)).toContainText('2 cambios por aplicar');
  await page.getByRole('button', { name: 'Ver el SQL' }).click();
  await expect(page.locator('.salida')).toContainText('RENAME COLUMN email TO correo');
  await page.getByRole('button', { name: 'Aplicar 2' }).click();
  await page.getByLabel(/para confirmar/).fill('dev');
  await page.getByRole('button', { name: 'Sí, hacerlo' }).click();
  await expect(page.getByRole('alert')).toHaveText('Escribe prod tal cual');
  expect(await app.sql(app.prod, "SELECT to_regclass('clientes')::text")).toBe('');
  await page.getByLabel(/para confirmar/).fill('prod');
  await page.getByRole('button', { name: 'Sí, hacerlo' }).click();
  await expect(estado(page)).toContainText('Al día');
  expect(await app.sql(app.prod, "SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name = 'clientes'")).toBe('id,nombre,correo');

  // Y se puede revertir en la propia.
  await enBase(page, 'dev').click();
  await page.getByRole('button', { name: 'Revertir la última' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Revertir' }).click();
  await expect(estado(page)).toContainText('1 cambio por aplicar');
});

test('editor: autocompletado, tablas, errores y solo lectura en prod', async ({ page, app }) => {
  await app.conProyecto();
  await app.sql(app.dev, "INSERT INTO clientes (nombre) VALUES ('<img src=x onerror=alert(1)>'), (NULL)").catch(() => {});
  await page.getByRole('button', { name: 'Editor', exact: true }).click();
  await page.getByRole('tab', { name: 'Tablas' }).click();
  await page.getByRole('button', { name: '+ clientes' }).click();
  await page.getByRole('button', { name: 'Ver datos' }).click();
  const tabla = page.locator('table.datos');
  await expect(tabla.getByRole('columnheader', { name: 'email' })).toBeVisible();
  await expect(tabla).toContainText('<img src=x onerror=alert(1)>');
  await expect(tabla.locator('.nulo').first()).toHaveText('NULL');

  await page.locator('.cm-content').click();
  await page.keyboard.press('ControlOrMeta+a');
  await page.keyboard.type('SELECT cli');
  await expect(page.locator('.cm-tooltip-autocomplete')).toContainText('clientes');
  await page.keyboard.press('Escape');

  await escribirSQL(page, 'SELECT 1;\nSELECT * FROM no_existe;');
  await page.keyboard.press('ControlOrMeta+Enter');
  await expect(resultado(page).getByRole('alert')).toContainText('no_existe');
  await page.getByRole('button', { name: 'Ir a la línea 2' }).click();
  await expect(page.locator('.cm-activeLine')).toContainText('no_existe');

  await escribirSQL(page, 'SELECT pg_sleep(30);');
  await page.keyboard.press('ControlOrMeta+Enter');
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await expect(resultado(page)).toContainText('Cancelada');

  await enBase(page, 'prod').click();
  await expect(page.locator('.barra')).toContainText('solo lectura');
  await expect(page.getByLabel('Guardar en la base')).toHaveCount(0);
  await escribirSQL(page, 'CREATE TABLE x (n int);');
  await page.keyboard.press('ControlOrMeta+Enter');
  await expect(resultado(page).getByRole('alert')).toBeVisible();
  expect(await app.sql(app.prod, "SELECT to_regclass('x')::text")).toBe('');
});

test('archivos: crear, guardar y no pisar cambios de otro programa', async ({ page, app }) => {
  await app.conProyecto();
  await page.getByRole('button', { name: 'Editor', exact: true }).click();
  await page.getByRole('button', { name: 'Nuevo en Migraciones' }).click();
  await page.getByLabel('¿Qué hace la migración?').fill('crear tabla pedidos');
  await page.getByRole('button', { name: 'Crear', exact: true }).click();
  const ruta = 'migrations/0002_crear_tabla_pedidos.up.sql';
  await expect(page.getByRole('tab', { name: '0002_crear_tabla_pedidos.up.sql' })).toBeVisible();
  await escribirSQL(page, 'CREATE TABLE pedidos (id int);\n');
  await page.keyboard.press('ControlOrMeta+s');
  await expect(page.getByRole('button', { name: 'Guardar archivo' })).toBeDisabled();
  expect(await app.leer(ruta)).toBe('CREATE TABLE pedidos (id int);\n');

  await app.escribir(ruta, '-- de otro programa\n');
  await escribirSQL(page, 'CREATE TABLE pedidos (id bigint);\n');
  await page.keyboard.press('ControlOrMeta+s');
  await expect(page.getByRole('dialog')).toContainText('cambió fuera de la app');
  expect(await app.leer(ruta)).toBe('-- de otro programa\n');
  await page.getByRole('button', { name: 'Usar lo mío' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect.poll(() => app.leer(ruta)).toBe('CREATE TABLE pedidos (id bigint);\n');

  await escribirSQL(page, 'sin guardar');
  await page.getByRole('button', { name: 'Cerrar 0002_crear_tabla_pedidos.up.sql' }).click();
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await expect(page.locator('.cm-content')).toContainText('sin guardar');
  await page.getByRole('button', { name: 'Cerrar 0002_crear_tabla_pedidos.up.sql' }).click();
  await page.getByRole('button', { name: 'Cerrar sin guardar' }).click();
  await expect(page.getByRole('tab', { name: /0002/ })).toHaveCount(0);
});

test('crear un proyecto y conectar una base que ya tenía tablas', async ({ page, app }) => {
  const url = await app.nuevaBase();
  await app.sql(url, 'CREATE TABLE facturas (id int PRIMARY KEY)').catch(() => {});
  await app.abrir();
  await page.getByRole('button', { name: 'Crear uno nuevo' }).click();
  const carpeta = page.getByLabel('Carpeta');
  await expect(carpeta).toHaveValue(app.dir);
  await page.getByRole('button', { name: 'tienda', exact: true }).click();
  await expect(carpeta).toHaveValue(app.carpeta);
  await page.getByLabel('Nombre').fill('Mi tienda');
  await page.getByRole('button', { name: 'Crear aquí' }).click();
  await expect(page.locator('.proyecto')).toContainText('Mi tienda');

  await page.getByRole('main').getByRole('button', { name: 'Agregar una base' }).click();
  await page.getByLabel('Cadena de conexión').fill(url);
  await page.getByRole('button', { name: 'Agregar y probar' }).click();
  await expect(enBase(page, 'dev')).toBeVisible();
  await page.getByRole('button', { name: 'Adoptar estas tablas' }).click();
  await expect(estado(page)).toContainText('Al día');
  expect((await readdir(join(app.carpeta, 'migrations'))).some(f => f.startsWith('0001_') && f.endsWith('.up.sql'))).toBe(true);
  await expect(page.locator('body'), 'la contraseña no se enseña').not.toContainText(new URL(url).password + '@');

  // Al recargar sigue abierta; sin la clave, no entra nadie.
  await page.reload();
  await expect(page.locator('.proyecto')).toContainText('Mi tienda');
  const otra = await page.context().newPage();
  await otra.goto(app.url.split('#')[0]);
  await expect(otra.locator('body')).toContainText('esta ventana ya no es válida');
});

const cuadros = (page, n, clase) => page.locator(`[data-hilera="${n}"] td > .cuadro${clase}`);

test('el mosaico: qué tiene cada base y qué le falta', async ({ page, app }) => {
  await app.conProyecto();
  await app.escribir('migrations/0002_indice.up.sql', 'CREATE INDEX i ON clientes (email);\n');
  await app.escribir('migrations/0002_indice.down.sql', 'DROP INDEX i;\n');
  await page.reload();
  await expect(enBase(page, 'dev')).toHaveAttribute('title', '1 cambio por aplicar');
  await expect(enBase(page, 'prod')).toHaveAttribute('title', '2 cambios por aplicar');
  await expect(enBase(page, 'prod')).toContainText('Le faltan 2');
  await expect(cuadros(page, 'dev', '.llena')).toHaveText(['1, aplicada']);
  await expect(cuadros(page, 'dev', ':not(.llena)')).toHaveText(['2, pendiente']);
  await expect(cuadros(page, 'prod', ':not(.llena)')).toHaveCount(2);

  await page.getByRole('button', { name: '0002 Indice' }).click();
  const ficha = page.locator('.ficha');
  await expect(ficha).toContainText('Crea o quita índices');
  await expect(ficha).toContainText('CREATE INDEX i ON clientes');
  await expect(ficha.getByRole('listitem').filter({ hasText: 'prod' })).toContainText('pendiente');
  await page.getByRole('button', { name: 'Volver a la base' }).click();
  await page.getByRole('button', { name: 'Aplicar 1' }).click();
  await expect(estado(page)).toContainText('Al día');
  await expect(cuadros(page, 'dev', '.llena')).toHaveCount(2);

  // Un cambio a mano: el cuadro inclinado y qué fue, en palabras.
  await app.sql(app.dev, 'ALTER TABLE clientes ADD COLUMN telefono text').catch(() => {});
  await page.getByRole('button', { name: 'Actualizar' }).click();
  await expect(cuadros(page, 'dev', '.inclinada')).toHaveText('1');
  await expect(estado(page)).toContainText('Agregaste la columna telefono en clientes');

  // El botón de la hilera es para esa base, y en prod pregunta.
  await page.locator('[data-hilera="prod"]').getByRole('button', { name: 'Aplicar 2' }).click();
  await expect(page.getByRole('dialog')).toContainText('Aplicar en prod');
});

test('el mosaico: con muchas migraciones, las que ya tienen todas se juntan', async ({ page, app }) => {
  await app.conProyecto();
  for (let i = 2; i <= 30; i++) {
    const n = String(i).padStart(4, '0');
    await app.escribir(`migrations/${n}_paso_${i}.up.sql`, `CREATE TABLE t${i} (id int);\n`);
    await app.escribir(`migrations/${n}_paso_${i}.down.sql`, `DROP TABLE t${i};\n`);
    if (i === 28) await app.marga('up', '--env', 'prod', '--si');
  }
  await app.marga('up', '--env', 'dev');
  await page.reload();
  await expect(cuadros(page, 'prod', ':not(.llena)')).toHaveCount(2);
  const juntas = page.getByRole('button', { name: /^Las \d+ que ya tienen todas$/ });
  await expect(juntas).toBeVisible();
  expect(await cuadros(page, 'prod', '').count()).toBeLessThan(12);
  await juntas.click();
  await expect(cuadros(page, 'prod', '')).toHaveCount(30);
  await page.getByRole('button', { name: 'Juntar las que tienen todas' }).click();
  await expect(juntas).toBeVisible();
});

test('modo claro y oscuro, y el color de cada base', async ({ page, app }) => {
  await app.conProyecto();
  const color = (n) => page.locator(`[data-hilera="${n}"]`).getAttribute('data-color');
  await expect(page.locator('[data-hilera]')).toHaveCount(2);
  expect([await color('dev'), await color('prod')]).toEqual(['rosa', 'amarillo']);
  await page.getByRole('button', { name: 'Cambiar su color' }).click();
  await page.getByRole('radio', { name: 'Amarillo' }).check();
  await page.getByRole('button', { name: 'Usar este' }).click();
  expect([await color('dev'), await color('prod')], 'dos bases no comparten color').toEqual(['amarillo', 'rosa']);

  const fondo = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  expect(await fondo()).toBe('rgb(23, 24, 26)');
  await page.getByRole('button', { name: 'Cambiar a modo claro' }).click();
  expect(await fondo()).toBe('rgb(255, 255, 255)');
  await page.reload();
  await expect(page.getByRole('button', { name: 'Cambiar a modo oscuro' })).toBeVisible();
  await expect(page.locator('[data-hilera="dev"]')).toHaveAttribute('data-color', 'amarillo');
});

test('esquema: el diagrama y lo que depende de cada tabla', async ({ page, app }) => {
  await app.conProyecto();
  await app.sql(app.dev, 'CREATE TABLE pedidos (id int PRIMARY KEY, cliente_id int REFERENCES clientes (id))').catch(() => {});
  await page.getByRole('button', { name: 'Esquema', exact: true }).click();
  await expect(page.locator('.tabla')).toHaveCount(2);
  await expect(page.locator('.plano svg path:not(.punta)')).toHaveCount(1);
  await page.locator('.tabla[data-tabla="pedidos"]').click();
  const ficha = page.locator('.ficha-tabla');
  await page.getByRole('button', { name: 'Ver su SQL' }).click();
  await expect(page.getByRole('dialog')).toContainText('REFERENCES clientes');
  await page.getByRole('button', { name: 'Cancelar' }).click();
  await ficha.getByRole('listitem').getByRole('button', { name: 'clientes' }).click();
  await expect(ficha.getByRole('heading', { level: 1 })).toHaveText('clientes');
  await expect(ficha.getByRole('listitem')).toHaveText('pedidos');
  await page.getByRole('button', { name: 'Ver datos' }).click();
  await expect(page.locator('table.datos').getByRole('columnheader', { name: 'email' })).toBeVisible();
});

test('sandbox: crear, trabajar en él, probar y aceptar', async ({ page, app }) => {
  test.slow();
  await app.conProyecto();
  const seccion = (n) => page.getByRole('navigation').getByRole('button', { name: n, exact: true }).click();
  await seccion('Sandbox');
  await page.getByRole('button', { name: 'Crear sandbox' }).click();
  await expect(page.getByRole('heading', { name: 'Todavía no tiene nada nuevo' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Aceptar en dev' })).toBeDisabled();
  await page.getByRole('button', { name: 'Trabajar en él' }).click();
  await expect(page.locator('.barra')).toContainText('en sandbox');
  await page.getByLabel('Guardar en la base').check();
  await escribirSQL(page, 'ALTER TABLE clientes ADD COLUMN rfc text;');
  await page.getByRole('button', { name: 'Ejecutar' }).click();
  await expect(resultado(page)).toContainText('Guardado en sandbox');
  await seccion('Sandbox');
  await page.getByRole('button', { name: 'Crear migración' }).click();
  await page.getByLabel('¿Qué cambiaste?').fill('agregar rfc');
  await page.getByRole('button', { name: 'Crear la migración 2' }).click();
  await expect(page.getByRole('tab', { name: '0002_agregar_rfc.up.sql' })).toBeVisible();
  const columnas = "SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name = 'clientes'";
  expect(await app.sql(app.dev, columnas), 'dev no cambia hasta aceptar').toBe('id,nombre,email');

  await seccion('Sandbox');
  await expect(page.getByRole('heading', { name: 'Tiene 1 migración nueva: Agregar rfc' })).toBeVisible();
  await expect(page.getByRole('img', { name: 'sandbox: 2 de 2 migraciones' })).toBeVisible();
  await expect(page.getByRole('img', { name: 'dev: 1 de 2 migraciones' })).toBeVisible();
  await page.getByRole('button', { name: 'Probar', exact: true }).click();
  await expect(page.locator('.salida .marca')).toHaveClass(/bien/);
  await page.getByRole('button', { name: 'Aceptar en dev' }).click();
  await expect(page.getByRole('heading', { name: 'No hay un sandbox' })).toBeVisible();
  expect(await app.sql(app.dev, columnas)).toBe('id,nombre,email,rfc');
  await expect(enBase(page, 'sandbox')).toHaveCount(0);

  // Otro, que se descarta.
  await page.getByRole('button', { name: 'Crear sandbox' }).click();
  await page.getByRole('button', { name: 'Descartar', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Descartar' }).click();
  await expect(page.getByRole('heading', { name: 'No hay un sandbox' })).toBeVisible();
});

test('equipo: entrar, vincular, enviar y bajar', async ({ page, app, persona, baseURL }) => {
  test.slow();
  await app.conProyecto();
  const ana = await persona('Ana'), p = await ana.proyecto({ nombre: 'Tienda en línea' });
  await page.getByRole('button', { name: 'Equipo', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Este proyecto vive solo en tu computadora' })).toBeVisible();
  await page.getByLabel('Servidor').fill(baseURL);
  await page.getByLabel('Email').fill(ana.email);
  await page.getByLabel('Contraseña').fill('equivocada-1');
  await page.getByRole('button', { name: 'Entrar' }).click();
  await expect(page.locator('.salida .marca')).toHaveClass(/mal/);
  await page.getByLabel('Contraseña').fill(CLAVE);
  await page.getByRole('button', { name: 'Entrar' }).click();
  await page.getByRole('button', { name: /Tienda en línea/ }).click();
  await expect(page.getByRole('heading', { name: 'Tienes 1 migración sin enviar' })).toBeVisible();
  await page.getByRole('button', { name: 'Enviar 1' }).click();
  await expect(page.getByRole('heading', { name: 'Todo está compartido' })).toBeVisible();
  expect((await ana.api('GET', `${p.ruta}/commits?branch=main`)).commits.map(c => c.mensaje)).toEqual(['0001_crear_clientes']);

  await p.commit('0002_crear_facturas', { up: 'CREATE TABLE facturas (id int);\n', down: 'DROP TABLE facturas;\n', tabla: 'facturas' });
  await page.getByRole('button', { name: 'Bases', exact: true }).click();
  await page.getByRole('button', { name: 'Equipo', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Te falta 1 migración del equipo' })).toBeVisible();
  await expect(page.getByRole('img', { name: 'Servidor: 2 de 2 migraciones' })).toBeVisible();
  await expect(page.getByRole('img', { name: 'Tú: 1 de 2 migraciones' })).toBeVisible();
  await page.getByRole('button', { name: 'Bajar 1' }).click();
  await expect(page.getByRole('heading', { name: 'Todo está compartido' })).toBeVisible();
  expect(await app.leer('migrations/0002_crear_facturas.up.sql')).toContain('CREATE TABLE facturas');
  const credenciales = await readFile(join(app.dir, '.marga', 'credenciales.json'), 'utf8');
  expect(credenciales, 'la contraseña no se guarda').not.toContain(CLAVE);
});

test('lo que no se guardó se recupera al volver a abrir', async ({ page, app }) => {
  await app.conProyecto();
  await page.getByRole('button', { name: 'Editor', exact: true }).click();
  await page.getByRole('button', { name: '0001_crear_clientes.down.sql' }).click();
  await escribirSQL(page, '-- a medias');
  page.on('dialog', d => d.accept());
  await page.reload();
  await page.getByRole('button', { name: 'Editor', exact: true }).click();
  await page.getByRole('tab', { name: '0001_crear_clientes.down.sql' }).click();
  await expect(page.locator('.cm-content')).toHaveText('-- a medias');
  expect(await app.leer('migrations/0001_crear_clientes.down.sql')).toBe('DROP TABLE clientes;\n');
});
