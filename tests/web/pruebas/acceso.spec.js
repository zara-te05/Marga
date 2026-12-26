import { test, expect, aviso, CLAVE } from '../apoyo.js';

test('crear una cuenta, salir y volver a entrar', async ({ page }) => {
  const email = `nueva-${Date.now()}@marga.test`;
  await page.goto('/pages/login.html');
  await expect(page.locator('#server-status')).toContainText('Servidor en línea');
  await page.getByRole('button', { name: 'Crear cuenta' }).first().click();
  await page.getByLabel('Nombre de usuario').fill('Nadia');
  await page.getByLabel('Email').fill(email);
  await page.locator('#password').fill(CLAVE);
  await page.locator('#submit-btn').click();
  await expect(page).toHaveURL(/proyectos\.html$/);
  await expect(page.getByText('Aún no tienes proyectos.')).toBeVisible();

  await page.locator('#user-initials').click();
  await expect(page.locator('#user-menu')).toContainText(email);
  await page.getByRole('button', { name: 'Cerrar sesión' }).click();
  await expect(page).toHaveURL(/login\.html/);
  await page.goto('/pages/proyectos.html');
  await expect(page, 'sin sesión no se ven los proyectos').toHaveURL(/login\.html/);

  await page.getByLabel('Email').fill(email);
  await page.locator('#password').fill('otra-cosa-1');
  await page.locator('#submit-btn').click();
  await expect(page.locator('#form-error')).toBeVisible();
  await page.locator('#password').fill(CLAVE);
  await page.locator('#submit-btn').click();
  await expect(page).toHaveURL(/proyectos\.html$/);
});

test('un enlace a una pantalla pide sesión y después lleva a ella', async ({ page, persona }) => {
  const ana = await persona('Ana');
  const p = await ana.proyecto();
  await page.goto(p.pagina('entornos'));
  await expect(page).toHaveURL(/login\.html\?next=/);
  await page.getByLabel('Email').fill(ana.email);
  await page.locator('#password').fill(CLAVE);
  await page.locator('#submit-btn').click();
  await expect(page).toHaveURL(new RegExp(`entornos\\.html\\?repo=${p.id}`));
  await expect(page.locator('#project-name')).toHaveText(p.nombre);
});

test('el enlace de inicio de sesión no puede mandar a otro sitio', async ({ page, persona }) => {
  const ana = await persona('Ana');
  await page.goto('/pages/login.html?next=' + encodeURIComponent('//malo.example/pages/x.html'));
  await page.getByLabel('Email').fill(ana.email);
  await page.locator('#password').fill(CLAVE);
  await page.locator('#submit-btn').click();
  await expect(page).toHaveURL(/127\.0\.0\.1:\d+\/pages\/proyectos\.html$/);
});

test('recuperar la contraseña con el enlace del correo', async ({ page, persona, request }) => {
  const ana = await persona('Ana');
  await page.goto('/pages/login.html');
  await page.getByRole('button', { name: '¿Olvidaste tu contraseña?' }).click();
  await page.getByLabel('Email').fill(ana.email);
  await page.locator('#submit-btn').click();
  await expect(page.locator('#form-ok')).toContainText('Revisa tu correo');

  let enlace;
  await expect.poll(async () => {
    const [correo = ''] = await (await request.get('/_pruebas/correo?para=' + encodeURIComponent(ana.email))).json();
    enlace = correo.match(/http\S+restablecer\S+/)?.[0];
    return enlace;
  }).toBeTruthy();

  await page.goto(enlace);
  expect(page.url(), 'el token no se queda en la barra de direcciones').not.toContain('token');
  await page.getByLabel('Contraseña nueva').fill('clave-nueva-2');
  await page.getByLabel('Repítela').fill('no-es-igual-2');
  await page.locator('#submit-btn').click();
  await expect(page.locator('#form-error')).toHaveText('Las contraseñas no coinciden.');
  await page.getByLabel('Repítela').fill('clave-nueva-2');
  await page.locator('#submit-btn').click();
  await expect(page).toHaveURL(/proyectos\.html$/);

  // El enlace vale una vez, y la contraseña anterior ya no sirve.
  await page.goto('about:blank');
  await page.goto(enlace);
  await page.getByLabel('Contraseña nueva').fill('clave-nueva-3');
  await page.getByLabel('Repítela').fill('clave-nueva-3');
  await page.locator('#submit-btn').click();
  await expect(page.locator('#form-error')).toBeVisible();
  const entrar = (password) => request.post('/api/auth/login', { data: { email: ana.email, password } });
  expect((await entrar(CLAVE)).status()).toBe(401);
  expect((await entrar('clave-nueva-2')).status()).toBe(200);
});

test('tokens de la CLI: se crean, funcionan y se revocan', async ({ page, persona, request }) => {
  const ana = await persona('Ana');
  await ana.entrar(page);
  await page.goto('/pages/cuenta.html');
  await expect(page.locator('#c-usuario')).toContainText(ana.email);
  await page.getByPlaceholder(/Nombre del token/).fill('Servidor de CI');
  await page.getByRole('button', { name: 'Crear token' }).click();
  await expect(page.locator('#c-nuevo-token')).toHaveText(/^marga_pat_/);
  const token = await page.locator('#c-nuevo-token').textContent();
  const usar = async () => (await request.get('/api/auth/me', { headers: { Authorization: 'Bearer ' + token } })).status();
  expect(await usar()).toBe(200);

  await page.reload();
  const fila = page.getByRole('row', { name: /Servidor de CI/ });
  await expect(fila).toBeVisible();
  await expect(page.locator('body'), 'el token completo no se vuelve a mostrar').not.toContainText(token);
  await fila.getByRole('button', { name: 'Revocar' }).click();
  expect(await usar(), 'pide confirmar antes de revocar').toBe(200);
  await fila.getByRole('button', { name: '¿Seguro?' }).click();
  await expect(aviso(page, 'Token revocado')).toBeVisible();
  await expect(fila).toHaveCount(0);
  expect(await usar()).toBe(401);
});

test('cambiar la contraseña desde la cuenta', async ({ page, persona, request }) => {
  const ana = await persona('Ana');
  await ana.entrar(page);
  await page.goto('/pages/cuenta.html');
  const cambiar = async (actual, nueva) => {
    await page.getByPlaceholder('Contraseña actual').fill(actual);
    await page.getByPlaceholder(/^Nueva/).fill(nueva);
    await page.getByRole('button', { name: 'Cambiar contraseña' }).click();
  };
  await cambiar(CLAVE, 'corta');
  await expect(aviso(page, /al menos 8 caracteres/)).toBeVisible();
  await cambiar('equivocada-1', 'clave-nueva-2');
  await expect(aviso(page, /incorrecta|no es correcta/)).toBeVisible();
  await expect(page, 'equivocarse no cierra la sesión').toHaveURL(/cuenta\.html/);
  await cambiar(CLAVE, 'clave-nueva-2');
  await expect(aviso(page, 'Contraseña actualizada')).toBeVisible();
  expect((await request.post('/api/auth/login', { data: { email: ana.email, password: 'clave-nueva-2' } })).status()).toBe(200);
});
