/**
 * Marga de escritorio (marga desktop).
 *
 * Todo el DOM se arma con h(): el texto que viene de las bases, los archivos o los errores entra
 * siempre como texto, nunca como HTML.
 */
import { crearEditor, mostrarSQL } from './editor.js';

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

const ICONOS = {
  bases: 'M2.5 4c0-1.1 2.5-2 5.5-2s5.5.9 5.5 2-2.5 2-5.5 2-5.5-.9-5.5-2zm0 0v8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2V4m-11 4c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2',
  editor: 'M5.5 4 1.5 8l4 4m5-8 4 4-4 4',
  cambios: 'M8 2v7M4.5 5.5h7M4.5 13h7',
};
function icono(n) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  s.setAttribute('viewBox', '0 0 16 16'); s.setAttribute('aria-hidden', 'true');
  p.setAttribute('d', ICONOS[n]); p.setAttribute('fill', 'none'); p.setAttribute('stroke', 'currentColor');
  p.setAttribute('stroke-width', '1.4'); p.setAttribute('stroke-linecap', 'round'); p.setAttribute('stroke-linejoin', 'round');
  s.append(p);
  return s;
}

const MOTORES = { postgresql: 'PostgreSQL', mysql: 'MySQL', sqlserver: 'SQL Server' };
const plural = (n, uno, varios) => `${n} ${n === 1 ? uno : varios}`;
const hora = (d) => new Date(d).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const nombreArchivo = (ruta) => ruta.split('/').pop();

function avisar(texto, mal) {
  const el = h('div', { clase: mal ? 'mal' : '' }, texto);
  $('#avisos').append(el);
  setTimeout(() => el.remove(), mal ? 7000 : 3500);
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
const estados = new Map(); // entorno -> { cargando } | { error } | datos de /api/entorno

const entorno = () => P.entornos.find(e => e.nombre === base);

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
      cuerpo: [h('p.medio', explicacion), h('label.campo', h('span', 'Escribe ', h('b', e.nombre), ' para confirmar'), campo)],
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
  const pre = h('pre'), punto = h('span.punto.aviso.cargando'), estado = h('span.tenue', 'corriendo…');
  const panel = h('section.salida', { 'aria-label': 'Salida' },
    h('header', punto, h('b', titulo), estado, h('span.crece'), h('button.boton', { onclick: () => panel.remove() }, 'Cerrar')), pre);
  $('.salida')?.remove();
  $('.principal-area').append(panel);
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
  punto.className = 'punto ' + (codigo === 0 ? 'bien' : 'mal');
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
  const ok = await correr(`${titulo} · ${e.nombre}`, { accion: accionar, entorno: e.nombre, confirmado, ...extra });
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
  if (nombre === base && vista === 'bases') pintar();
  if (nombre === base) Editor.alCambiarBase();
}

function recordar(k, v) { try { localStorage.setItem(`${P.ruta}|${k}`, JSON.stringify(v)); } catch { /* sin espacio: no importa */ } }
function recordado(k) { try { return JSON.parse(localStorage.getItem(`${P.ruta}|${k}`)); } catch { return null; } }

/** Una base propia con tablas y un proyecto sin migraciones: se puede empezar desde lo que hay. */
const adoptable = (d) => !d.migraciones.length && d.con_tablas && d.entorno.personal;

/** Resume una base: { tono, titulo, detalle } */
function resumir(d) {
  if (!d || d.cargando) return { tono: 'cargando', titulo: 'Revisando…' };
  if (d.error) return { tono: 'mal', titulo: 'No se pudo conectar', detalle: d.error, prueba: d.prueba };
  if (d.falta) return { tono: 'aviso', titulo: 'Esta rama todavía no tiene base', detalle: `Aplicar la crea a partir de la de tu rama de origen (rama ${d.rama || 'actual'}).` };
  const cuenta = (s) => d.migraciones.filter(m => m.situacion === s).length;
  const malas = cuenta('modificada') + cuenta('huerfana');
  const pend = cuenta('pendiente') + d.repetibles.filter(r => r.estado !== 'al_dia').length;
  if (malas) return { tono: 'mal', titulo: `${plural(malas, 'migración no cuadra', 'migraciones no cuadran')}`, detalle: 'Un archivo ya aplicado cambió o ya no existe. Están marcadas abajo.' };
  if (d.drift.length) return { tono: 'aviso', titulo: `${plural(d.drift.length, 'cambio', 'cambios')} sin migración`, detalle: d.entorno.personal ? 'Conviértelos en una migración para compartirlos.' : 'Alguien cambió esta base sin usar Marga.', pend };
  if (pend) return { tono: 'aviso', titulo: `${plural(pend, 'cambio por aplicar', 'cambios por aplicar')}`, pend };
  if (adoptable(d)) return { tono: 'aviso', titulo: 'Esta base ya tiene tablas', detalle: 'Adóptalas para que Marga empiece a seguirlas.' };
  return { tono: 'bien', titulo: 'Al día', detalle: d.migraciones.length ? '' : 'Todavía no hay migraciones.' };
}

// ---------------------------------------------------------------- marco

function marco() {
  document.title = `${P.nombre} — Marga`;
  const boton = (id, texto) => h('button', { 'data-vista': id, onclick: () => ir(id) }, icono(id), texto);
  $('#app').replaceChildren(h('div.marco',
    h('aside.lado',
      h('button.proyecto', { title: 'Cambiar de proyecto', onclick: () => bienvenida().catch(fallo) },
        h('b.corta', P.nombre), h('span.tenue.corta', { style: 'display:block;font-size:12px', title: P.ruta }, P.ruta)),
      h('nav.nav', { 'aria-label': 'Secciones' }, boton('bases', 'Bases'), boton('editor', 'Editor'), boton('cambios', 'Cambios')),
      h('div.fila-bases', h('h2', 'Bases de datos', h('button.mas', { title: 'Agregar una base', 'aria-label': 'Agregar una base', onclick: agregarBase }, '+')), h('div.bases')),
      h('div.pie', 'Marga ' + version)),
    h('main.principal-area', h('div.vista'))));
  pintarLado();
  pintar();
}

function pintarLado() {
  const caja = $('.bases');
  if (!caja) return;
  caja.replaceChildren(...P.entornos.map(e => {
    const r = resumir(estados.get(e.nombre));
    return h('button', { 'aria-current': e.nombre === base ? 'true' : null, title: r.titulo, 'data-base': e.nombre, onclick: () => elegirBase(e.nombre) },
      h('span.punto', { clase: r.tono }), h('span.corta.crece', e.nombre), e.produccion && h('span.etiqueta.prod', 'prod'));
  }));
  if (!P.entornos.length) caja.append(h('p.tenue', { style: 'padding:4px 9px;font-size:13px' }, 'Todavía no hay ninguna.'));
  document.querySelectorAll('[data-vista]').forEach(b => b.dataset.vista === vista ? b.setAttribute('aria-current', 'page') : b.removeAttribute('aria-current'));
}

function elegirBase(n) {
  base = n;
  recordar('base', n);
  pintarLado();
  if (vista !== 'editor') pintar();
  Editor.alCambiarBase();
}
function ir(v) { vista = v; pintarLado(); pintar(); }

function pintar() {
  const v = $('.vista');
  if (!v) return;
  if (!base) return v.replaceChildren(sinBases());
  if (vista === 'editor') return Editor.pintar(v);
  Editor.guardarVista();
  if (vista === 'cambios') return pintarCambios(v);
  pintarBase(v);
}

const sinBases = () => h('div.hoja', h('h1', 'Conecta tu base de datos'),
  h('p.medio', 'Agrega la base en la que trabajas. La contraseña se queda en tu computadora: Marga la guarda en .marga/entornos.json, que no se sube a git.'),
  h('div', h('button.boton.principal', { onclick: agregarBase }, 'Agregar una base')));

function agregarBase() {
  const ejemplo = { postgresql: 'postgres://usuario:clave@localhost:5432/tienda?sslmode=disable', mysql: 'mysql://usuario:clave@localhost:3306/tienda', sqlserver: 'sqlserver://sa:Clave123@localhost:1433?database=tienda' };
  const nombre = h('input', { type: 'text', value: P.entornos.length ? '' : 'dev', placeholder: 'dev, staging, prod…', autocomplete: 'off', spellcheck: false });
  const url = h('input', { type: 'text', placeholder: ejemplo[P.motor] || ejemplo.postgresql, autocomplete: 'off', spellcheck: false });
  const compartida = h('input', { type: 'checkbox' });
  dialogo({
    titulo: 'Agregar una base', aceptar: 'Agregar y probar',
    cuerpo: [h('label.campo', 'Nombre', nombre), h('label.campo', 'Cadena de conexión', url),
      h('label.marca', compartida, 'La usa todo el equipo (solo se podrá consultar desde el editor)')],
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
  aplicada: { tono: 'bien', texto: '' }, pendiente: { tono: 'aviso', texto: 'pendiente' }, modificada: { tono: 'mal', texto: 'el archivo cambió después de aplicarse' },
  huerfana: { tono: 'mal', texto: 'no existe el archivo' }, renumerada: { tono: 'bien', texto: 'cambió de número' },
};

function pintarBase(v) {
  const e = entorno();
  let d = estados.get(base);
  if (d?.cargando && d.anterior?.migraciones) d = { ...d.anterior, cargando: false }; // que no parpadee al recargar
  const r = resumir(d);
  const corre = (texto, clase, alHacer, op = {}) => h('button.boton', { clase, onclick: alHacer, 'data-corre': true, disabled: corriendo, ...op }, texto);
  const listo = d && !d.cargando && !d.error;
  const aplicadas = listo ? d.migraciones.filter(m => m.aplicada_en) : [];

  v.replaceChildren(h('div.hoja',
    h('div.fila', h('h1.corta', e.nombre), h('span.etiqueta', { clase: e.produccion ? 'prod' : '' }, e.produccion ? 'producción' : e.personal ? 'tu base' : 'compartida'),
      h('span.tenue.corta.crece', { title: e.url }, `${MOTORES[e.motor] || e.motor}${d?.base ? ` · ${d.base}` : ''}${d?.rama ? ` · rama ${d.rama}` : ''}`),
      h('button.boton', { onclick: () => { cargarBase(base); pintar(); } }, 'Actualizar')),

    h('section.estado', { 'aria-label': 'Estado' }, h('span.punto', { clase: r.tono }),
      h('div.crece', h('strong', r.titulo), r.detalle && h('span.medio', r.detalle), r.prueba && h('p.tenue', 'Prueba: ', h('code', r.prueba))),
      listo && (r.pend || d.falta) ? [corre('Ver el SQL', '', () => accion('Simular', 'simular')),
        corre(d.falta ? 'Crear y aplicar' : `Aplicar ${r.pend}`, 'principal', () => accion('Aplicar', 'up', {}, { confirmar: 'Se aplicará todo lo pendiente en una base que usan otras personas.' }))] : null,
      listo && adoptable(d) ? corre('Adoptar estas tablas', 'principal', () => accion('Adoptar', 'adoptar'), { title: 'Crea la primera migración con lo que la base ya tiene' }) : null),

    listo && d.drift.length ? h('section.tarjeta',
      h('header', h('h2', 'Cambios sin migración'),
        corre('Aceptarlos así', '', () => accion('Aceptar cambios', 'aceptar-drift', {}, { confirmar: 'Marga tomará el estado actual como el correcto, sin crear una migración.' })),
        e.personal && h('button.boton.principal', { onclick: () => ir('cambios') }, 'Crear migración')),
      h('div.lista-cambios', d.drift.join('\n'))) : null,

    listo ? h('section.tarjeta',
      h('header', h('h2', 'Migraciones'), h('span.tenue', plural(aplicadas.length, 'aplicada', 'aplicadas')),
        aplicadas.length ? corre('Revertir la última', '', () => revertir(aplicadas.at(-1))) : null,
        d.migraciones.length && e.personal ? corre('Probar todas', '', () => accion('Probar', 'verificar'), { title: 'Las aplica y revierte en una base desechable' }) : null),
      d.migraciones.length ? h('ul.migraciones', d.migraciones.toReversed().map(m => {
        const s = SITUACION[m.situacion];
        return h('li', h('button', { disabled: !m.archivo, title: m.archivo ? 'Abrir en el editor' : '', onclick: () => Editor.abrir(m.archivo) },
          h('span.punto', { clase: s.tono }),
          h('span.corta.mono', m.id),
          h('span.fila', m.riesgo && m.riesgo !== 'bajo' && m.situacion === 'pendiente' ? h('span.t-aviso', `riesgo ${m.riesgo}`) : null,
            h('span', { clase: s.tono === 'bien' ? 'tenue' : 't-' + s.tono }, s.texto + (m.fuera_de_orden ? ' (fuera de orden)' : ''),
              m.aplicada_en ? h('span.tenue', { title: `${m.aplicada_por} · ${m.duracion_ms} ms` }, `${s.texto ? ' · ' : ''}${hora(m.aplicada_en)}`) : null))));
      })) : h('div.relleno.medio', e.personal ? 'Cambia tu base desde el editor y crea la primera migración en Cambios.' : 'Todavía no se ha aplicado ninguna.')) : null,

    listo && d.repetibles.length ? h('section.tarjeta', h('header', h('h2', 'Objetos repetibles'), h('span.tenue', 'se vuelven a aplicar cuando cambian')),
      h('ul.migraciones', d.repetibles.map(x => h('li', h('button', { onclick: () => Editor.abrir(x.archivo) },
        h('span.punto', { clase: x.estado === 'al_dia' ? 'bien' : 'aviso' }), h('span.corta.mono', x.archivo),
        h('span', { clase: x.estado === 'al_dia' ? 'tenue' : 't-aviso' }, { al_dia: 'al día', nuevo: 'nuevo', cambiado: 'cambió' }[x.estado])))))) : null));
}

async function revertir(m) {
  const e = entorno();
  if (!e.personal) return accion('Revertir la última', 'down', {}, { confirmar: `Se deshará ${m.id} en una base que usan otras personas. Lo que guardaba (columnas, tablas) se pierde.` });
  dialogo({
    titulo: 'Revertir la última migración', aceptar: 'Revertir', peligro: true,
    cuerpo: h('p.medio', 'Se correrá el DOWN de ', h('code', m.id), ` en ${e.nombre}. Los datos de las columnas o tablas que creó se pierden.`),
    alAceptar() { accion('Revertir la última', 'down'); },
  });
}

// ---------------------------------------------------------------- Cambios

let pedidoCambios = 0;
async function pintarCambios(v, renombres = [], descripcion = '') {
  const e = entorno(), n = ++pedidoCambios;
  const cabeza = h('div', h('h1', 'Cambios'), h('p.medio', `Lo que cambiaste en ${e.nombre} desde la última migración.`));
  const mensaje = (titulo, texto, ...mas) => v.replaceChildren(h('div.hoja', cabeza, h('section.estado', h('div.crece', h('strong', titulo), h('span.medio', texto)), ...mas)));
  if (!e.personal) return mensaje(`${e.nombre} es compartida`, 'Las migraciones se crean desde tu propia base. Elige la tuya a la izquierda.');
  if (!v.querySelector('.previa')) mensaje('Comparando…', '');
  let c;
  try { c = await dePro('POST', 'cambios', { datos: { entorno: e.nombre, renombres } }); } catch (err) {
    if (n === pedidoCambios) mensaje('No se pudo comparar', err.message);
    return;
  }
  if (n !== pedidoCambios || vista !== 'cambios') return;
  if (!c.cambios.length) {
    return mensaje('No hay cambios', 'Haz un ALTER, un CREATE o lo que necesites, marca «Guardar en la base» y vuelve aquí.',
      h('button.boton', { onclick: () => ir('editor') }, 'Ir al editor'), h('button.boton', { onclick: () => pintarCambios(v) }, 'Volver a comparar'));
  }
  const pend = estados.get(base)?.migraciones?.some(m => m.situacion === 'pendiente');
  const campo = h('input', { type: 'text', id: 'que-cambiaste', value: descripcion, placeholder: 'agregar teléfono a clientes', autocomplete: 'off' });
  const crear = h('button.boton.principal', { type: 'submit', 'data-corre': true, disabled: corriendo || pend }, 'Crear migración');
  const up = h('div.codigo'), down = h('div.codigo');
  v.replaceChildren(h('div.hoja', cabeza,
    h('section.tarjeta', h('header', h('h2', plural(c.cambios.length, 'cambio', 'cambios')), h('button.boton', { onclick: () => pintarCambios(v, renombres, campo.value) }, 'Volver a comparar')),
      h('div.lista-cambios', c.cambios.join('\n'))),
    c.renombres.length ? h('section.tarjeta', h('header', h('h2', '¿Renombraste algo?')),
      h('div.relleno.pila', h('p.medio', 'Si no lo marcas, se borra y se crea de nuevo, y en las demás bases se pierden sus datos.'),
        c.renombres.map(r => h('label.marca', h('input', {
          type: 'checkbox', checked: r.elegido,
          onchange: (ev) => pintarCambios(v, ev.target.checked ? [...renombres, r.opcion] : renombres.filter(x => x !== r.opcion), campo.value),
        }), h('span.mono', r.texto))))) : null,
    c.avisos.length || c.riesgo.length ? h('section.tarjeta', h('header', h('h2', 'Ten en cuenta')),
      h('ul.relleno.pila', c.avisos.map(a => h('li', a)), c.riesgo.map(x => h('li', h('span', { clase: x.nivel === 'bajo' ? 'tenue' : 't-aviso' }, `Riesgo ${x.nivel}: `), x.mensaje, x.sugerencia && h('span.tenue', ' ' + x.sugerencia))))) : null,
    h('section.tarjeta', h('header', h('h2', 'La migración que se va a crear')), h('div.previa', h('div', h('h3', 'UP: aplica el cambio'), up), h('div', h('h3', 'DOWN: lo deshace'), down))),
    h('form.tarjeta.fija', {
      onsubmit: async (ev) => {
        ev.preventDefault();
        if (!campo.value.trim()) { avisar('Escribe qué cambiaste', true); return campo.focus(); }
        const antes = new Set(P.archivos.map(a => a.ruta));
        if (await accion('Crear migración', 'commit', { descripcion: campo.value, renombres })) {
          const nueva = P.archivos.find(a => !antes.has(a.ruta) && a.ruta.endsWith('.up.sql'));
          if (nueva) Editor.abrir(nueva.ruta);
        }
      },
    }, h('div.relleno.pila', h('label.campo', { htmlFor: 'que-cambiaste' }, '¿Qué cambiaste?'), h('div.fila', campo, crear),
      pend ? h('p.t-aviso', 'Primero aplica lo pendiente en esta base.') : null))));
  mostrarSQL(up, e.motor, c.up.trimEnd() || '-- Estos cambios no se pueden generar solos: escribe la migración a mano.');
  mostrarSQL(down, e.motor, c.down.trimEnd());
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

  function reiniciar() {
    raiz = null; cm = null; docs = []; activo = null; filtro = ''; guardarEnBase = false;
    esquemas.clear(); abiertas.clear();
  }

  function construir() {
    raiz = h('div.trabajo',
      h('div.arbol', h('div.pestanas2', { role: 'tablist' },
        ...[['archivos', 'Archivos'], ['tablas', 'Tablas']].map(([id, t]) => h('button', { role: 'tab', 'data-panel': id, onclick: () => { panel = id; pintarArbol(); } }, t))), h('div.ramas')),
      h('div.mesa', h('div.documentos', { role: 'tablist' }), h('div.barra-caja'), h('div.lienzo'), h('div.resultado.oculto')));
    cm = crearEditor($('.lienzo', raiz), {
      alCambiar(id, texto) {
        const d = docs.find(x => x.id === id);
        if (!d) return;
        const antes = sucio(d);
        d.texto = texto;
        if (!d.ruta) recordar('consulta', texto);
        if (antes !== sucio(d)) { pintarDocs(); pintarBarra(); }
      },
      alEjecutar: () => ejecutar(), alGuardar: () => guardar().catch(fallo),
      alSeleccionar(hay) { const b = $('.ejecutar', raiz); if (b) b.textContent = hay ? 'Ejecutar selección' : 'Ejecutar'; },
    });
    docs.push({ id: 'consulta', titulo: 'Consulta', texto: recordado('consulta') || '' });
    activar('consulta');
    alCambiarBase();
  }

  function pintar(v) {
    if (!raiz) construir();
    if (v.firstChild !== raiz) v.replaceChildren(raiz);
    pintarArbol(); pintarDocs(); pintarBarra();
  }
  function guardarVista() { /* el DOM y los documentos se quedan en memoria */ }

  function activar(id) {
    activo = id;
    const d = doc();
    cm.mostrar(id, d.texto);
    pintarDocs(); pintarBarra(); pintarResultado(); pintarArbol();
  }

  async function abrir(ruta) {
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
      if (activo === d.id) activar(docs.at(-1).id); else pintarDocs();
    };
    if (!sucio(d)) return quitar();
    dialogo({ titulo: `${d.titulo} tiene cambios sin guardar`, aceptar: 'Cerrar sin guardar', peligro: true, cuerpo: h('p.medio', 'Si lo cierras, se pierden.'), alAceptar: quitar });
  }

  async function guardar() {
    const d = doc();
    if (!d.ruta || !sucio(d)) return;
    const texto = d.texto;
    try {
      const r = await dePro('PUT', 'archivo', { ruta: d.ruta, datos: { contenido: texto, version: d.version } });
      Object.assign(d, { guardado: texto, version: r.version });
      avisar(`${d.titulo} guardado`);
      cargarBase(base);
    } catch (e) {
      if (e.estado !== 409) throw e;
      dialogo({
        titulo: `${d.titulo} cambió fuera de la app`, aceptar: 'Usar lo mío', peligro: true,
        cuerpo: h('p.medio', 'Otro programa (o git) lo modificó desde que lo abriste. Si usas lo tuyo, lo otro se pierde. Para verlo primero, cancela, cierra la pestaña y ábrelo de nuevo.'),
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
    if (r.corriendo) return caja.replaceChildren(h('header', h('span.punto.aviso.cargando'), 'Ejecutando…'));
    if (r.cancelada) return caja.replaceChildren(h('header', 'Cancelada'));
    if (r.error) {
      return caja.replaceChildren(h('header', h('span.punto.mal'), 'Error', h('span.crece'), r.linea ? h('button.boton', { onclick: () => cm.irALinea(r.linea) }, `Ir a la línea ${r.linea}`) : null),
        h('div.cuerpo.error', { role: 'alert' }, h('p', r.error), r.prueba && h('p.medio', 'Prueba: ' + r.prueba)));
    }
    const que = r.guardado ? h('span.t-bien', `Guardado en ${r.base}`) : r.soloLectura ? h('span', 'Solo lectura') : r.soloConsulto ? null
      : h('span.t-aviso', { title: 'Marca «Guardar en la base» para conservar los cambios' }, `Se deshizo: ${r.base} no cambió`);
    caja.replaceChildren(
      h('header', h('span.punto.bien'), r.resultados.length ? plural(r.resultados.reduce((n, t) => n + t.total, 0), 'fila', 'filas') : 'Listo', h('span.tenue', `${r.ms} ms`), h('span.crece'), que),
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
        : h('button.boton.principal.ejecutar', { title: 'Ctrl+Enter', onclick: () => ejecutar() }, 'Ejecutar'),
      h('span.medio.corta', 'en ', h('b', { style: 'color:var(--fuerte)' }, e.nombre)),
      e.produccion && h('span.etiqueta.prod', 'producción'),
      e.personal ? h('label.marca', { title: 'Sin marcar, lo que cambies se deshace al terminar' },
        h('input', { type: 'checkbox', checked: guardarEnBase, onchange: (ev) => { guardarEnBase = ev.target.checked; } }), 'Guardar en la base')
        : h('span.tenue', 'solo lectura'),
      h('span.crece'),
      d.ruta && h('button.boton', { disabled: !sucio(d), title: 'Ctrl+S', onclick: () => guardar().catch(fallo) }, 'Guardar archivo')),
    m ? h('div.nota', `Esta migración ya está aplicada en ${e.nombre}. Si la cambias, deja de cuadrar: mejor crea otra.`) : '');
    const hay = !!cm && cm.aEjecutar().texto !== cm.texto();
    const b = $('.ejecutar', raiz);
    if (b && hay) b.textContent = 'Ejecutar selección';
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
          as.length ? null : h('p.tenue', { style: 'padding:2px 8px;font-size:12.5px' }, 'Vacío')];
      };
      caja.replaceChildren(...[grupo('migraciones', 'Migraciones', 'nueva-migracion', '¿Qué hace la migración?', 'crear tabla facturas'),
        grupo('repetibles', 'Vistas y funciones', 'nuevo-repetible', 'Nombre (con carpeta si quieres)', 'vistas/ventas por mes'),
        grupo('seeds', 'Datos de prueba', 'nuevo-seed', '¿Qué datos son?', 'clientes de prueba')].flat(3).filter(Boolean));
      return;
    }
    const s = esquemas.get(base);
    if (!s?.objetos) return caja.replaceChildren(h('p.tenue', { style: 'padding:8px' }, s?.error || 'Leyendo tablas…'));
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
          }, h('span.tenue', ab ? '▾' : '▸'), h('span.corta', o.nombre)),
          ab ? h('div.columnas',
            o.tipo === 'tabla' || o.tipo.startsWith('vista') ? h('button.hoja-arbol', { style: 'color:var(--fuerte)', onclick: () => verDatos(o.nombre) }, 'Ver datos') : null,
            h('button.hoja-arbol', { style: 'color:var(--fuerte)', onclick: () => verDDL(o) }, 'Ver su SQL'),
            (o.columnas || []).map(c => h('button.hoja-arbol', { title: `${c.nombre} ${c.tipo} (clic para escribirla)`, onclick: () => cm.insertar(c.nombre) }, h('span.corta', c.nombre), h('span.tenue.corta', c.pk ? 'llave' : tipoCorto(c.tipo))))) : null];
        })] : [];
      }).filter(Boolean));
      if (!lista.children.length) lista.append(h('p.tenue', { style: 'padding:8px' }, q ? 'Nada con ese nombre.' : 'Esta base está vacía.'));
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
    const caja = h('div', { style: 'max-height:55vh;overflow:auto;border:1px solid var(--borde);border-radius:8px' });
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

  return { pintar, abrir, reiniciar, recargar, alCambiarBase, guardarVista, haySinGuardar: () => docs.some(sucio) };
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
  $('#app').replaceChildren(h('div.bienvenida',
    h('div', h('h1', 'Marga'), h('p.medio', 'Control de versiones para tu base de datos.')),
    h('div.fila', h('button.boton.principal', { onclick: () => elegirCarpeta(entrar) }, 'Abrir un proyecto'), h('button.boton', { onclick: () => crearProyecto() }, 'Crear uno nuevo')),
    recientes.length ? h('section.tarjeta', h('header', h('h2', 'Recientes')), h('ul.recientes', recientes.map(r =>
      h('li', h('button', { onclick: () => entrar(r.ruta).catch(fallo) }, h('b', r.nombre), h('span.tenue', ` · ${MOTORES[r.motor] || r.motor}`), h('div.tenue.corta', r.ruta)))))) : null));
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
      ...actual.carpetas.map(c => h('button', { type: 'button', onclick: () => ver(c.ruta) }, h('span.corta.crece', c.nombre), c.proyecto && h('span.etiqueta', 'proyecto')))].filter(Boolean));
    lista.scrollTop = 0;
    alCambiar?.(actual);
  }
  ver('');
  return { cuerpo: [ruta, lista], ruta: () => ruta.value.trim(), actual: () => actual };
}

function elegirCarpeta(entrar) {
  const x = explorador();
  dialogo({ titulo: 'Abrir un proyecto', aceptar: 'Abrir esta carpeta', cuerpo: [h('p.medio', 'Elige la carpeta donde está tu proyecto de Marga.'), ...x.cuerpo], alAceptar: () => entrar(x.ruta()) });
}

function crearProyecto() {
  const nombre = h('input', { type: 'text', placeholder: 'El de la carpeta', autocomplete: 'off' });
  const motor = h('select', Object.entries(MOTORES).map(([v, t]) => h('option', { value: v }, t)));
  const x = explorador();
  dialogo({
    titulo: 'Crear un proyecto', aceptar: 'Crear aquí',
    cuerpo: [h('p.medio', 'Elige la carpeta de tu aplicación. Marga agrega ahí las carpetas .marga y migrations.'), ...x.cuerpo, h('label.campo', 'Nombre', nombre), h('label.campo', 'Motor', motor)],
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
  $('#app').replaceChildren(h('div.bienvenida', h('h1', 'Marga'), h('p', e.message)));
}
