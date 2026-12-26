import { test, expect, aviso } from '../apoyo.js';

const v1 = 'CREATE OR REPLACE VIEW ventas AS\nSELECT 1 AS total;\n';
const v2 = 'CREATE OR REPLACE VIEW ventas AS\nSELECT 1 AS total, 2 AS iva;\n';

test('aprobar una versión, y volver a pedir revisión cuando cambia', async ({ page, persona }) => {
  const [ana, beto] = [await persona('Ana'), await persona('Beto')];
  const p = await ana.proyecto();
  await p.invitar(beto, 'escritura');
  await p.repetibles({ 'vistas/ventas.sql': v1, 'funciones/iva.sql': 'DROP TABLE vieja;' });
  const lista = page.locator('#r-lista');
  const ventas = lista.locator('.r-item', { hasText: 'vistas/ventas.sql' });
  const panel = page.locator('#r-revision');

  await ana.entrar(page);
  await page.goto(p.pagina('repetibles'));
  await expect(lista.locator('.r-item')).toHaveCount(2);
  await expect(lista.locator('.r-item').first()).toContainText('Riesgo alto');
  await ventas.click();
  await expect(page.locator('#r-detalle')).toContainText('todavía no hay ninguna versión aprobada');
  await expect(page.locator('#r-codigo')).toContainText('SELECT 1 AS total;');
  await expect(panel).toContainText('otra persona debe aprobarla');

  await beto.entrar(page);
  await page.goto(p.pagina('repetibles', { archivo: 'vistas/ventas.sql' }));
  await panel.getByRole('button', { name: 'Aprobar' }).click();
  await expect(aviso(page, 'Objeto aprobado')).toBeVisible();
  await expect(ventas).toContainText('Aprobado');

  await p.repetibles({ 'vistas/ventas.sql': v2 });
  await page.reload();
  await expect(lista.locator('.r-item')).toHaveCount(1);
  await expect(ventas).toContainText('Sin aprobar');
  await expect(page.locator('#r-detalle')).toContainText('+1 −1 desde la última versión aprobada');
  await expect(page.locator('#r-codigo')).toContainText('SELECT 1 AS total;');
  await page.getByRole('button', { name: 'SQL completo' }).click();
  await expect(page.locator('#r-codigo')).toHaveText(v2, { useInnerText: true });
  await panel.locator('#rev-comentario').fill('El IVA va aparte');
  await panel.getByRole('button', { name: 'Pedir cambios' }).click();
  await expect(ventas).toContainText('Cambios pedidos');
  await expect(panel).toContainText('El IVA va aparte');
});

test('cada rama tiene los suyos', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await p.rama('otra');
  await p.repetibles({ 'a.sql': v1 }, { rama: 'otra' });
  await ana.entrar(page);
  await page.goto(p.pagina('repetibles'));
  await expect(page.locator('#r-vacio')).toBeVisible();
  await page.locator('#r-rama').selectOption('otra');
  await expect(page.locator('.r-item')).toHaveText(/a\.sql/);
  await expect(page.locator('#r-vacio')).toBeHidden();
  await page.reload();
  await expect(page.locator('#r-rama'), 'la dirección recuerda la rama').toHaveValue('otra');
});
