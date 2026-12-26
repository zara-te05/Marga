// Lo que comparten las pruebas: personas con cuenta, proyectos con datos y un vigilante que
// hace fallar cualquier prueba en la que la página lance un error de JavaScript.
import { test as base, expect } from '@playwright/test';
import { randomUUID } from 'node:crypto';

export { expect };
export const CLAVE = 'clave-segura-1';

const alAzar = () => randomUUID().slice(0, 8);
const ipAlAzar = () => '10.' + [0, 0, 0].map(() => Math.floor(Math.random() * 254) + 1).join('.');

/** Una persona con cuenta. Habla con la API para preparar datos; `entrar` abre su sesión en el navegador. */
class Persona {
  constructor(peticiones, nombre, email, token) {
    Object.assign(this, { peticiones, nombre, email, token });
  }

  async api(metodo, ruta, data, quiero) {
    const r = await this.peticiones.fetch('/api' + ruta, {
      method: metodo, data, headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + this.token },
    });
    if (quiero) expect(r.status(), `${metodo} ${ruta}`).toBe(quiero);
    else expect(r.ok(), `${metodo} ${ruta}: ${r.status()} ${await r.text()}`).toBeTruthy();
    return r.json();
  }

  async entrar(page) {
    await page.context().clearCookies();
    await page.context().addCookies([{ name: 'marga_sesion', value: this.token, url: test.info().project.use.baseURL }]);
  }

  async proyecto(datos = {}) {
    const r = await this.api('POST', '/repos', { nombre: 'Tienda ' + alAzar(), motor: 'postgresql', ...datos });
    return new Proyecto(this, r);
  }
}

class Proyecto {
  constructor(dueno, { id, nombre, slug }) {
    Object.assign(this, { dueno, id, nombre, slug, ruta: '/repos/' + id });
  }
  invitar(persona, permiso) {
    return this.dueno.api('POST', this.ruta + '/colaboradores', { email: persona.email, permiso });
  }
  rama(nombre, desde = 'main') {
    return this.dueno.api('POST', this.ruta + '/branches', { nombre, desde });
  }
  /** Una migración que deja la tabla con ese DDL. */
  commit(mensaje, { rama = 'main', up, down = '', tabla, ddl = up, autor = this.dueno } = {}) {
    return autor.api('POST', this.ruta + '/commits', {
      branch: rama, mensaje, sql_up: up, sql_down: down, snapshots: tabla ? [{ tabla, ddl }] : [],
    });
  }
  /** Lo que reporta la CLI de una base: qué tiene aplicado, su esquema y su drift. */
  reportar(entorno, commits, { esquema = { tablas: [] }, drift = [] } = {}) {
    return this.dueno.api('PUT', `${this.ruta}/entornos/${entorno}`, {
      motor: 'postgresql', compartido: true, drift, esquema,
      aplicadas: commits.map(c => {
        const [version, ...resto] = c.mensaje.split('_');
        return { version, nombre: resto.join('_'), checksum: c.checksum, commit: c.hash, aplicada_en: new Date().toISOString(), duracion_ms: 12, aplicada_por: 'Ana' };
      }),
    });
  }
  repetibles(archivos, { rama = 'main', autor = this.dueno } = {}) {
    return autor.api('PUT', this.ruta + '/repetibles', { rama, archivos: Object.entries(archivos).map(([archivo, sql]) => ({ archivo, sql })) });
  }
  pagina(nombre, parametros = {}) {
    return `/pages/${nombre}.html?` + new URLSearchParams({ repo: this.id, ...parametros });
  }
}

/** Falla si la página lanza un error de JavaScript, viola la CSP o el servidor responde 5xx. */
export function vigilar(contexto) {
  const errores = [];
  contexto.on('weberror', e => errores.push('JavaScript: ' + e.error().stack));
  contexto.on('console', m => {
    // Los 4xx (una clave equivocada, algo que no existe) los comprueba cada prueba en la pantalla.
    if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) errores.push('Consola: ' + m.text());
  });
  contexto.on('response', r => { if (r.status() >= 500) errores.push(`${r.status()} en ${r.url()}`); });
  return errores;
}

export const test = base.extend({
  // Una IP por prueba: el servidor limita los registros e intentos por IP.
  ip: async ({ }, usar) => { await usar(ipAlAzar()); },
  extraHTTPHeaders: async ({ ip }, usar) => { await usar({ 'X-Forwarded-For': ip }); },

  context: async ({ context }, usar) => {
    // Las tipografías vienen de internet; las pruebas no dependen de ellas.
    await context.route(/fonts\.(googleapis|gstatic)\.com/, r => r.fulfill({ contentType: 'text/css', body: '' }));
    const errores = vigilar(context);
    await usar(context);
    expect(errores, 'la página no debe tener errores').toEqual([]);
  },

  /** persona('Ana') crea una cuenta nueva. */
  persona: async ({ playwright, baseURL }, usar) => {
    const abiertas = [];
    await usar(async (nombre) => {
      const peticiones = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { 'X-Forwarded-For': ipAlAzar() } });
      abiertas.push(peticiones);
      const email = `${nombre.toLowerCase()}-${alAzar()}@marga.test`;
      const r = await peticiones.post('/api/auth/register', { data: { nombre, email, password: CLAVE } });
      expect(r.status()).toBe(201);
      return new Persona(peticiones, nombre, email, (await r.json()).token);
    });
    await Promise.all(abiertas.map(p => p.dispose()));
  },
});

/** Un aviso de los que salen abajo a la derecha. */
export const aviso = (page, texto) => page.locator('#marga-toast-container').getByText(texto);
