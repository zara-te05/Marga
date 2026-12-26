import { test, expect, aviso } from '../apoyo.js';

const columna = (nombre, tipo, nulo = false) => ({ nombre, tipo, nulo });
const esquema = {
  version: 4, motor: 'postgresql',
  tablas: [
    { nombre: 'clientes', columnas: [columna('id', 'integer'), columna('nombre', 'text')], pk: ['id'], fks: [], indices: [], checks: [] },
    {
      nombre: 'pedidos', columnas: [columna('id', 'integer'), columna('cliente_id', 'integer'), columna('nota', 'text', true)], pk: ['id'],
      fks: [{ nombre: 'pedidos_cliente_id_fkey', columnas: ['cliente_id'], tabla: 'clientes', ref_columnas: ['id'] }], indices: [], checks: [],
    },
  ],
  vistas: [{ nombre: 'ventas', definicion: 'SELECT id FROM pedidos', depende: ['tabla:pedidos'] }],
};

/** Un proyecto con dos migraciones; prod tiene una aplicada y un cambio hecho a mano. */
async function preparar(persona) {
  const ana = await persona('Ana');
  const p = await ana.proyecto({ descripcion: 'La tienda' });
  const uno = await p.commit('0001_crear_clientes', { up: 'CREATE TABLE clientes (id int);', tabla: 'clientes' });
  await p.commit('0002_crear_pedidos', { up: 'CREATE TABLE pedidos (id int);', tabla: 'pedidos' });
  await p.reportar('prod', [uno], { esquema, drift: ['+ índice idx_nota en pedidos'] });
  return { ana, p };
}

test('resumen del proyecto', async ({ page, persona }) => {
  const { ana, p } = await preparar(persona);
  await ana.entrar(page);
  await page.goto(p.pagina('code'));
  await expect(page.locator('#r-nombre')).toHaveText(p.nombre);
  await expect(page.locator('#r-desc')).toHaveText('La tienda');
  await expect(page.locator('#r-last')).toContainText('0002_crear_pedidos');
  await expect(page.locator('#r-tablas-count')).toHaveText('2 tablas');
  await page.locator('#r-tablas').getByRole('button', { name: 'pedidos' }).click();
  await expect(page.locator('#r-ddl')).toContainText('CREATE TABLE pedidos');
  await expect(page.locator('#r-cli')).toContainText(`marga init --repo ${p.id}`);
  await expect(page.locator('#r-entornos')).toContainText('1 fuera de Marga');
  await page.locator('#r-entornos').getByRole('link', { name: /prod/ }).click();
  await expect(page).toHaveURL(/entornos\.html.*entorno=prod/);
});

test('entornos: pendientes, cambios a mano y protección', async ({ page, persona }) => {
  const { ana, p } = await preparar(persona);
  await ana.entrar(page);
  await page.goto(p.pagina('entornos'));
  const detalle = page.locator('#e-detalle');
  await expect(detalle).toContainText('idx_nota');
  await expect(detalle).toContainText('0002_crear_pedidos');
  await expect(detalle).toContainText('marga up --env prod');
  await expect(detalle.getByRole('table')).toContainText('0001_crear_clientes');

  const interruptor = page.getByRole('switch');
  await expect(interruptor).toHaveAttribute('aria-checked', 'false');
  await interruptor.click();
  await expect(aviso(page, 'prod ahora requiere aprobación')).toBeVisible();
  await expect(interruptor).toHaveAttribute('aria-checked', 'true');
  await expect(page.locator('#e-lista')).toContainText('protegido');
  await page.reload();
  await expect(interruptor).toHaveAttribute('aria-checked', 'true');
});

test('diagrama del esquema', async ({ page, persona }) => {
  const { ana, p } = await preparar(persona);
  await ana.entrar(page);
  await page.goto(p.pagina('esquema'));
  await expect(page.locator('#s-info')).toContainText('2 tablas · 1 vista');
  await expect(page.locator('.s-tabla')).toHaveCount(2);
  await expect(page.locator('#s-lineas path').first(), 'la llave foránea se dibuja').toBeAttached();
  await expect(page.locator('#s-drift')).toContainText('1 cambio fuera de Marga');

  await page.locator('.s-tabla[data-t="pedidos"]').click();
  const panel = page.locator('#s-inspector');
  await expect(panel).toContainText('FOREIGN KEY (cliente_id) REFERENCES clientes');
  await panel.locator('.i-ir', { hasText: 'clientes' }).click();
  await expect(page.locator('#i-nombre')).toHaveText('clientes');
  await expect(panel).toContainText('Referenciada por');

  await page.locator('#s-objetos').click();
  await panel.getByRole('button', { name: 'ventas' }).click();
  await expect(panel).toContainText('SELECT id FROM pedidos');
  await page.locator('#i-cerrar').click();
  await expect(panel).toBeHidden();

  const antes = await page.locator('#s-zoom').textContent();
  await page.locator('#s-mas').click();
  await expect(page.locator('#s-zoom')).not.toHaveText(antes);
});

test('sin entornos se explica cómo reportar uno', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await ana.entrar(page);
  await page.goto(p.pagina('entornos'));
  await expect(page.locator('#e-vacio')).toContainText('marga status');
  await page.goto(p.pagina('esquema'));
  await expect(page.locator('#s-vacio')).toContainText('Aún no hay esquema que mostrar');
});
