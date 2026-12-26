import { execFile, spawn } from 'node:child_process';
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test as base, expect } from '../apoyo.js';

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
  await page.getByRole('button', { name: 'Editor' }).click();
  const cambio = 'ALTER TABLE clientes RENAME COLUMN email TO correo;';
  await escribirSQL(page, cambio);
  await page.keyboard.press('ControlOrMeta+Enter');
  await expect(resultado(page)).toContainText('Se deshizo: dev no cambió');
  await expect(enBase(page, 'dev')).toHaveAttribute('title', 'Al día');
  await page.getByLabel('Guardar en la base').check();
  await page.getByRole('button', { name: 'Ejecutar' }).click();
  await expect(resultado(page)).toContainText('Guardado en dev');
  await expect(enBase(page, 'dev')).toHaveAttribute('title', '2 cambios sin migración');

  // El renombre cambia el SQL que se va a escribir.
  await page.getByRole('button', { name: 'Cambios' }).click();
  const previa = page.locator('.previa');
  await expect(previa).toContainText('DROP COLUMN email');
  await page.getByLabel('columna clientes.email → correo').check();
  await expect(previa).toContainText('RENAME COLUMN email TO correo');
  await expect(previa).not.toContainText('DROP COLUMN');
  await page.getByLabel('¿Qué cambiaste?').fill('renombrar email a correo');
  await page.getByRole('button', { name: 'Crear migración' }).click();
  await expect(page.getByRole('tab', { name: '0002_renombrar_email_a_correo.up.sql' })).toBeVisible();
  await expect(page.locator('.nota')).toContainText('ya está aplicada en dev');
  expect(await app.leer('migrations/0002_renombrar_email_a_correo.up.sql')).toContain('RENAME COLUMN email TO correo');

  // En prod se confirma con su nombre.
  await enBase(page, 'prod').click();
  await page.getByRole('button', { name: 'Bases', exact: true }).click();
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
  await page.getByRole('button', { name: 'Editor' }).click();
  await page.getByRole('tab', { name: 'Tablas' }).click();
  await page.getByRole('button', { name: '▸ clientes' }).click();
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
  await page.getByRole('button', { name: 'Editor' }).click();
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
