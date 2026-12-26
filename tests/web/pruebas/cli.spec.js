import { execFile } from 'node:child_process';
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test, expect } from '../apoyo.js';

const ejecutable = resolve('.salida', process.platform === 'win32' ? 'marga.exe' : 'marga');

test('de la terminal a la web: push, aprobar en el navegador y up en prod', async ({ page, persona, request, baseURL }) => {
  test.slow();
  const [ana, beto] = [await persona('Ana'), await persona('Beto')];
  const p = await ana.proyecto();
  await p.invitar(beto, 'escritura');
  const { url: prod } = await (await request.post('/_pruebas/base')).json();
  const existe = async (objeto) => (await request.post('/_pruebas/consulta', { data: { url: prod, sql: `SELECT to_regclass('${objeto}')::text` } })).json();

  const dir = await mkdtemp(join(tmpdir(), 'marga-web-'));
  // Un HOME propio: la CLI guarda ahí la sesión de quien corre las pruebas.
  const env = { ...process.env, HOME: dir, USERPROFILE: dir, APPDATA: dir, XDG_CONFIG_HOME: dir, MARGA_SERVIDOR: '', NO_COLOR: '1' };
  const marga = (token, ...args) => new Promise(listo => {
    execFile(ejecutable, args, { cwd: dir, env: { ...env, MARGA_TOKEN: token } }, (error, out, err) => listo({ ok: !error, texto: out + err }));
  });
  const bien = async (...args) => {
    const r = await marga(token, ...args);
    expect(r.ok, `marga ${args.join(' ')}\n${r.texto}`).toBe(true);
    return r.texto;
  };

  // Ana saca su token en la web y trabaja en la terminal.
  await ana.entrar(page);
  await page.goto('/pages/cuenta.html');
  await page.getByPlaceholder(/Nombre del token/).fill('Terminal');
  await page.getByRole('button', { name: 'Crear token' }).click();
  await expect(page.locator('#c-nuevo-token')).toHaveText(/^marga_pat_/);
  const token = await page.locator('#c-nuevo-token').textContent();
  try {
    await bien('init', '--servidor', baseURL, '--repo', String(p.id));
    await bien('env', 'add', 'prod', prod, '--compartido');
    await bien('status', '--env', 'prod');
    await page.goto(p.pagina('entornos'));
    await page.getByRole('switch').click();
    await expect(page.getByRole('switch')).toHaveAttribute('aria-checked', 'true');

    await writeFile(join(dir, 'migrations', '0001_crear_clientes.up.sql'), 'CREATE TABLE clientes (id serial PRIMARY KEY, nombre text);\n');
    await writeFile(join(dir, 'migrations', '0001_crear_clientes.down.sql'), 'DROP TABLE clientes;\n');
    await mkdir(join(dir, 'sql'), { recursive: true });
    await writeFile(join(dir, 'sql', 'nombres.sql'), 'CREATE OR REPLACE VIEW nombres AS SELECT nombre FROM clientes;\n');
    await bien('push');
    const sinAprobar = await marga(token, 'up', '--env', 'prod', '--si');
    expect(sinAprobar.ok).toBe(false);
    expect(sinAprobar.texto).toContain('0001_crear_clientes: falta que alguien lo apruebe');
    expect(sinAprobar.texto).toContain('sql/nombres.sql: falta que alguien lo apruebe');

    // Beto aprueba las dos cosas en el navegador.
    await beto.entrar(page);
    await page.goto(p.pagina('commits'));
    await page.locator('#panel-revision').getByRole('button', { name: 'Aprobar' }).click();
    await expect(page.locator('#panel-revision')).toContainText('1 aprobación');
    expect((await marga(token, 'up', '--env', 'prod', '--si')).ok, 'falta aprobar la vista').toBe(false);
    await page.goto(p.pagina('repetibles'));
    await page.locator('#r-revision').getByRole('button', { name: 'Aprobar' }).click();
    await expect(page.locator('.r-item')).toContainText('Aprobado');

    expect(await existe('clientes')).toBe('');
    await bien('up', '--env', 'prod', '--si');
    expect(await existe('clientes')).toBe('clientes');
    expect(await existe('nombres')).toBe('nombres');

    // Y la web ya lo sabe.
    await page.goto(p.pagina('entornos'));
    await expect(page.locator('#e-lista')).toContainText('Al día');
    await page.goto(p.pagina('esquema'));
    await expect(page.locator('.s-tabla[data-t="clientes"]')).toBeVisible();
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
