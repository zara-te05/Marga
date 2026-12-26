import { test, expect } from '../apoyo.js';

// Todo lo que escribe una persona lo ven otras: nada de eso puede ejecutarse como HTML.
const malo = `<img src=x onerror="window.hackeado=1">`;
const inerte = async (page, donde) => {
  await page.waitForTimeout(150); // lo que tarda la imagen en fallar
  expect(await page.evaluate(() => window.hackeado), donde).toBeUndefined();
  await expect(page.locator('img[src="x"]'), donde).toHaveCount(0);
};

test('nombres y textos con HTML se muestran, no se ejecutan', async ({ page, persona }) => {
  const [mala, ana] = [await persona(malo), await persona('Ana')];
  const p = await mala.proyecto({ nombre: malo, slug: 'malo-' + Date.now(), descripcion: malo });
  await p.invitar(ana, 'admin');
  const propio = await ana.proyecto({ nombre: 'Propio' });
  await p.rama('otra');
  const c = await p.commit('0001_' + malo, { up: malo, down: malo, tabla: malo });
  await p.commit('0002_' + malo, { rama: 'otra', up: 'SELECT 1; ' + malo, tabla: malo });
  await mala.api('POST', `${p.ruta}/commits/${c.hash}/revisiones`, { estado: 'cambios', comentario: malo });
  await p.repetibles({ [malo + '.sql']: malo });
  await p.reportar('prod', [c], {
    drift: [malo],
    esquema: { tablas: [{ nombre: malo, columnas: [{ nombre: malo, tipo: malo }], pk: [], fks: [], indices: [], checks: [] }], vistas: [{ nombre: malo, definicion: malo }] },
  });
  await ana.entrar(page);

  await page.goto('/pages/proyectos.html');
  await expect(page.locator('.project-card')).toHaveCount(2);
  await inerte(page, 'proyectos');

  for (const [pagina, listo] of [['code', '#r-tablas button'], ['commits', '.rev-btn'], ['repetibles', '.rev-btn'], ['entornos', '#e-proteger'], ['esquema', '.s-tabla']]) {
    await page.goto(p.pagina(pagina));
    await expect(page.locator(listo).first()).toBeVisible();
    await inerte(page, pagina);
  }
  await page.locator('.s-tabla').click();
  await expect(page.locator('#s-inspector')).toBeVisible();
  await inerte(page, 'inspector del esquema');

  await page.goto(p.pagina('commits', { branch: 'otra' }));
  await page.locator('#btn-merge').click();
  await page.locator('#merge-simular').click();
  await expect(page.locator('#merge-resultado')).toContainText('Conflicto');
  await inerte(page, 'fusión');
  await page.locator('#merge-cerrar').click();

  // La paleta (Ctrl K) de un proyecto propio lista los demás.
  await page.goto(propio.pagina('code'));
  await expect(page.locator('#r-badges')).toContainText('admin');
  await page.locator('#project-switcher').click();
  await expect(page.locator('#project-menu')).toContainText(malo);
  await inerte(page, 'selector de proyecto');
  await page.keyboard.press('Control+k');
  await expect(page.locator('#palette-results-list')).toContainText('Abrir proyecto');
  await inerte(page, 'paleta');
  await page.locator('#palette-search-input').fill(malo + 'zzz');
  await expect(page.locator('#palette-results-list')).toContainText('No se encontraron resultados');
  await inerte(page, 'búsqueda en la paleta');

  // Los avisos repiten el nombre del proyecto.
  await page.goto('/pages/proyectos.html');
  await page.locator('.project-card', { hasText: '<img' }).getByRole('button', { name: 'Configurar' }).click();
  await page.locator('#drawer-save-btn').click();
  await expect(page.locator('#marga-toast-container')).toContainText('guardado correctamente');
  await inerte(page, 'aviso');
});
