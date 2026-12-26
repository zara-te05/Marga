import { test, expect, aviso } from '../apoyo.js';

test('crear, editar y eliminar un proyecto', async ({ page, persona }) => {
  const ana = await persona('Ana');
  await ana.entrar(page);
  await page.goto('/pages/proyectos.html');
  await page.getByRole('button', { name: 'Nuevo proyecto' }).click();
  await page.locator('#drawer-save-btn').click();
  await expect(aviso(page, /introduce un nombre/)).toBeVisible();
  await page.locator('#form-name').fill('Tienda Ñandú 2');
  await expect(page.locator('#form-slug')).toHaveValue('tienda-nandu-2');
  await page.locator('#form-env').selectOption('Staging');
  await page.locator('#form-motor').selectOption('mysql');
  await page.locator('#drawer-save-btn').click();

  const tarjeta = page.locator('.project-card', { hasText: 'Tienda Ñandú 2' });
  await expect(tarjeta).toContainText('MySQL');
  await expect(tarjeta).toContainText('Staging');
  await expect(page.locator('#stat-repos')).toHaveText('1');

  await tarjeta.getByRole('button', { name: 'Configurar' }).click();
  await page.locator('#form-name').fill('Tienda Norte');
  await expect(page.locator('#form-slug'), 'el identificador no cambia').toHaveValue('tienda-nandu-2');
  await page.locator('#form-desc').fill('Ventas del norte');
  await page.locator('#drawer-save-btn').click();
  const editada = page.locator('.project-card', { hasText: 'Tienda Norte' });
  await expect(editada).toContainText('Ventas del norte');

  await editada.getByRole('button', { name: 'Configurar' }).click();
  await page.getByRole('button', { name: 'Zona Peligrosa' }).click();
  await page.getByRole('button', { name: 'Eliminar Proyecto Completo' }).click();
  await expect(page.locator('#delete-target-name')).toHaveText('Tienda Norte');
  await expect(page.locator('#delete-execute-btn')).toBeDisabled();
  await page.locator('#delete-confirm-input').pressSequentially('eliminar');
  await page.locator('#delete-execute-btn').click();
  await expect(page.getByText('Aún no tienes proyectos.')).toBeVisible();
  expect(await ana.api('GET', '/repos')).toEqual([]);
});

test('filtrar por entorno y por nombre', async ({ page, persona }) => {
  const ana = await persona('Ana');
  await ana.proyecto({ nombre: 'Pagos', entorno: 'Producción' });
  await ana.proyecto({ nombre: 'Envíos', entorno: 'Staging' });
  await ana.entrar(page);
  await page.goto('/pages/proyectos.html');
  const visibles = page.locator('.project-card:visible h2');
  await expect(visibles).toHaveCount(2);
  await page.getByRole('button', { name: 'Producción', exact: true }).click();
  await expect(visibles).toHaveText(['Pagos']);
  await page.getByRole('button', { name: 'Todos', exact: true }).click();
  await page.locator('main input').first().pressSequentially('env');
  await expect(visibles).toHaveText(['Envíos']);
});

test('cada quien ve solo lo que le comparten, y con lectura no puede cambiar nada', async ({ page, persona }) => {
  const [ana, luz] = [await persona('Ana'), await persona('Luz')];
  const p = await ana.proyecto();
  await ana.proyecto({ nombre: 'Secreto' });
  await p.commit('0001_crear_clientes', { up: 'CREATE TABLE clientes (id int);', down: 'DROP TABLE clientes;', tabla: 'clientes' });
  await p.rama('otra');
  await p.reportar('prod', []);
  await p.repetibles({ 'v.sql': 'CREATE OR REPLACE VIEW v AS SELECT 1;' });
  await p.invitar(luz, 'lectura');
  await luz.entrar(page);

  await page.goto('/pages/proyectos.html');
  await expect(page.locator('.project-card')).toHaveCount(1);
  await expect(page.locator('.project-card')).toContainText('propietario: Ana');
  await expect(page.locator('.project-card').getByRole('button', { name: 'Configurar' })).toHaveCount(0);
  await expect(page.locator('#stat-shared')).toHaveText('1');

  await page.locator('.project-card').getByRole('button', { name: 'Abrir' }).click();
  await expect(page.locator('#r-badges')).toContainText('Tu acceso: lectura');
  await expect(page.getByRole('link', { name: 'Ajustes' })).toHaveCount(0);

  await page.goto(p.pagina('commits'));
  await expect(page.locator('#panel-revision')).toContainText('Nadie la ha revisado');
  await expect(page.locator('.rev-btn')).toHaveCount(0);
  await expect(page.locator('#btn-merge')).toBeHidden();
  await expect(page.locator('#btn-revert')).toBeHidden();
  await page.goto(p.pagina('repetibles'));
  await expect(page.locator('#r-revision')).toContainText('Nadie ha revisado');
  await expect(page.locator('.rev-btn')).toHaveCount(0);
  await page.goto(p.pagina('entornos'));
  await expect(page.locator('#e-detalle')).toContainText('Desactivado');
  await expect(page.locator('#e-proteger')).toHaveCount(0);
});

test('un proyecto ajeno o que no existe regresa a la lista', async ({ page, persona }) => {
  const [ana, beto] = [await persona('Ana'), await persona('Beto')];
  const p = await ana.proyecto();
  await beto.entrar(page);
  await page.goto(p.pagina('code'));
  await expect(page).toHaveURL(/proyectos\.html$/);
  await expect(page.getByText('Aún no tienes proyectos.')).toBeVisible();
});

test('cambiar de proyecto sin salir de la pantalla y con la paleta', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const [uno, dos] = [await ana.proyecto({ nombre: 'Uno' }), await ana.proyecto({ nombre: 'Dos' })];
  await ana.entrar(page);
  await page.goto(uno.pagina('entornos'));
  await expect(page.locator('#project-name')).toHaveText('Uno');
  await page.locator('#project-switcher').click();
  await page.locator('#project-menu').getByRole('link', { name: /^Dos/ }).click();
  await expect(page).toHaveURL(new RegExp(`entornos\\.html\\?repo=${dos.id}$`));
  await expect(page.locator('#project-name')).toHaveText('Dos');

  await page.keyboard.press('Control+k');
  await page.locator('#palette-search-input').fill('uno');
  await page.locator('#palette-results-list').getByRole('link', { name: /Uno/ }).click();
  await expect(page).toHaveURL(new RegExp(`code\\.html\\?repo=${uno.id}$`));
});

test('si el servidor falla se avisa, sin proyectos inventados', async ({ page, persona }) => {
  const ana = await persona('Ana');
  await ana.entrar(page);
  await page.route('**/api/repos', r => r.fulfill({ status: 403, contentType: 'application/json', body: '{"error":"no se pudo leer"}' }));
  await page.goto('/pages/proyectos.html');
  await expect(aviso(page, 'no se pudo leer')).toBeVisible();
  await expect(page.locator('.project-card')).toHaveCount(0);
});
