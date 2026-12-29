/**
 * Marga de escritorio (marga desktop).
 *
 * Todo el DOM se arma con h(): el texto que viene de las bases, los archivos o los errores entra
 * siempre como texto, nunca como HTML.
 */
import { crearEditor, mostrarSQL } from './editor.js';
import { crearMosaico, crearTira, crearComparacion, pintarPortada, repartirColores, numero, COLORES } from './mosaico.js';
import { crearEsquema } from './esquema.js';
import { enFrase, conRenombres, sugerirNombre, HACE } from './frases.js';

// ---------------------------------------------------------------- utilidades

const $ = (sel, en = document) => en.querySelector(sel);

/** h('div.clase#id', {atributos}, ...hijos) */
function h(sel, attrs, ...hijos) {
  if (attrs === null || typeof attrs !== 'object' || attrs instanceof Node || Array.isArray(attrs)) { hijos.unshift(attrs); attrs = {}; }
  const [, etiqueta, resto] = sel.match(/^([\w-]*)(.*)$/);
  const el = document.createElement(etiqueta || 'div');
  for (const [, tipo, v] of resto.matchAll(/([.#])([\w-]+)/g)) tipo === '.' ? el.classList.add(v) : (el.id = v);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'clase') v && el.classList.add(...v.split(' '));
    else if (k in el && k !== 'list') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  el.append(...hijos.flat(Infinity).filter(x => x !== null && x !== undefined && x !== false));
  return el;
}

const MOTORES = { postgresql: 'PostgreSQL', mysql: 'MySQL', sqlserver: 'SQL Server' };
const plural = (n, uno, varios) => `${n} ${n === 1 ? uno : varios}`;
const hora = (d) => new Date(d).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const nombreArchivo = (ruta) => ruta.split('/').pop();

function avisar(texto, mal) {
  const el = h('div', { clase: mal ? 'mal' : '' }, texto);
  $('#avisos').append(el);
  setTimeout(() => el.remove(), mal ? 8000 : 3500);
}
const fallo = (e) => { if (e.name !== 'AbortError') avisar(e.prueba ? `${e.message}. Prueba: ${e.prueba}` : e.message, true); };

// ---------------------------------------------------------------- servidor local

// La clave llega después de # y se queda en esta pestaña: así un recargar no la pierde.
const clave = (() => {
  const nueva = new URLSearchParams(location.hash.slice(1)).get('clave');
  if (nueva) {
    sessionStorage.setItem('clave', nueva);
    history.replaceState(null, '', location.pathname);
  }
  return nueva || sessionStorage.getItem('clave') || '';
})();

async function llamar(metodo, ruta, { datos, signal, ...parametros } = {}) {
  const q = new URLSearchParams(Object.entries(parametros).filter(([, v]) => v !== undefined));
  let r;
  try {
    r = await fetch(`/api/${ruta}?${q}`, {
      method: metodo, signal, headers: { 'X-Marga-Clave': clave, ...(datos && { 'Content-Type': 'application/json' }) },
      body: datos && JSON.stringify(datos),
    });
  } catch (e) {
    if (e.name === 'AbortError') throw e;
    throw new Error('Marga ya no está corriendo. Vuelve a abrirla con marga desktop');
  }
  if (!r.ok) {
    const c = await r.json().catch(() => ({}));
    throw Object.assign(new Error(c.error || `Error ${r.status}`), { estado: r.status, prueba: c.prueba });
  }
  return r;
}
const pedir = async (metodo, ruta, op) => (await llamar(metodo, ruta, op)).json();
/** Lo mismo, sobre el proyecto abierto. */
const dePro = (metodo, ruta, op = {}) => pedir(metodo, ruta, { proyecto: P.ruta, ...op });

/** El SQL solo consulta: no hay nada que deshacer (como soloConsultas de la CLI). */
const soloConsultas = (sql) => sql.replace(/--.*|\/\*[\s\S]*?\*\//g, '').split(';').every(x => !x.trim() || /^\s*(select|show|explain|table|values)\b/i.test(x));
/** Tipos como se escriben: caben mejor en la lista. */
const tipoCorto = (t) => t.replace('character varying', 'varchar').replace('timestamp with time zone', 'timestamptz').replace('timestamp without time zone', 'timestamp').replace('double precision', 'double');

// ---------------------------------------------------------------- estado

let P = null;              // proyecto abierto
let version = '';
let base = null;           // nombre del entorno elegido
let vista = 'bases';
let capa = null;           // migración elegida en el mosaico
const estados = new Map(); // entorno -> { cargando } | { error } | datos de /api/entorno

const entorno = () => P.entornos.find(e => e.nombre === base);
const colores = () => repartirColores(P.entornos, recordado('colores') || {});
const colorDe = (nombre) => colores().get(nombre) || 'gris';

// ---------------------------------------------------------------- modo claro y oscuro

const tema = () => document.documentElement.dataset.tema;
function ponerTema(t) {
  document.documentElement.dataset.tema = t;
  document.querySelectorAll('.tema').forEach(b => { const otro = t === 'claro' ? 'oscuro' : 'claro'; b.title = b.ariaLabel = `Cambiar a modo ${otro}`; });
}
try { ponerTema(localStorage.getItem('tema') === 'claro' ? 'claro' : 'oscuro'); } catch { ponerTema('oscuro'); }
const botonTema = () => {
  const otro = tema() === 'claro' ? 'oscuro' : 'claro';
  return h('button.tema', { title: `Cambiar a modo ${otro}`, 'aria-label': `Cambiar a modo ${otro}`, onclick: () => { ponerTema(tema() === 'claro' ? 'oscuro' : 'claro'); try { localStorage.setItem('tema', tema()); } catch { /* vale para esta ventana */ } } }, h('span'));
};

// ---------------------------------------------------------------- diálogos

/** Abre un diálogo; alAceptar puede lanzar un error, que se enseña sin cerrar. */
function dialogo({ titulo, cuerpo, aceptar = 'Aceptar', peligro, alAceptar }) {
  const error = h('p.t-mal', { role: 'alert' });
  const ok = h('button.boton', { type: 'submit', clase: peligro ? 'peligro' : 'principal' }, aceptar);
  const d = h('dialog', { 'aria-label': titulo },
    h('form', {
      onsubmit: async (ev) => {
        ev.preventDefault();
        ok.disabled = true;
        error.textContent = '';
        try { if (await alAceptar() !== false) d.close(); } catch (e) { error.textContent = e.prueba ? `${e.message}. Prueba: ${e.prueba}` : e.message; }
        ok.disabled = false;
      },
    }, h('h2', titulo), cuerpo, error,
    h('div.acciones', h('button.boton', { type: 'button', onclick: () => d.close() }, 'Cancelar'), ok)));
  d.addEventListener('close', () => d.remove());
  document.body.append(d);
  d.showModal();
  return d;
}

/** En una base compartida hay que escribir su nombre; en la propia no se pregunta. */
function confirmarEn(e, titulo, explicacion) {
  if (e.personal) return Promise.resolve('');
  return new Promise(listo => {
    let ok = null;
    const campo = h('input', { type: 'text', autocomplete: 'off', spellcheck: false });
    dialogo({
      titulo, aceptar: 'Sí, hacerlo', peligro: true,
      cuerpo: [h('p', explicacion), h('label.campo', h('span', 'Escribe ', h('b', e.nombre), ' para confirmar'), campo)],
      alAceptar() {
        if (campo.value.trim() !== e.nombre) throw new Error(`Escribe ${e.nombre} tal cual`);
        ok = e.nombre;
      },
    }).addEventListener('close', () => listo(ok));
  });
}

// ---------------------------------------------------------------- comandos

let corriendo = false;

/** Corre una acción (el comando real de la CLI) y va enseñando su salida abajo. */
async function correr(titulo, datos) {
  if (corriendo) { avisar('Espera a que termine el comando anterior', true); return false; }
  corriendo = true;
  document.querySelectorAll('[data-corre]').forEach(b => { b.disabled = true; });
  const pre = h('pre'), punto = h('span.marca.cargando'), estado = h('span.tenue', 'corriendo…');
  const panel = h('section.salida', { 'aria-label': 'Salida' },
    h('header', punto, h('b', titulo), estado, h('span.crece'), h('button.boton', { onclick: () => panel.remove() }, 'Cerrar')), pre);
  $('.salida')?.remove();
  $('.marco').append(panel);
  let codigo = 1;
  try {
    const r = await llamar('POST', 'comando', { proyecto: P.ruta, datos });
    const lector = r.body.pipeThrough(new TextDecoderStream()).getReader();
    let cola = '';
    for (;;) {
      const { done, value } = await lector.read();
      if (done) break;
      const lineas = (cola + value).split('\n');
      cola = lineas.pop();
      for (const l of lineas) {
        const m = JSON.parse(l);
        if (m.t !== undefined) { pre.append(m.t); pre.scrollTop = pre.scrollHeight; } else codigo = m.codigo;
      }
    }
  } catch (e) {
    pre.append(e.message + (e.prueba ? `\n  prueba: ${e.prueba}` : ''));
  }
  corriendo = false;
  document.querySelectorAll('[data-corre]').forEach(b => { b.disabled = false; });
  punto.className = 'marca ' + (codigo === 0 ? 'bien' : 'mal');
  estado.textContent = codigo === 0 ? 'listo' : 'no se pudo';
  return codigo === 0;
}

async function accion(titulo, accionar, extra = {}, { confirmar } = {}) {
  const e = entorno();
  let confirmado = '';
  if (confirmar) {
    confirmado = await confirmarEn(e, `${titulo} en ${e.nombre}`, confirmar);
    if (confirmado === null) return false;
  }
  const ok = await correr(`${titulo} en ${e.nombre}`, { accion: accionar, entorno: e.nombre, confirmado, ...extra });
  await recargarProyecto();
  return ok;
}

// ---------------------------------------------------------------- carga

async function abrirProyecto(ruta) {
  P = await pedir('GET', 'proyecto', { proyecto: ruta });
  sessionStorage.setItem('proyecto', P.ruta); // al recargar se vuelve a este
  estados.clear();
  const antes = recordado('base');
  base = P.entornos.some(e => e.nombre === antes) ? antes : (P.entornos[0]?.nombre ?? null);
  vista = 'bases';
  capa = null;
  Editor.reiniciar();
  marco();
  P.entornos.forEach(e => cargarBase(e.nombre));
}

/** Vuelve a leer archivos y bases (después de un comando). */
async function recargarProyecto() {
  try {
    P = await dePro('GET', 'proyecto');
  } catch (e) { return fallo(e); }
  if (!entorno()) base = P.entornos[0]?.nombre ?? null;
  await Editor.recargar();
  const todas = P.entornos.map(e => cargarBase(e.nombre));
  pintar();
  await Promise.all(todas);
}

async function cargarBase(nombre) {
  const marca = { cargando: true, anterior: estados.get(nombre) };
  estados.set(nombre, marca);
  pintarLado();
  let d;
  try { d = await dePro('GET', 'entorno', { entorno: nombre }); } catch (e) { d = { error: e.message, prueba: e.prueba }; }
  if (estados.get(nombre) !== marca) return; // llegó otra carga más nueva
  estados.set(nombre, d);
  pintarLado();
  if (vista === 'bases') pintar(); else if (vista === 'sandbox' && nombre === 'sandbox') pintar();
  if (nombre === base) Editor.alCambiarBase();
}

function recordar(k, v) { try { localStorage.setItem(`${P.ruta}|${k}`, JSON.stringify(v)); } catch { /* sin espacio: no importa */ } }
function recordado(k) { try { return JSON.parse(localStorage.getItem(`${P.ruta}|${k}`)); } catch { return null; } }

/** Una base propia con tablas y un proyecto sin migraciones: se puede empezar desde lo que hay. */
const adoptable = (d) => !d.migraciones.length && d.con_tablas && d.entorno.personal;

/** Resume una base: { tono, titulo, detalle } */
function resumir(d) {
  if (!d || d.cargando) return { tono: 'cargando', titulo: 'Revisando' };
  if (d.error) return { tono: 'mal', titulo: 'No se pudo conectar', detalle: d.error, prueba: d.prueba };
  if (d.falta) return { tono: 'aviso', titulo: 'Esta rama todavía no tiene base', detalle: `Aplicar la crea a partir de la de tu rama de origen (rama ${d.rama || 'actual'}).` };
  const cuenta = (s) => d.migraciones.filter(m => m.situacion === s).length;
  const malas = cuenta('modificada') + cuenta('huerfana');
  const pend = cuenta('pendiente') + d.repetibles.filter(r => r.estado !== 'al_dia').length;
  if (malas) return { tono: 'mal', titulo: `${plural(malas, 'migración no cuadra', 'migraciones no cuadran')}`, detalle: 'Un archivo ya aplicado cambió o ya no existe: en Bases es el cuadro con marco.' };
  if (d.drift.length) return { tono: 'aviso', titulo: `${plural(d.drift.length, 'cambio', 'cambios')} a mano`, detalle: d.entorno.personal ? `${d.drift.length === 1 ? 'Conviértelo en una migración para compartirlo' : 'Conviértelos en una migración para compartirlos'}.` : 'Alguien cambió esta base sin usar Marga. Hasta resolverlo no se le puede aplicar nada.' };
  if (pend) return { tono: 'aviso', titulo: `${plural(pend, 'cambio por aplicar', 'cambios por aplicar')}`, pend };
  if (adoptable(d)) return { tono: 'aviso', titulo: 'Esta base ya tiene tablas', detalle: 'Adóptalas para que Marga empiece a seguirlas.' };
  return { tono: 'bien', titulo: 'Al día', detalle: d.migraciones.length ? '' : 'Todavía no hay migraciones.' };
}

// ---------------------------------------------------------------- las migraciones del mosaico

const partir = (id) => { const [v, ...resto] = id.split('_'), t = resto.join(' '); return [v, t.charAt(0).toUpperCase() + t.slice(1)]; };
const tituloDe = (id) => { const [v, t] = partir(id); return `${numero(v)}. ${t || id}`; };
/** Lo último que se supo de una base, para que no parpadee mientras se vuelve a leer. */
const conocido = (nombre) => { const d = estados.get(nombre); return d?.cargando && d.anterior?.migraciones ? d.anterior : d; };

/** Todas las migraciones que existen: las de tus archivos y las que solo están en alguna base. */
function columnasDelProyecto() {
  const por = new Map(P.migraciones.map(m => [m.id, { ...m, archivo: true }]));
  for (const { nombre } of P.entornos) for (const m of conocido(nombre)?.migraciones || []) if (!por.has(m.id)) por.set(m.id, { id: m.id, clase: 'otra', archivo: false });
  const columnas = [...por.values()].map(c => { const [version, titulo] = partir(c.id); return { ...c, version, titulo }; })
    .sort((a, b) => Number(a.version) - Number(b.version) || a.id.localeCompare(b.id));
  // Los objetos de sql/ se renuevan con cada cambio: siempre van al final.
  if (P.archivos.some(a => a.grupo === 'repetibles')) columnas.push({ id: '~sql', sql: true, archivo: true, version: '', titulo: 'Vistas y funciones' });
  return columnas;
}

function filaDe(e) {
  const d = conocido(e.nombre), r = resumir(d), por = new Map((d?.migraciones || []).map(m => [m.id, m]));
  const alDia = !!d?.repetibles && d.repetibles.every(f => f.estado === 'al_dia');
  const situacion = (c) => {
    if (c.sql) return alDia ? 'aplicada' : 'pendiente';
    const m = por.get(c.id);
    return !m ? 'pendiente' : m.situacion === 'modificada' || m.situacion === 'huerfana' ? 'mal' : m.aplicada_en ? 'aplicada' : 'pendiente';
  };
  const pend = d?.migraciones ? d.migraciones.filter(m => m.situacion === 'pendiente').length + d.repetibles.filter(x => x.estado !== 'al_dia').length : 0;
  const drift = d?.drift?.length || 0;
  return {
    nombre: e.nombre, color: colorDe(e.nombre), titulo: r.titulo, conectada: !!d?.migraciones, drift, situacion,
    // El cuadro inclinado ya dice que hay cambios a mano: aquí cabe lo que le falta.
    resumen: r.tono === 'mal' || r.tono === 'cargando' || d?.falta ? r.titulo : pend ? `${pend === 1 ? 'Le falta' : 'Le faltan'} ${pend}` : d.migraciones.length ? 'Completa' : r.titulo,
    pend: r.pend && !d.falta ? r.pend : 0, verbo: `Aplicar ${r.pend}`,
  };
}

// ---------------------------------------------------------------- marco

const SECCIONES = [['bases', 'Bases'], ['editor', 'Editor'], ['cambios', 'Cambios'], ['esquema', 'Esquema'], ['sandbox', 'Sandbox'], ['equipo', 'Equipo']];

function marco() {
  document.title = `${P.nombre} — Marga`;
  $('#app').replaceChildren(h('div.marco',
    h('header.cabecera',
      h('button.proyecto', { title: `${P.ruta}\nCambiar de proyecto`, onclick: () => bienvenida().catch(fallo) }, P.nombre),
      h('nav', { 'aria-label': 'Secciones' }, SECCIONES.map(([id, t]) => h('button', { 'data-vista': id, onclick: () => ir(id) }, t))),
      h('div.elegir-base'), botonTema()),
    h('main.vista')));
  pintarLado();
  pintar();
}

/** Lo que rodea a la pantalla: la sección actual, las bases para elegir y el color de la elegida. */
function pintarLado() {
  const caja = $('.elegir-base');
  if (!caja) return;
  document.querySelectorAll('[data-vista]').forEach(b => b.dataset.vista === vista ? b.setAttribute('aria-current', 'page') : b.removeAttribute('aria-current'));
  $('.marco').dataset.color = vista === 'equipo' ? 'azul' : vista === 'sandbox' ? colorDelSandbox() : base ? colorDe(base) : 'gris';
  const aqui = base && ['editor', 'cambios', 'esquema'].includes(vista);
  caja.replaceChildren(...(aqui ? P.entornos.map(e => {
    const r = resumir(estados.get(e.nombre));
    return h('button', { 'aria-pressed': String(e.nombre === base), title: r.titulo, 'data-base': e.nombre, 'data-color': colorDe(e.nombre), onclick: () => elegirBase(e.nombre) }, h('span.marca', { clase: r.tono }), e.nombre);
  }) : []));
  document.querySelectorAll('.cabeza-panel').forEach(pintarCabeza);
}
const colorDelSandbox = () => P.sandbox ? colorDe('sandbox') : 'morado';

/** El nombre de la base elegida y su hilera, arriba del panel de color. */
function pintarCabeza(caja) {
  const e = entorno();
  if (!e) return;
  const d = conocido(e.nombre), f = filaDe(e);
  caja.replaceChildren(h('p.nombre-base', { title: e.url }, e.nombre),
    d?.migraciones ? crearTira(h, { cuadros: columnasDelProyecto().filter(c => !c.sql).map(c => f.situacion(c) !== 'pendiente'), drift: f.drift }) : h('p', f.titulo));
}
const cabezaPanel = () => { const c = h('div.cabeza-panel'); pintarCabeza(c); return c; };
/** Una pantalla con su panel de color a la izquierda. */
const conPanel = (panel, ...cuerpo) => h('div.con-panel', h('aside.panel', panel), h('div.cuerpo', cuerpo));

function elegirBase(n) {
  base = n;
  capa = null;
  recordar('base', n);
  pintarLado();
  if (vista !== 'editor') pintar();
  Editor.alCambiarBase();
}
function ir(v) { vista = v; pintarLado(); pintar(); }

function pintar() {
  const v = $('.vista');
  if (!v) return;
  if (!base && vista !== 'equipo') return v.replaceChildren(sinBases());
  if (vista === 'editor') return Editor.pintar(v);
  ({ cambios: pintarCambios, esquema: pintarEsquema, sandbox: pintarSandbox, equipo: pintarEquipo, bases: pintarBases })[vista](v);
}

const sinBases = () => h('div.hoja', h('h1', 'Conecta tu base de datos'),
  h('p', 'Agrega la base en la que trabajas. La contraseña se queda en tu computadora: Marga la guarda en .marga/entornos.json, que no se sube a git.'),
  h('div', h('button.boton.principal', { onclick: agregarBase }, 'Agregar una base')));

function agregarBase() {
  const ejemplo = { postgresql: 'postgres://usuario:clave@localhost:5432/tienda?sslmode=disable', mysql: 'mysql://usuario:clave@localhost:3306/tienda', sqlserver: 'sqlserver://sa:Clave123@localhost:1433?database=tienda' };
  const nombre = h('input', { type: 'text', value: P.entornos.length ? '' : 'dev', placeholder: 'dev, staging, prod…', autocomplete: 'off', spellcheck: false });
  const url = h('input', { type: 'text', placeholder: ejemplo[P.motor] || ejemplo.postgresql, autocomplete: 'off', spellcheck: false });
  const compartida = h('input', { type: 'checkbox' });
  dialogo({
    titulo: 'Agregar una base', aceptar: 'Agregar y probar',
    cuerpo: [h('label.campo', 'Nombre', nombre), h('label.campo', 'Cadena de conexión', url),
      h('label.casilla', compartida, 'La usa todo el equipo (solo se podrá consultar desde el editor)')],
    async alAceptar() {
      const n = nombre.value.trim();
      if (P.entornos.some(e => e.nombre === n)) throw new Error(`Ya hay una base que se llama ${n}`);
      if (!/^[a-zA-Z][\w-]{0,31}$/.test(n)) throw new Error('El nombre lleva letras, números, - y _, y empieza con letra');
      if (!url.value.trim()) throw new Error('Escribe la cadena de conexión');
      if (!await correr('Agregar ' + n, { accion: 'agregar-entorno', entorno: n, url: url.value, compartido: compartida.checked })) throw new Error('No se pudo agregar: revisa la salida');
      base = n;
      recordar('base', n);
      correr('Probar ' + n, { accion: 'probar-entorno', entorno: n });
      await recargarProyecto();
    },
  });
}

// ---------------------------------------------------------------- Bases

const SITUACION = {
  aplicada: { tono: 'bien', texto: 'aplicada' }, pendiente: { tono: 'aviso', texto: 'pendiente' }, modificada: { tono: 'mal', texto: 'el archivo cambió después de aplicarse' },
  huerfana: { tono: 'mal', texto: 'aplicada, pero no existe el archivo' }, renumerada: { tono: 'bien', texto: 'aplicada con otro número' },
};

const corre = (texto, clase, alHacer, op = {}) => h('button.boton', { clase, onclick: alHacer, 'data-corre': true, disabled: corriendo, ...op }, texto);

/** Los cambios, como frases. */
const listaFrases = (xs, quien) => h('ul.frases', xs.map(x => h('li', { title: x }, enFrase(x, quien))));

/** Los primeros cambios a mano; los demás se abren aparte para no tapar el mosaico. */
function resumenDeCambios(e, xs) {
  const quien = e.personal ? 'tu' : 'alguien';
  if (xs.length <= 3) return listaFrases(xs, quien);
  const lista = listaFrases(xs.slice(0, 2), quien);
  lista.append(h('li', h('button.enlace', { onclick: () => e.personal ? ir('cambios') : dialogo({ titulo: `Cambios a mano en ${e.nombre}`, aceptar: 'Listo', cuerpo: h('div.larga', listaFrases(xs, quien)), alAceptar() {} }) }, `y ${xs.length - 2} más`)));
  return lista;
}

let mosaico = null;
function pintarBases(v) {
  if (!v.querySelector('.bases')) {
    const caja = h('div.caja-mosaico');
    v.replaceChildren(h('div.bases', caja, h('aside.ficha.oculto'), h('section.estado', { 'aria-label': 'Estado' })));
    mosaico = crearMosaico(caja, {
      h, alElegirBase: elegirBase, alElegirCapa: (id) => { capa = capa === id ? null : id; pintarBases(v); },
      alAplicar: (n) => { elegirBase(n); aplicar(); },
    });
  }
  const columnas = columnasDelProyecto(), c = columnas.find(x => x.id === capa);
  if (!c) capa = null;
  const ficha = v.querySelector('.ficha');
  ficha.classList.toggle('oculto', !c);
  ficha.replaceChildren(...(c ? fichaDeMigracion(c).flat(3).filter(Boolean) : []));
  mosaico.pintar({ columnas, filas: P.entornos.map(filaDe), base, capa });
  v.querySelector('.estado').replaceChildren(...estadoDeBase().flat(3).filter(Boolean));
}

const aplicar = () => accion('Aplicar', 'up', {}, { confirmar: 'Se aplicará todo lo pendiente en una base que usan otras personas.' });

/** La franja de abajo: qué le pasa a la base elegida y qué se puede hacer. */
function estadoDeBase() {
  const e = entorno(), d = conocido(base), r = resumir(d), listo = d && !d.cargando && !d.error;
  const ultima = listo ? d.migraciones.filter(m => m.aplicada_en).at(-1) : null;
  const viejas = listo ? d.repetibles.filter(x => x.estado !== 'al_dia') : [];
  const deQuien = e.produccion ? 'producción' : e.nombre === 'sandbox' ? 'base desechable' : e.personal ? 'tu base' : 'compartida por el equipo';
  return [
    h('div.que-pasa', h('h1', h('b', e.nombre), h('span', r.titulo)),
      listo && d.drift.length ? resumenDeCambios(e, d.drift) : null, r.detalle && h('p', r.detalle), r.prueba && h('p', 'Prueba: ', h('code', r.prueba)),
      viejas.length ? h('p', 'Por aplicar en sql/: ', viejas.map((x, i) => [i ? ', ' : '', h('button.enlace', { onclick: () => Editor.abrir(x.archivo) }, x.archivo.split('/').slice(1).join('/'))])) : null,
      listo && !d.migraciones.length && !adoptable(d) && !d.drift.length ? h('p', 'Cambia tu base desde el editor y crea la primera migración en Cambios.') : null),
    h('div.que-hacer',
      listo && (r.pend || d.falta) ? [corre(d.falta ? 'Crear y aplicar' : `Aplicar ${r.pend}`, 'principal', aplicar), corre('Ver el SQL', '', () => accion('Simular', 'simular'))] : null,
      listo && adoptable(d) ? corre('Adoptar estas tablas', 'principal', () => accion('Adoptar', 'adoptar'), { title: 'Crea la primera migración con lo que la base ya tiene' }) : null,
      listo && d.drift.length ? [e.personal && h('button.boton.principal', { onclick: () => ir('cambios') }, 'Crear migración'),
        corre(d.drift.length === 1 ? 'Aceptarlo así' : 'Aceptarlos así', '', () => accion('Aceptar cambios', 'aceptar-drift', {}, { confirmar: 'Marga tomará el estado actual como el correcto, sin crear una migración.' }))] : null,
      ultima ? corre('Revertir la última', '', () => revertir(ultima), { title: `${tituloDe(ultima.id)} (${hora(ultima.aplicada_en)}, ${ultima.aplicada_por})` }) : null,
      ultima && e.personal ? corre('Probar todas', '', () => accion('Probar', 'verificar'), { title: 'Las aplica y revierte en una base desechable' }) : null),
    h('footer', h('span.corta', { title: e.url }, [deQuien, d?.rama && `rama ${d.rama}`, e.url].filter(Boolean).join(', ')), h('span.crece'),
      h('button.enlace', { onclick: () => elegirColor(e) }, 'Cambiar su color'), h('button.enlace', { onclick: agregarBase }, 'Agregar una base'), h('button.enlace', { onclick: recargarProyecto }, 'Actualizar')),
  ];
}

function elegirColor(e) {
  const actual = colorDe(e.nombre);
  const opciones = COLORES.map(([c, t]) => h('label', { 'data-color': c }, h('input', { type: 'radio', name: 'color', value: c, checked: c === actual }), h('span', t)));
  dialogo({
    titulo: `El color de ${e.nombre}`, aceptar: 'Usar este', cuerpo: h('div.paleta', { role: 'radiogroup', 'aria-label': 'Color' }, opciones),
    alAceptar() {
      const c = opciones.map(o => $('input', o)).find(i => i.checked).value, de = recordado('colores') || {}, dueno = [...colores()].find(([n, x]) => x === c && n !== e.nombre)?.[0];
      // Dos bases iguales se confundirían: si otra lo tenía, se intercambian.
      recordar('colores', { ...de, [e.nombre]: c, ...(dueno && { [dueno]: actual }) });
      pintarLado(); pintar();
    },
  });
}

let pedidoFicha = 0;
function fichaDeMigracion(c) {
  const codigo = h('div.codigo');
  const en = c.sql ? [] : P.entornos.map(e => [e, conocido(e.nombre)?.migraciones?.find(m => m.id === c.id), !!conocido(e.nombre)?.migraciones]);
  const riesgo = en.map(([, m]) => m?.riesgo).find(Boolean), ruta = P.archivos.find(a => a.grupo === 'migraciones' && nombreArchivo(a.ruta) === `${c.id}.up.sql`)?.ruta;
  if (ruta) {
    const n = ++pedidoFicha;
    dePro('GET', 'archivo', { ruta }).then(a => { if (n === pedidoFicha) mostrarSQL(codigo, P.motor, a.contenido.trimEnd()); }).catch(fallo);
  }
  return [
    h('header', h('button.cerrar-ficha', { 'aria-label': 'Volver a la base', onclick: () => { capa = null; pintar(); } }, '×'), h('h1', c.titulo), h('p.tenue', c.sql ? 'Los objetos de sql/ se escriben completos y se vuelven a aplicar cada vez que cambian, siempre después de las migraciones.' : `Migración ${numero(c.version)}. ${HACE[c.clase]}.`)),
    c.sql ? h('section', h('ul.renglones', P.archivos.filter(a => a.grupo === 'repetibles').map(a => h('li', h('button', { onclick: () => Editor.abrir(a.ruta) }, a.ruta))))) : null,
    en.length ? h('section', h('ul.renglones', en.map(([e, m, hay]) => h('li', { 'data-color': colorDe(e.nombre) }, h('span.marca', { clase: m && m.situacion !== 'pendiente' ? 'bien' : 'aviso' }), h('b.crece', e.nombre),
      m ? h('span', { clase: SITUACION[m.situacion].tono === 'mal' ? 't-mal' : 'tenue' }, m.situacion === 'aplicada' ? hora(m.aplicada_en) : SITUACION[m.situacion].texto + (m.fuera_de_orden ? ', fuera de orden' : '')) : h('span.tenue', hay ? 'no la tiene' : 'sin conexión'))))) : null,
    riesgo && riesgo !== 'bajo' ? h('section', h('p', h('b', `Riesgo ${riesgo}. `), 'Revísala antes de aplicarla en una base con datos.')) : null,
    ruta ? h('section', h('h2', 'Lo que aplica'), codigo, h('div.fila', h('button.boton', { onclick: () => Editor.abrir(ruta) }, 'Abrir en el editor'))) : null,
    !c.sql && !c.archivo ? h('section', h('p', 'Está aplicada en una base, pero no tienes su archivo. Si la tiene tu equipo, bájala en Equipo o con git pull.')) : null,
  ];
}

async function revertir(m) {
  const e = entorno();
  if (!e.personal) return accion('Revertir la última', 'down', {}, { confirmar: `Se deshará ${m.id} en una base que usan otras personas. Lo que guardaba (columnas, tablas) se pierde.` });
  dialogo({
    titulo: 'Revertir la última migración', aceptar: 'Revertir', peligro: true,
    cuerpo: h('p', 'Se correrá el DOWN de ', h('code', m.id), ` en ${e.nombre}. Los datos de las columnas o tablas que creó se pierden.`),
    alAceptar() { accion('Revertir la última', 'down'); },
  });
}

// ---------------------------------------------------------------- Cambios

/** El número que tendría la siguiente; vacío si las versiones no son números corridos. */
function siguiente() {
  const vs = P.migraciones.map(m => partir(m.id)[0]);
  return vs.every(v => /^\d{1,6}$/.test(v)) ? String(Math.max(0, ...vs.map(Number)) + 1) : '';
}

let pedidoCambios = 0;
async function pintarCambios(v, renombres = [], escrito = '') {
  const e = entorno(), n = ++pedidoCambios;
  const mensaje = (titulo, texto, ...mas) => v.replaceChildren(conPanel(cabezaPanel(), h('div.hoja', h('h1', titulo), texto && h('p', texto), mas.length ? h('div.fila', mas) : null)));
  if (!e.personal) return mensaje(`${e.nombre} es compartida`, 'Las migraciones se crean desde tu propia base. Elige la tuya arriba a la derecha.');
  if (!v.querySelector('.previa')) mensaje('Comparando…', '');
  let c;
  try { c = await dePro('POST', 'cambios', { datos: { entorno: e.nombre, renombres } }); } catch (err) {
    if (n === pedidoCambios) mensaje('No se pudo comparar', err.message);
    return;
  }
  if (n !== pedidoCambios || vista !== 'cambios') return;
  if (!c.cambios.length) {
    return mensaje('No hay cambios', 'Haz un ALTER, un CREATE o lo que necesites, marca «Guardar en la base» y vuelve aquí.',
      h('button.boton.principal', { onclick: () => ir('editor') }, 'Ir al editor'), h('button.boton', { onclick: () => pintarCambios(v) }, 'Volver a comparar'));
  }
  const cambios = conRenombres(c.cambios, c.renombres.filter(r => r.elegido).map(r => r.texto)), uno = cambios.length === 1;
  const pend = conocido(base)?.migraciones?.some(m => m.situacion === 'pendiente');
  const sugerido = sugerirNombre(cambios), num = siguiente();
  const campo = h('input', { type: 'text', id: 'que-cambiaste', value: escrito || sugerido, placeholder: 'agregar teléfono a clientes', autocomplete: 'off' });
  const deLaPersona = () => campo.value === sugerido ? '' : campo.value; // lo sugerido se vuelve a calcular; lo escrito se respeta
  const crear = h('button.boton.principal', { type: 'submit', 'data-corre': true, disabled: corriendo || pend }, num ? `Crear la migración ${num}` : 'Crear migración');
  const up = h('div.codigo'), down = h('div.codigo'), peor = ['alto', 'medio', 'bajo'].find(k => c.riesgo.some(x => x.nivel === k));
  v.replaceChildren(conPanel([cabezaPanel(), h('p', `${plural(cambios.length, 'cambio hecho a mano', 'cambios hechos a mano')}, todavía sin migración.`), h('div.grande', { 'aria-hidden': 'true' }, h('span.cuadro.inclinada', String(cambios.length)))],
    h('div.hoja', h('div.titular', h('h1', uno ? enFrase(cambios[0]) : `Hiciste ${cambios.length} cambios en ${e.nombre}`), h('button.enlace', { onclick: () => pintarCambios(v, renombres, deLaPersona()) }, 'Volver a comparar')),
      uno ? null : listaFrases(cambios, 'tu'),
      c.renombres.length ? h('section', h('h2', '¿Renombraste algo?'),
        h('p', 'Si no lo marcas, se borra y se crea de nuevo, y en las demás bases se pierden sus datos.'),
        h('div.pila', c.renombres.map(r => h('label.casilla', h('input', {
          type: 'checkbox', checked: r.elegido,
          onchange: (ev) => pintarCambios(v, ev.target.checked ? [...renombres, r.opcion] : renombres.filter(x => x !== r.opcion), deLaPersona()),
        }), h('code', r.texto))))) : null,
      h('div.previa', h('section', h('h2', 'Aplicar'), up), h('section', h('h2', 'Deshacer'), down)),
      peor || c.avisos.length ? h('section', h('h2', peor ? `Riesgo ${peor}` : 'Ten en cuenta'),
        h('ul.pila', c.riesgo.map(x => h('li', c.riesgo.length > 1 && h('b', `${x.nivel}: `), x.mensaje, x.sugerencia && h('span.tenue', ' ' + x.sugerencia))), c.avisos.map(a => h('li', a)))) : null),
    h('form.fija', {
      onsubmit: async (ev) => {
        ev.preventDefault();
        if (!campo.value.trim()) { avisar('Escribe qué cambiaste', true); return campo.focus(); }
        const antes = new Set(P.archivos.map(a => a.ruta));
        if (await accion('Crear migración', 'commit', { descripcion: campo.value, renombres })) {
          const nueva = P.archivos.find(a => !antes.has(a.ruta) && a.ruta.endsWith('.up.sql'));
          if (nueva) Editor.abrir(nueva.ruta);
        }
      },
    }, h('label', { htmlFor: 'que-cambiaste' }, '¿Qué cambiaste?'), h('div.fila', campo, crear), pend ? h('p', 'Primero aplica lo pendiente en esta base.') : null)));
  mostrarSQL(up, e.motor, c.up.trimEnd() || '-- Estos cambios no se pueden generar solos: escribe la migración a mano.');
  mostrarSQL(down, e.motor, c.down.trimEnd());
}

// ---------------------------------------------------------------- Esquema

let pedidoEsquema = 0;
async function pintarEsquema(v) {
  const n = ++pedidoEsquema, ficha = h('div.ficha-tabla'), mapa = h('div.mapa');
  if (!v.querySelector('.mapa')) v.replaceChildren(conPanel(cabezaPanel(), h('p.centro', 'Leyendo el esquema…')));
  let d;
  const mensaje = (titulo, texto) => v.replaceChildren(conPanel(cabezaPanel(), h('div.hoja', h('h1', titulo), h('p', texto))));
  try { d = await dePro('GET', 'esquema', { entorno: base }); } catch (e) {
    if (n === pedidoEsquema) mensaje(`No se pudo leer ${base}`, e.message);
    return;
  }
  if (n !== pedidoEsquema || vista !== 'esquema') return;
  const tablas = d.objetos.filter(o => o.tipo === 'tabla'), otros = d.objetos.filter(o => o.tipo !== 'tabla');
  if (!d.objetos.length) return mensaje(`${base} está vacía`, 'Crea una tabla en el editor o aplica tus migraciones.');
  const usadaPor = (t) => tablas.filter(o => o.fks?.some(f => f.tabla === t.nombre) && o !== t);
  const ver = (o) => {
    const saltos = (titulo, xs) => xs.length ? h('section', h('h3', titulo), h('ul.renglones', xs.map(x => h('li', h('button', { onclick: () => { esquema.elegir(x, true); ver(tablas.find(t => t.nombre === x)); } }, x))))) : null;
    const abajo = usadaPor(o).map(t => t.nombre);
    ficha.replaceChildren(...[
      h('header', h('button.cerrar-ficha', { 'aria-label': 'Volver al resumen', onclick: () => { esquema.elegir(null); resumen(); } }, '×'), o.tipo !== 'tabla' && h('p', o.tipo.replace('_', ' ')), h('h1', o.nombre)),
      o.tipo === 'tabla' ? [saltos('Depende de', [...new Set((o.fks || []).map(f => f.tabla))].filter(x => x !== o.nombre && tablas.some(t => t.nombre === x))), saltos(abajo.length === 1 ? 'De ella depende' : 'De ella dependen', abajo)] : null,
      h('div.fila', o.tipo === 'tabla' || o.tipo.startsWith('vista') ? h('button.boton.principal', { onclick: () => { ir('editor'); Editor.verDatos(o.nombre); } }, 'Ver datos') : null, h('button.boton', { onclick: () => Editor.verDDL(o) }, 'Ver su SQL')),
    ].flat(3).filter(Boolean));
  };
  const resumen = () => ficha.replaceChildren(...[h('p', `${plural(tablas.length, 'tabla', 'tablas')}. Elige una para ver de qué depende.`),
    otros.length ? h('section', h('h3', 'Además de las tablas'), h('ul.renglones', otros.map(o => h('li', h('button', { onclick: () => { esquema.elegir(null); ver(o); } }, h('span.corta.crece', o.nombre), h('span', o.tipo.replace('_', ' '))))))) : null].filter(Boolean));
  v.replaceChildren(conPanel([cabezaPanel(), ficha], mapa));
  const esquema = crearEsquema(mapa, { h, tipoCorto, alElegir: ver });
  esquema.pintar(tablas);
  resumen();
}

// ---------------------------------------------------------------- Sandbox

function pintarSandbox(v) {
  const x = P.sandbox;
  const cabeza = [h('p.nombre-base', 'sandbox'), h('p', 'Una base desechable para probar un cambio antes de tocar la tuya.')];
  if (!x) {
    const propias = P.entornos.filter(e => e.personal);
    if (!propias.length) return v.replaceChildren(conPanel(cabeza, h('div.hoja', h('h1', 'Necesitas una base propia'), h('p', 'El sandbox se crea a partir de tu base de desarrollo.'))));
    const de = h('select', { id: 'sandbox-de' }, propias.map(e => h('option', { value: e.nombre }, e.nombre)));
    if (entorno()?.personal) de.value = base;
    const seeds = h('input', { type: 'checkbox' });
    return v.replaceChildren(conPanel(cabeza, h('div.hoja', h('h1', 'No hay un sandbox'),
      h('p', 'Se crea en el mismo servidor, sin tus datos. Al terminar lo aceptas o lo descartas, y en los dos casos se borra.'),
      h('label.campo.corto', { htmlFor: 'sandbox-de' }, 'A partir de', de), P.archivos.some(a => a.grupo === 'seeds') ? h('label.casilla', seeds, 'Cargar los datos de prueba') : null,
      h('div.fila', corre('Crear sandbox', 'principal', async () => {
        const e = P.entornos.find(q => q.nombre === de.value);
        if (await correr('Crear sandbox', { accion: 'sandbox-crear', entorno: e.nombre, opcion: seeds.checked })) { await recargarProyecto(); if (P.sandbox) elegirBase('sandbox'); }
      })))));
  }
  const d = conocido('sandbox'), r = resumir(d), sueltos = d?.drift?.length, k = x.nuevas.length;
  const hacer = async (titulo, accionar, opcion) => { const ok = await correr(titulo, { accion: accionar, opcion }); await recargarProyecto(); return ok; };
  const riesgo = h('input', { type: 'checkbox' });
  const columnas = columnasDelProyecto().filter(c => !c.sql).map(c => ({ ...c, nueva: x.nuevas.includes(c.id) }));
  const tieneOrigen = conocido(x.origen)?.migraciones, origen = P.entornos.find(e => e.nombre === x.origen);
  v.replaceChildren(conPanel([...cabeza, h('div.crece'), h('p', `Salió de ${x.origen}, ${hora(x.creado_en)}`), h('div.fila', h('button.boton', { clase: sueltos ? '' : 'principal', onclick: () => { elegirBase('sandbox'); ir('editor'); } }, 'Trabajar en él'))],
    h('div.hoja', h('div.pila', h('h1', !k ? 'Todavía no tiene nada nuevo' : k === 1 ? `Tiene 1 migración nueva: ${partir(x.nuevas[0])[1]}` : `Tiene ${k} migraciones nuevas`),
      sueltos ? h('p', `Y ${plural(sueltos, 'cambio', 'cambios')} a mano: conviértelos en una migración antes de probar.`) : r.tono === 'mal' ? h('p', `${r.titulo}. ${r.detalle || ''}`) : null),
    sueltos ? h('div.fila', h('button.boton.principal', { onclick: () => { elegirBase('sandbox'); ir('cambios'); } }, 'Crear migración')) : null,
    columnas.length ? crearComparacion(h, columnas, [
      { nombre: 'sandbox', color: colorDelSandbox(), tiene: (c) => !!d?.migraciones?.find(m => m.id === c.id)?.aplicada_en },
      origen && tieneOrigen && { nombre: x.origen, color: colorDe(x.origen), tiene: (c) => !!tieneOrigen.find(m => m.id === c.id)?.aplicada_en }].filter(Boolean)) : null,
    k > 1 ? h('ul.renglones', x.nuevas.map(id => h('li', h('button', { onclick: () => Editor.abrir(P.archivos.find(a => nombreArchivo(a.ruta) === id + '.up.sql')?.ruta) }, tituloDe(id))))) : null,
    h('div.dos',
      h('section', h('h2', '¿Funcionó?'), h('p', `Probar aplica, revierte y vuelve a aplicar lo nuevo. Aceptar hace esa prueba, lo aplica en ${x.origen} y borra el sandbox.`),
        h('label.casilla', riesgo, 'Permitir migraciones de riesgo alto'),
        h('div.fila', { 'data-color': colorDe(x.origen) }, corre(`Aceptar en ${x.origen}`, 'de-color', () => hacer('Aceptar el sandbox', 'sandbox-aceptar', riesgo.checked), { disabled: corriendo || !k || !!sueltos }),
          corre('Probar', '', () => hacer('Probar el sandbox', 'sandbox-probar', riesgo.checked), { disabled: corriendo || !k }))),
      h('section', h('h2', '¿No era por ahí?'), h('p', `Descartar borra la base y todo lo que hiciste en ella. ${x.origen} se queda como está.`),
        h('div.fila', corre('Descartar', '', () => {
          const borrar = h('input', { type: 'checkbox' });
          dialogo({ titulo: 'Descartar el sandbox', aceptar: 'Descartar', peligro: true,
            cuerpo: [h('p', 'La base se borra. Esto no se puede deshacer.'), x.escritas.length ? h('label.casilla', borrar, `Borrar también ${x.escritas.length === 1 ? 'la migración que escribiste' : `las ${x.escritas.length} migraciones que escribiste`} en él`) : null],
            alAceptar() { hacer('Descartar el sandbox', 'sandbox-descartar', borrar.checked); } });
        })))),
    )));
}

// ---------------------------------------------------------------- Equipo

let pedidoEquipo = 0;
async function pintarEquipo(v) {
  const n = ++pedidoEquipo;
  let panel = [h('p.nombre-base', 'Equipo'), h('p', 'Las migraciones que compartes a través de un servidor de Marga.')];
  if (!v.querySelector('.de-equipo')) v.replaceChildren(conPanel(panel, h('div.hoja.de-equipo', h('p', 'Consultando…'))));
  let q;
  try { q = await dePro('GET', 'equipo'); } catch (e) { return fallo(e); }
  if (n !== pedidoEquipo || vista !== 'equipo') return;
  const poner = (...xs) => v.replaceChildren(conPanel(panel, h('div.hoja.de-equipo', xs)));
  const hacer = async (titulo, datos) => { const ok = await correr(titulo, datos); await recargarProyecto(); return ok; };
  if (!q.usuario && !q.email) return poner(entrarAlServidor(q, v, hacer));
  panel = [panel[0], h('p', q.repo ? `Rama ${q.rama}` : panel[1].textContent), h('div.crece'), h('p', `Entraste como ${q.usuario || q.email} en ${q.servidor.replace(/^https?:\/\//, '')}`), h('div.fila', h('button.boton', { onclick: () => hacer('Cerrar sesión', { accion: 'logout' }) }, 'Cerrar sesión'))];
  if (!q.repo) { const elegir = await elegirRepo(q.servidor, hacer); return n === pedidoEquipo && vista === 'equipo' ? poner(elegir) : undefined; }
  if (q.problema) return poner(h('h1', 'El servidor no responde'), h('p', q.problema), h('div.fila', h('button.boton.principal', { onclick: () => pintarEquipo(v) }, 'Volver a intentar')));

  const bajar = q.por_bajar.length, enviar = q.por_enviar.length, solo = new Set(q.por_enviar);
  const lejos = q.por_bajar.filter(c => /^\d+_/.test(c.mensaje)).map(c => { const [version, titulo] = partir(c.mensaje); return { id: c.mensaje, version, titulo, nueva: true, lejos: true }; });
  const columnas = [...columnasDelProyecto().filter(c => c.archivo && !c.sql), ...lejos].sort((a, b) => Number(a.version) - Number(b.version));
  poner(
    h('h1', bajar && enviar ? `Te ${bajar === 1 ? 'falta' : 'faltan'} ${bajar} y tienes ${enviar} sin enviar` : bajar ? `Te ${bajar === 1 ? 'falta 1 migración' : `faltan ${bajar} migraciones`} del equipo` : enviar ? `Tienes ${plural(enviar, 'migración', 'migraciones')} sin enviar` : 'Todo está compartido'),
    columnas.length ? crearComparacion(h, columnas, [{ nombre: 'Servidor', color: 'azul', tiene: (c) => c.lejos || !solo.has(c.id) }, { nombre: 'Tú', color: 'neutro', tiene: (c) => !c.lejos }]) : null,
    bajar ? h('section', h('h2', 'Del equipo'), h('ul.renglones', q.por_bajar.map(c => h('li', h('b.crece', /^\d+_/.test(c.mensaje) ? tituloDe(c.mensaje) : c.mensaje), h('span.tenue', c.autor))))) : null,
    enviar ? h('section', h('h2', 'Solo las tienes tú'), h('ul.renglones', q.por_enviar.map(id => h('li', h('b', tituloDe(id)))))) : null,
    h('p', bajar && enviar ? 'Baja primero lo que falte y después envía lo tuyo.' : bajar ? 'Al bajarla se agrega a tu proyecto; aplicarla en tu base es otro paso.' : 'Tu equipo ve lo que creas cuando lo envías. Enviar también comparte tus vistas y funciones de sql/.'),
    h('div.fila', corre(bajar ? `Bajar ${bajar}` : 'Bajar', bajar ? 'de-color' : '', () => hacer('Bajar', { accion: 'pull' })),
      corre(enviar ? `Enviar ${enviar}` : 'Enviar', enviar && !bajar ? 'de-color' : '', () => hacer('Enviar', { accion: 'push' })),
      h('a.boton', { href: `${q.servidor}/pages/commits.html?repo=${q.repo}`, target: '_blank', rel: 'noopener' }, 'Abrir en la web')));
}

function entrarAlServidor(q, v, hacer) {
  const servidor = h('input', { type: 'text', value: q.servidor || 'http://localhost:8080', spellcheck: false }), email = h('input', { type: 'email', autocomplete: 'username' }), clave = h('input', { type: 'password', autocomplete: 'current-password' });
  return h('section.entrar', h('h1', q.servidor ? 'Entra a tu servidor' : 'Este proyecto vive solo en tu computadora'),
    h('p', q.servidor ? 'Para enviar y bajar migraciones.' : 'Puedes seguir así y compartirlo con git. Si tu equipo tiene un servidor de Marga, entra aquí.'),
    h('form.pila.corto', { onsubmit: async (ev) => {
      ev.preventDefault();
      const s = servidor.value.trim().replace(/\/+$/, '');
      const ok = await correr('Entrar', { accion: 'login', servidor: s, email: email.value.trim(), clave: clave.value });
      clave.value = '';
      if (!ok) return;
      if (q.servidor) return pintarEquipo(v);
      $('.de-equipo', v)?.replaceChildren(await elegirRepo(s, hacer));
    } }, h('label.campo', 'Servidor', servidor), h('label.campo', 'Email', email), h('label.campo', 'Contraseña', clave), h('p.tenue', 'La contraseña no se guarda: se cambia por un token de esta computadora.'),
    h('div', h('button.boton.principal', { type: 'submit', 'data-corre': true, disabled: corriendo }, 'Entrar'))));
}

async function elegirRepo(servidor, hacer) {
  let xs;
  try { xs = (await dePro('GET', 'equipo/proyectos', { servidor })).proyectos; } catch (e) { return h('section.entrar', h('h1', 'No se pudieron leer tus proyectos'), h('p', e.message)); }
  return h('section.entrar', h('h1', 'Elige el proyecto del servidor'), h('p', `Se muestran los de ${MOTORES[P.motor]} donde puedes escribir. Para crear uno nuevo, usa la web.`),
    xs.length ? h('ul.renglones', xs.map(x => h('li', h('button', { 'data-corre': true, onclick: () => hacer(`Vincular con ${x.nombre}`, { accion: 'link', servidor, repo: x.id }) }, h('b.crece', x.nombre), h('span.tenue', x.dueno))))) : h('p', 'No tienes ninguno todavía.'));
}

// ---------------------------------------------------------------- Editor

const Editor = (() => {
  let raiz = null;          // el DOM del editor: se conserva al cambiar de vista
  let cm = null;
  let docs = [];            // { id, ruta?, titulo, texto, guardado, version, resultado }
  let activo = null;
  let panel = 'archivos';
  let filtro = '';
  let consulta = null;      // AbortController de la que está corriendo
  let guardarEnBase = false;
  const esquemas = new Map(); // base -> { objetos }
  const abiertas = new Set(); // tablas desplegadas
  const doc = () => docs.find(d => d.id === activo);
  const sucio = (d) => !!d.ruta && d.texto !== d.guardado;
  const rotulo = (hay) => `Ejecutar${hay ? ' selección' : ''} en ${base}`;

  function reiniciar() {
    raiz = null; cm = null; docs = []; activo = null; filtro = ''; guardarEnBase = false;
    esquemas.clear(); abiertas.clear();
  }

  function construir() {
    raiz = h('div.trabajo',
      h('div.arbol.panel', h('div.cabeza-panel'), h('div.pestanas2', { role: 'tablist' },
        ...[['archivos', 'Archivos'], ['tablas', 'Tablas']].map(([id, t]) => h('button', { role: 'tab', 'data-panel': id, onclick: () => { panel = id; pintarArbol(); } }, t))), h('div.ramas')),
      h('div.mesa', h('div.documentos', { role: 'tablist' }), h('div.lienzo'), h('div.barra-caja'), h('div.resultado.oculto')));
    cm = crearEditor($('.lienzo', raiz), {
      alCambiar(id, texto) {
        const d = docs.find(x => x.id === id);
        if (!d) return;
        const antes = sucio(d);
        d.texto = texto;
        if (d.ruta) guardarBorradores(); else recordar('consulta', texto);
        if (antes !== sucio(d)) { pintarDocs(); pintarBarra(); }
      },
      alEjecutar: () => ejecutar(), alGuardar: () => guardar().catch(fallo),
      alSeleccionar(hay) { const b = $('.ejecutar', raiz); if (b) b.textContent = rotulo(hay); },
    });
    docs.push({ id: 'consulta', titulo: 'Consulta', texto: recordado('consulta') || '' });
    activar('consulta');
    alCambiarBase();
    recuperarBorradores();
  }

  /** Lo que no se ha guardado sobrevive a cerrar la ventana (una ventana nativa no pregunta). */
  function guardarBorradores() { recordar('borradores', docs.filter(sucio).map(d => ({ ruta: d.ruta, texto: d.texto, version: d.version }))); }
  async function recuperarBorradores() {
    for (const b of recordado('borradores') || []) {
      try {
        const a = await dePro('GET', 'archivo', { ruta: b.ruta });
        if (a.contenido === b.texto || docs.some(d => d.ruta === b.ruta)) continue;
        // Con la versión de entonces: si el archivo cambió mientras tanto, al guardar se avisa.
        docs.push({ id: b.ruta, ruta: b.ruta, titulo: nombreArchivo(b.ruta), texto: b.texto, guardado: a.contenido, version: b.version });
        avisar(`Se recuperó lo que no habías guardado en ${nombreArchivo(b.ruta)}`);
      } catch { /* el archivo ya no existe */ }
    }
    pintarDocs();
  }

  function pintar(v) {
    if (!raiz) construir();
    if (v.firstChild !== raiz) v.replaceChildren(raiz);
    pintarCabeza($('.cabeza-panel', raiz)); pintarArbol(); pintarDocs(); pintarBarra();
  }

  function activar(id) {
    activo = id;
    const d = doc();
    cm.mostrar(id, d.texto);
    pintarDocs(); pintarBarra(); pintarResultado(); pintarArbol();
  }

  async function abrir(ruta) {
    if (!ruta) return;
    if (vista !== 'editor') ir('editor');
    if (docs.some(d => d.ruta === ruta)) return activar(ruta);
    try {
      const { contenido, version: v } = await dePro('GET', 'archivo', { ruta });
      if (!docs.some(d => d.ruta === ruta)) docs.push({ id: ruta, ruta, titulo: nombreArchivo(ruta), texto: contenido, guardado: contenido, version: v });
      activar(ruta);
    } catch (e) { fallo(e); }
  }

  function cerrar(d) {
    const quitar = () => {
      docs = docs.filter(x => x !== d);
      cm.cerrar(d.id);
      guardarBorradores();
      if (activo === d.id) activar(docs.at(-1).id); else pintarDocs();
    };
    if (!sucio(d)) return quitar();
    dialogo({ titulo: `${d.titulo} tiene cambios sin guardar`, aceptar: 'Cerrar sin guardar', peligro: true, cuerpo: h('p', 'Si lo cierras, se pierden.'), alAceptar: quitar });
  }

  async function guardar() {
    const d = doc();
    if (!d.ruta || !sucio(d)) return;
    const texto = d.texto;
    try {
      const r = await dePro('PUT', 'archivo', { ruta: d.ruta, datos: { contenido: texto, version: d.version } });
      Object.assign(d, { guardado: texto, version: r.version });
      guardarBorradores();
      avisar(`${d.titulo} guardado`);
      cargarBase(base);
    } catch (e) {
      if (e.estado !== 409) throw e;
      dialogo({
        titulo: `${d.titulo} cambió fuera de la app`, aceptar: 'Usar lo mío', peligro: true,
        cuerpo: h('p', 'Otro programa (o git) lo modificó desde que lo abriste. Si usas lo tuyo, lo otro se pierde. Para verlo primero, cancela, cierra la pestaña y ábrelo de nuevo.'),
        async alAceptar() {
          d.version = (await dePro('GET', 'archivo', { ruta: d.ruta })).version;
          await guardar();
        },
      });
    }
    pintarDocs(); pintarBarra();
  }

  /** Después de un comando: los archivos que no tienen cambios se vuelven a leer. */
  async function recargar() {
    esquemas.clear();
    if (!raiz) return;
    for (const d of docs.filter(x => x.ruta)) {
      try {
        const r = await dePro('GET', 'archivo', { ruta: d.ruta });
        if (r.version === d.version || sucio(d)) continue;
        Object.assign(d, { texto: r.contenido, guardado: r.contenido, version: r.version });
        if (d.id === activo) cm.poner(r.contenido); else cm.cerrar(d.id);
      } catch (e) {
        if (e.estado === 404 && !sucio(d)) { // git lo quitó o se renumeró
          docs = docs.filter(x => x !== d);
          cm.cerrar(d.id);
          if (activo === d.id) activar('consulta');
        }
      }
    }
    pintarDocs(); pintarArbol();
  }

  // ------------------------------ ejecutar

  /** Ejecuta lo seleccionado (o todo); con `pedazo`, solo ese texto. */
  async function ejecutar(pedazo) {
    if (consulta) return;
    const d = doc(), e = entorno(), { texto, linea } = pedazo || cm.aEjecutar();
    if (!texto.trim()) return;
    const guardarla = guardarEnBase && e.personal;
    const mia = consulta = new AbortController();
    d.resultado = { corriendo: true };
    pintarBarra(); pintarResultado();
    try {
      d.resultado = { ...await dePro('POST', 'consulta', { signal: mia.signal, datos: { entorno: e.nombre, sql: texto, guardar: guardarla } }), base: e.nombre, soloLectura: !e.personal, soloConsulto: soloConsultas(texto) };
    } catch (err) {
      const l = Number(err.message.match(/línea (\d+)/)?.[1]);
      d.resultado = err.name === 'AbortError' ? { cancelada: true } : { error: err.message, prueba: err.prueba, linea: l ? l + linea - 1 : 0 };
    }
    consulta = null;
    pintarBarra(); pintarResultado();
    if (guardarla && !d.resultado.error) { esquemas.delete(e.nombre); cargarBase(e.nombre); }
  }

  function pintarResultado() {
    const caja = $('.resultado', raiz), r = doc()?.resultado;
    caja.classList.toggle('oculto', !r);
    if (!r) return;
    if (r.corriendo) return caja.replaceChildren(h('header', h('span.marca.cargando'), 'Ejecutando…'));
    if (r.cancelada) return caja.replaceChildren(h('header', 'Cancelada'));
    if (r.error) {
      return caja.replaceChildren(h('header', h('span.marca.mal'), 'Error', h('span.crece'), r.linea ? h('button.boton', { onclick: () => cm.irALinea(r.linea) }, `Ir a la línea ${r.linea}`) : null),
        h('div.cuerpo.error', { role: 'alert' }, h('p', r.error), r.prueba && h('p', 'Prueba: ' + r.prueba)));
    }
    const que = r.guardado ? h('span.t-bien', `Guardado en ${r.base}`) : r.soloLectura ? h('span', 'Solo lectura') : r.soloConsulto ? null
      : h('span.t-aviso', { title: 'Marca «Guardar en la base» para conservar los cambios' }, `Se deshizo: ${r.base} no cambió`);
    caja.replaceChildren(
      h('header', h('span.marca.bien'), r.resultados.length ? plural(r.resultados.reduce((n, t) => n + t.total, 0), 'fila', 'filas') : 'Listo', h('span.tenue', `${r.ms} ms`), h('span.crece'), que),
      h('div.cuerpo', r.resultados.map(t => [
        h('table.datos', h('thead', h('tr', h('th'), t.columnas.map(c => h('th', c)))),
          h('tbody', t.filas.map((f, i) => h('tr', h('td.n', String(i + 1)), f.map(x => x === null ? h('td.nulo', 'NULL') : h('td', { title: x.length > 50 ? x : null }, x)))))),
        t.total > t.filas.length ? h('p.tenue', { style: 'padding:8px 12px' }, `Se muestran las primeras ${t.filas.length} de ${t.total}. Usa LIMIT para acotar.`) : null,
      ])));
  }

  // ------------------------------ paneles

  function pintarDocs() {
    if (!raiz) return;
    $('.documentos', raiz).replaceChildren(...docs.map(d => h('div', { clase: d.id === activo ? 'activa' : '' },
      h('button.corta', { role: 'tab', 'aria-selected': String(d.id === activo), title: d.ruta || 'Para probar SQL: no es un archivo', style: d.ruta ? null : 'padding-right:13px', onclick: () => activar(d.id) }, d.titulo),
      d.ruta && h('button.cerrar', { clase: sucio(d) ? 'sucio' : '', 'aria-label': `Cerrar ${d.titulo}`, onclick: () => cerrar(d) }, h('span', '×')))));
  }

  function pintarBarra() {
    if (!raiz || !entorno()) return;
    const d = doc(), e = entorno();
    const m = d.ruta && estados.get(base)?.migraciones?.find(x => x.aplicada_en && x.archivo && d.ruta.startsWith(x.archivo.replace(/\.up\.sql$/, '.')));
    $('.barra-caja', raiz).replaceChildren(h('div.barra',
      consulta ? h('button.boton', { onclick: () => consulta.abort() }, 'Cancelar')
        : h('button.boton.de-color.ejecutar', { title: 'Ctrl+Enter', onclick: () => ejecutar() }, rotulo(!!cm && cm.aEjecutar().texto !== cm.texto())),
      e.personal ? h('label.casilla', { title: 'Sin marcar, lo que cambies se deshace al terminar' },
        h('input', { type: 'checkbox', checked: guardarEnBase, onchange: (ev) => { guardarEnBase = ev.target.checked; } }), 'Guardar en la base')
        : h('span', 'solo lectura'),
      h('span.crece'),
      d.ruta && h('button.boton', { disabled: !sucio(d), title: 'Ctrl+S', onclick: () => guardar().catch(fallo) }, 'Guardar archivo')),
    m ? h('div.nota', `Esta migración ya está aplicada en ${e.nombre}. Si la cambias, deja de cuadrar: mejor crea otra.`) : '');
  }

  function pintarArbol() {
    if (!raiz) return;
    raiz.querySelectorAll('[data-panel]').forEach(b => b.setAttribute('aria-selected', String(b.dataset.panel === panel)));
    const caja = $('.ramas', raiz);
    if (panel === 'archivos') {
      const grupo = (id, titulo, accionNueva, pregunta, ejemplo) => {
        const as = P.archivos.filter(a => a.grupo === id);
        return [h('h3', titulo, h('button.mas', { title: 'Nuevo', 'aria-label': `Nuevo en ${titulo}`, onclick: () => nuevo(accionNueva, pregunta, ejemplo) }, '+')),
          as.map(a => h('button.hoja-arbol', { title: a.ruta, 'aria-current': a.ruta === activo ? 'true' : null, onclick: () => abrir(a.ruta) }, h('span.corta', id === 'migraciones' ? nombreArchivo(a.ruta) : a.ruta.split('/').slice(1).join('/')))),
          as.length ? null : h('p.vacio', 'Vacío')];
      };
      caja.replaceChildren(...[grupo('migraciones', 'Migraciones', 'nueva-migracion', '¿Qué hace la migración?', 'crear tabla facturas'),
        grupo('repetibles', 'Vistas y funciones', 'nuevo-repetible', 'Nombre (con carpeta si quieres)', 'vistas/ventas por mes'),
        grupo('seeds', 'Datos de prueba', 'nuevo-seed', '¿Qué datos son?', 'clientes de prueba')].flat(3).filter(Boolean));
      return;
    }
    const s = esquemas.get(base);
    if (!s?.objetos) return caja.replaceChildren(h('p.vacio', s?.error || 'Leyendo tablas…'));
    const lista = h('div');
    const listar = () => {
      const q = filtro.toLowerCase();
      const os = s.objetos.filter(o => !q || o.nombre.toLowerCase().includes(q) || o.columnas?.some(c => c.nombre.toLowerCase().includes(q)));
      const grupos = [['tabla', 'Tablas'], ['vista', 'Vistas'], ['vista_materializada', 'Vistas materializadas'], ['funcion', 'Funciones'], ['procedimiento', 'Procedimientos'], ['trigger', 'Triggers'], ['tipo', 'Tipos y otros']];
      lista.replaceChildren(...grupos.flatMap(([t, titulo]) => {
        const xs = os.filter(o => o.tipo === t);
        return xs.length ? [h('h3', titulo), ...xs.flatMap(o => {
          const k = `${o.tipo}:${o.nombre}`, ab = abiertas.has(k);
          return [h('button.hoja-arbol', {
            'aria-expanded': String(ab), title: o.nombre,
            onclick: () => { ab ? abiertas.delete(k) : abiertas.add(k); listar(); },
          }, h('span.signo', ab ? '−' : '+'), h('span.corta', o.nombre)),
          ab ? h('div.columnas',
            o.tipo === 'tabla' || o.tipo.startsWith('vista') ? h('button.hoja-arbol', { clase: 'hacer', onclick: () => verDatos(o.nombre) }, 'Ver datos') : null,
            h('button.hoja-arbol', { clase: 'hacer', onclick: () => verDDL(o) }, 'Ver su SQL'),
            (o.columnas || []).map(c => h('button.hoja-arbol', { title: `${c.nombre} ${c.tipo} (clic para escribirla)`, onclick: () => cm.insertar(c.nombre) }, h('span.corta', c.nombre), h('span.corta', c.pk ? 'llave' : tipoCorto(c.tipo))))) : null];
        })] : [];
      }).filter(Boolean));
      if (!lista.children.length) lista.append(h('p.vacio', q ? 'Nada con ese nombre.' : 'Esta base está vacía.'));
    };
    caja.replaceChildren(h('input', { type: 'text', placeholder: 'Buscar tabla o columna', 'aria-label': 'Buscar tabla o columna', value: filtro, oninput: (ev) => { filtro = ev.target.value; listar(); } }), lista);
    listar();
  }

  function escribirConsulta(texto) {
    activar('consulta');
    const antes = cm.texto().trimEnd();
    cm.poner(antes ? `${antes}\n\n${texto}` : texto);
    cm.irALinea(antes ? antes.split('\n').length + 2 : 1);
  }
  function verDatos(nombre) {
    const motor = entorno().motor;
    const q = { mysql: (x) => '`' + x.replaceAll('`', '``') + '`', sqlserver: (x) => `[${x.replaceAll(']', ']]')}]` }[motor] || ((x) => `"${x.replaceAll('"', '""')}"`);
    // Un nombre sencillo no necesita comillas; en SQL Server puede traer su esquema.
    const n = (motor === 'sqlserver' ? nombre.split('.') : [nombre]).map(x => /^[a-z_][a-z0-9_]*$/.test(x) ? x : q(x)).join('.');
    escribirConsulta(motor === 'sqlserver' ? `SELECT TOP 100 * FROM ${n};` : `SELECT * FROM ${n} LIMIT 100;`);
    const lineas = cm.texto().split('\n');
    ejecutar({ texto: lineas.at(-1), linea: lineas.length });
  }
  function verDDL(o) {
    const caja = h('div.codigo.marco-codigo');
    mostrarSQL(caja, entorno().motor, o.ddl);
    const d = dialogo({ titulo: o.nombre, aceptar: 'Copiar', cuerpo: caja, async alAceptar() { await navigator.clipboard.writeText(o.ddl); avisar('Copiado'); } });
    d.style.width = 'min(860px, 92vw)';
  }

  function nuevo(accionNueva, pregunta, ejemplo) {
    const campo = h('input', { type: 'text', placeholder: ejemplo, autocomplete: 'off' });
    dialogo({
      titulo: 'Nuevo archivo', aceptar: 'Crear', cuerpo: h('label.campo', pregunta, campo),
      async alAceptar() {
        if (!campo.value.trim()) throw new Error('Escribe una descripción');
        const antes = new Set(P.archivos.map(a => a.ruta));
        if (!await correr('Nuevo archivo', { accion: accionNueva, descripcion: campo.value })) throw new Error('No se pudo crear: revisa la salida');
        $('.salida')?.remove();
        await recargarProyecto();
        const nuevos = P.archivos.filter(a => !antes.has(a.ruta)).map(a => a.ruta);
        const primero = nuevos.find(r => r.endsWith('.up.sql')) || nuevos[0];
        if (primero) await abrir(primero);
      },
    });
  }

  async function alCambiarBase() {
    if (!raiz || !entorno()) return;
    if (!entorno().personal) guardarEnBase = false; // que no se quede marcado al regresar
    pintarBarra();
    const b = base;
    if (!esquemas.has(b)) {
      esquemas.set(b, {});
      try { esquemas.set(b, await dePro('GET', 'esquema', { entorno: b })); } catch (e) { esquemas.set(b, { error: e.message }); }
    }
    if (b !== base) return;
    const s = esquemas.get(b);
    cm.configurar(entorno().motor, Object.fromEntries((s?.objetos || []).filter(o => o.columnas || o.tipo.startsWith('vista')).map(o => [o.nombre, (o.columnas || []).map(c => c.nombre)])));
    pintarArbol();
  }

  return { pintar, abrir, reiniciar, recargar, alCambiarBase, verDatos, verDDL, haySinGuardar: () => docs.some(sucio) };
})();

window.addEventListener('beforeunload', (ev) => { if (Editor.haySinGuardar() || corriendo) ev.preventDefault(); });
// Al volver a la ventana, lo que cambió fuera (git, otro editor, la terminal) se ve sin pedirlo.
let ultimaVez = Date.now();
window.addEventListener('focus', () => {
  if (P && !corriendo && !$('dialog') && Date.now() - ultimaVez > 5000) { ultimaVez = Date.now(); recargarProyecto(); }
});

// ---------------------------------------------------------------- Bienvenida

async function bienvenida() {
  if (Editor.haySinGuardar()) return avisar('Guarda o cierra tus archivos antes de cambiar de proyecto', true);
  const { recientes } = await pedir('GET', 'inicio');
  P = null;
  sessionStorage.removeItem('proyecto');
  document.title = 'Marga';
  const entrar = async (ruta) => abrirProyecto((await pedir('POST', 'abrir', { datos: { ruta } })).proyecto);
  const mosaicos = h('div.mosaicos', { 'aria-hidden': 'true' });
  $('#app').replaceChildren(h('div.bienvenida',
    h('div.portada', h('h1', 'Marga'), h('p', 'Control de versiones para tu base de datos.'),
      h('div.fila', h('button.boton.principal', { onclick: () => elegirCarpeta(entrar) }, 'Abrir un proyecto'), h('button.boton', { onclick: () => crearProyecto() }, 'Crear uno nuevo')),
      recientes.length ? h('section.recientes', h('h2', 'Recientes'), h('ul.renglones', recientes.map(r =>
        h('li', h('button', { title: r.ruta, onclick: () => entrar(r.ruta).catch(fallo) }, h('b', r.nombre), h('span.tenue.corta.crece', r.ruta), h('span.tenue', MOTORES[r.motor] || r.motor)))))) : null, botonTema()),
    mosaicos));
  pintarPortada(mosaicos, h);
}

/** Explorador de carpetas: el navegador no deja saber la ruta de una carpeta elegida. */
function explorador(alCambiar) {
  const ruta = h('input', { type: 'text', spellcheck: false, 'aria-label': 'Carpeta', onchange: () => ver(ruta.value) });
  const lista = h('div.carpetas');
  let actual = null;
  async function ver(r) {
    try { actual = await pedir('GET', 'carpetas', { ruta: r }); } catch (e) { return fallo(e); }
    ruta.value = actual.ruta;
    lista.replaceChildren(...[actual.padre ? h('button', { type: 'button', onclick: () => ver(actual.padre) }, '↑ Subir') : null,
      ...actual.carpetas.map(c => h('button', { type: 'button', onclick: () => ver(c.ruta) }, h('span.corta.crece', c.nombre), c.proyecto && h('i', 'proyecto')))].filter(Boolean));
    lista.scrollTop = 0;
    alCambiar?.(actual);
  }
  ver('');
  return { cuerpo: [ruta, lista], ruta: () => ruta.value.trim(), actual: () => actual };
}

function elegirCarpeta(entrar) {
  const x = explorador();
  dialogo({ titulo: 'Abrir un proyecto', aceptar: 'Abrir esta carpeta', cuerpo: [h('p', 'Elige la carpeta donde está tu proyecto de Marga.'), ...x.cuerpo], alAceptar: () => entrar(x.ruta()) });
}

function crearProyecto() {
  const nombre = h('input', { type: 'text', placeholder: 'El de la carpeta', autocomplete: 'off' });
  const motor = h('select', Object.entries(MOTORES).map(([v, t]) => h('option', { value: v }, t)));
  const x = explorador();
  dialogo({
    titulo: 'Crear un proyecto', aceptar: 'Crear aquí',
    cuerpo: [h('p', 'Elige la carpeta de tu aplicación. Marga agrega ahí las carpetas .marga y migrations.'), ...x.cuerpo, h('label.campo', 'Nombre', nombre), h('label.campo', 'Motor', motor)],
    alAceptar: async () => abrirProyecto((await pedir('POST', 'crear', { datos: { ruta: x.ruta(), nombre: nombre.value, motor: motor.value } })).proyecto),
  });
}

// ---------------------------------------------------------------- arranque

try {
  const i = await pedir('GET', 'inicio');
  version = i.version;
  const ultimo = sessionStorage.getItem('proyecto') || i.proyecto;
  if (ultimo) {
    await pedir('POST', 'abrir', { datos: { ruta: ultimo } }).then(r => abrirProyecto(r.proyecto)).catch(async (e) => { await bienvenida(); fallo(e); });
  } else await bienvenida();
} catch (e) {
  $('#app').replaceChildren(h('div.hoja', h('h1', 'Marga'), h('p', e.message)));
}
