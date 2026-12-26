import { readdirSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';
import { test, expect, aviso } from '../apoyo.js';

const carpeta = resolve('../../internal/vistas/web/pages');
const abrir = (nombre, q = '') => pathToFileURL(resolve(carpeta, nombre + '.html')).href + q;

// Con doble clic, sin servidor: cada pantalla enseña los datos grabados y no lanza errores.
const listo = {
  login: '#auth-form', restablecer: '#form', proyectos: '.project-card', cuenta: '#c-tokens tr', code: '#r-tablas button',
  commits: '.commit-timeline-item .material-symbols-outlined', repetibles: '.r-item', entornos: '.e-item', esquema: '.s-tabla',
};

test('hay una comprobación para cada página', () => {
  expect(readdirSync(carpeta).filter(f => f.endsWith('.html')).map(f => f.slice(0, -5)).sort()).toEqual(Object.keys(listo).sort());
});

for (const [pagina, selector] of Object.entries(listo)) {
  test(`modo demo: ${pagina}`, async ({ page }) => {
    await page.goto(abrir(pagina, '?repo=7'));
    await expect(page.locator(selector).first()).toBeVisible();
    await expect(page.locator('#marga-demo-aviso')).toBeVisible();
    await expect(page.locator('#marga-toast-container')).toHaveCount(0);
  });
}

test('en el modo demo no se guarda nada', async ({ page }) => {
  await page.goto(abrir('repetibles', '?repo=7'));
  await page.locator('#rev-comentario').fill('hola');
  await page.getByRole('button', { name: 'Pedir cambios' }).click();
  await expect(aviso(page, /los cambios no se guardan/)).toBeVisible();
});
