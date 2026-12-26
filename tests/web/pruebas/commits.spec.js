import { readFile } from 'node:fs/promises';
import { test, expect, aviso } from '../apoyo.js';

const clientes = { up: 'CREATE TABLE clientes (\n    id int\n);', down: 'DROP TABLE clientes;', tabla: 'clientes' };

test('ver el historial, el diff y descargar una migración', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await p.commit('0001_crear_clientes', clientes);
  await p.commit('0002_agregar_email', {
    up: 'ALTER TABLE clientes ADD COLUMN email text;', down: 'ALTER TABLE clientes DROP COLUMN email;',
    tabla: 'clientes', ddl: 'CREATE TABLE clientes (\n    id int,\n    email text\n);',
  });
  await ana.entrar(page);
  await page.goto(p.pagina('commits'));
  const items = page.locator('.commit-timeline-item');
  await expect(items).toHaveCount(2);
  await expect(items.first()).toContainText('HEAD');
  await expect(page.locator('#inspector-filename')).toHaveText('0002_agregar_email.sql');
  await expect(page.locator('#diff-body')).toContainText('email text');
  await expect(page.locator('#diff-hunk')).toContainText('@@ +2 −1 @@');

  await items.nth(1).click();
  await expect(page.locator('#inspector-filename')).toHaveText('0001_crear_clientes.sql');
  await expect(page.locator('#inspector-meta')).toContainText('commit raíz');
  await expect(page.locator('#sql-up')).toContainText('CREATE TABLE clientes');
  await expect(page.locator('#down-sql')).toHaveText('DROP TABLE clientes;');

  const [descarga] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Descargar SQL' }).click()]);
  expect(descarga.suggestedFilename()).toBe('0001_crear_clientes.sql');
  expect(await readFile(await descarga.path(), 'utf8')).toContain('-- +marga Up\nCREATE TABLE clientes');

  await page.locator('#commit-search').fill('email');
  await expect(items).toHaveCount(1);
  await expect(items).toContainText('0002_agregar_email');
  await page.locator('#commit-search').fill('inexistente');
  await expect(page.locator('#commits-timeline')).toContainText('Sin resultados');
  await page.locator('#commit-search').fill('');
  await expect(items).toHaveCount(2);
});

test('riesgo y revisión: el autor no se aprueba, otra persona sí', async ({ page, persona }) => {
  const [ana, beto] = [await persona('Ana'), await persona('Beto')];
  const p = await ana.proyecto();
  await p.invitar(beto, 'escritura');
  await p.commit('0001_borrar_viejos', { up: 'DROP TABLE viejos;' });
  await ana.entrar(page);
  await page.goto(p.pagina('commits'));
  const panel = page.locator('#panel-revision');
  await expect(panel).toContainText('Riesgo alto');
  await expect(panel).toContainText('otra persona debe aprobarla');
  await expect(panel.getByRole('button', { name: 'Aprobar' })).toHaveCount(0);

  await beto.entrar(page);
  await page.goto(p.pagina('commits'));
  await panel.getByRole('button', { name: 'Pedir cambios' }).click();
  await expect(aviso(page, 'explica qué cambios pides')).toBeVisible();
  await panel.locator('#rev-comentario').fill('Falta un respaldo');
  await panel.getByRole('button', { name: 'Pedir cambios' }).click();
  await expect(panel).toContainText('pidió cambios');
  await expect(page.locator('.commit-timeline-item')).toContainText('cambios pedidos');
  await panel.locator('#rev-comentario').fill('Ya está');
  await panel.getByRole('button', { name: 'Aprobar' }).click();
  await expect(panel).toContainText('1 aprobación');
  await expect(page.locator('.commit-timeline-item')).toContainText('1 aprobación');
  await expect(panel).not.toContainText('pidió cambios');
  await panel.getByRole('button', { name: 'Quitar mi revisión' }).click();
  await expect(panel).toContainText('0 aprobaciones');
});

test('fusionar una rama que renumera su migración', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await p.commit('0001_crear_clientes', clientes);
  await p.rama('feature/pagos');
  await p.commit('0002_crear_pagos', { rama: 'feature/pagos', up: 'CREATE TABLE pagos (id int);', down: 'DROP TABLE pagos;', tabla: 'pagos' });
  await p.commit('0002_crear_cupones', { up: 'CREATE TABLE cupones (id int);', down: 'DROP TABLE cupones;', tabla: 'cupones' });
  await ana.entrar(page);
  await page.goto(p.pagina('commits', { branch: 'feature/pagos' }));
  await expect(page.locator('#branch-select')).toHaveValue('feature/pagos');
  await expect(page.locator('.commit-timeline-item')).toHaveCount(2);
  await page.locator('#btn-merge').click();
  await expect(page.locator('#merge-desde')).toHaveValue('feature/pagos');
  await expect(page.locator('#merge-aplicar')).toBeDisabled();
  await page.locator('#merge-simular').click();
  await expect(page.locator('#merge-resultado')).toContainText('0003_crear_pagos');
  await page.locator('#merge-aplicar').click();
  await expect(page.locator('#merge-modal')).toBeHidden();
  await expect(page.locator('#branch-select')).toHaveValue('main');
  await expect(page.locator('.commit-timeline-item')).toHaveCount(3);
  await expect(page.locator('.commit-timeline-item').first()).toContainText('0003_crear_pagos');
});

test('una fusión con conflicto solo sigue si se fuerza', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await p.commit('0001_crear_clientes', clientes);
  await p.rama('otra');
  const columna = (c) => ({ up: `ALTER TABLE clientes ADD COLUMN ${c} text;`, tabla: 'clientes', ddl: `CREATE TABLE clientes (\n    id int,\n    ${c} text\n);` });
  await p.commit('0002_rfc', { rama: 'otra', ...columna('rfc') });
  await p.commit('0002_curp', columna('curp'));
  await ana.entrar(page);
  await page.goto(p.pagina('commits', { branch: 'otra' }));
  await page.locator('#btn-merge').click();
  await page.locator('#merge-simular').click();
  await expect(page.locator('#merge-resultado')).toContainText('Conflicto');
  await expect(page.locator('#merge-resultado')).toContainText('clientes');
  await expect(page.locator('#merge-aplicar')).toBeDisabled();
  await page.getByLabel('Fusionar de todos modos').check();
  await page.locator('#merge-aplicar').click();
  await expect(page.locator('.commit-timeline-item')).toHaveCount(3);
});

test('revertir pide confirmar y crea un commit inverso', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await p.commit('0001_crear_clientes', clientes);
  await ana.entrar(page);
  await page.goto(p.pagina('commits'));
  await expect(page.locator('#inspector-filename')).toHaveText('0001_crear_clientes.sql');
  await page.locator('#btn-revert').click();
  await page.getByRole('button', { name: '¿Confirmar revert?' }).click();
  await expect(aviso(page, /Revert creado/)).toBeVisible();
  await expect(page.locator('.commit-timeline-item')).toHaveCount(2);
  await expect(page.locator('#sql-up')).toHaveText('DROP TABLE clientes;');
});

test('un proyecto sin commits no enseña datos de ejemplo', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await ana.entrar(page);
  // Se detiene la carga del historial para ver la pantalla antes de que lleguen los datos.
  let seguir;
  const espera = new Promise(r => { seguir = r; });
  await page.route('**/commits?*', async r => { await espera; await r.continue(); });
  await page.goto(p.pagina('commits'));
  await expect(page.locator('#project-name')).toHaveText(p.nombre);
  await expect(page.locator('body')).not.toContainText('wallets');
  seguir();
  await expect(page.locator('#commits-timeline')).toContainText('no tiene commits');
  await expect(page.locator('body')).not.toContainText('wallets');
});
