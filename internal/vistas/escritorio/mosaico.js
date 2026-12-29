/**
 * El mosaico: cada base es una hilera de color y cada migración, un cuadro. Lleno: aplicada.
 * Vacío: le falta. Inclinado: alguien cambió la base a mano. Los colores están en app.css.
 */

export const COLORES = [['rosa', 'Rosa'], ['morado', 'Morado'], ['naranja', 'Naranja'], ['amarillo', 'Amarillo'], ['verde', 'Verde'], ['turquesa', 'Turquesa'], ['cafe', 'Café'], ['gris', 'Gris']];
const DE_SIEMPRE = [[/^sandbox$/i, 'morado'], [/stag|^qa|test|prueba|^pre/i, 'naranja'], [/^(dev|local|desa)/i, 'rosa']];
const LIBRES = ['verde', 'turquesa', 'cafe', 'rosa', 'naranja', 'morado'];

/** El color de cada base: el que eligió la persona, el de siempre según su nombre o uno libre. */
export function repartirColores(bases, elegidos = {}) {
  const de = new Map(), usado = (c) => [...de.values()].includes(c);
  for (const b of bases) if (COLORES.some(([c]) => c === elegidos[b.nombre])) de.set(b.nombre, elegidos[b.nombre]);
  for (const b of bases) {
    const suyo = b.produccion || /^prod/i.test(b.nombre) ? 'amarillo' : DE_SIEMPRE.find(([re]) => re.test(b.nombre))?.[1];
    if (!de.has(b.nombre) && suyo && !usado(suyo)) de.set(b.nombre, suyo);
  }
  // El amarillo se guarda para producción.
  for (const b of bases) if (!de.has(b.nombre)) de.set(b.nombre, LIBRES.find(c => !usado(c)) || 'gris');
  return de;
}

/** 0007 → 7. Las versiones con fecha se quedan como están. */
export const numero = (v) => /^\d{1,6}$/.test(v) ? String(Number(v)) : v;
const letra = (t) => t.length > 9 ? 'chica' : t.length > 4 ? 'media' : '';

/** Una hilera corta con las últimas migraciones, para la cabeza de los paneles. */
export function crearTira(h, { cuadros, drift }) {
  const ultimos = cuadros.slice(-7), puestas = cuadros.filter(Boolean).length;
  return h('div.tira', { role: 'img', 'aria-label': `${puestas} de ${cuadros.length} migraciones${drift ? ' y cambios a mano' : ''}` },
    ultimos.map(x => h('span', { clase: x ? 'llena' : '' })), drift ? h('span.llena.inclinada') : null);
}

/**
 * Hileras cortas para comparar dos lados (sandbox y su origen, tú y el servidor).
 * filas: [{ nombre, color, tiene(columna) }]; columnas: [{ version, titulo, nueva }]
 */
export function crearComparacion(h, columnas, filas) {
  const ver = columnas.slice(-8), antes = columnas.length - ver.length;
  return h('div.comparacion', filas.map(f => h('div.hilera', { 'data-color': f.color, role: 'img', 'aria-label': `${f.nombre}: ${columnas.filter(f.tiene).length} de ${columnas.length} migraciones` },
    h('b.corta', f.nombre), antes ? h('span.cuadro.llena.antes', `${numero(columnas[0].version)} a ${numero(columnas[antes - 1].version)}`) : null,
    ver.map(c => { const t = numero(c.version); return h('span.cuadro', { clase: [f.tiene(c) ? 'llena' : '', c.nueva && f.tiene(c) ? 'nueva' : '', letra(t)].filter(Boolean).join(' '), title: c.titulo }, t); }))));
}

const CABEZA = 200, MANO = 128, ACCION = 172, MINIMO = 70, MAXIMO = 108, HUECO = 4;

export function crearMosaico(caja, { h, alElegirBase, alElegirCapa, alAplicar }) {
  let visto = new Map(), conocidas = new Set(), abierto = false, ultimo = null, ancho = 0, estrenado = false;
  new ResizeObserver(() => { if (ultimo && caja.clientWidth && Math.abs(caja.clientWidth - ancho) > 1) pintar(ultimo); else if (ultimo) medirAlto(); }).observe(caja);

  const medirAlto = () => {
    const n = ultimo.filas.length;
    caja.style.setProperty('--alto', Math.round(Math.max(72, Math.min(128, (caja.clientHeight - 96) / n - 14))) + 'px');
  };

  /** Cuántas de las primeras se juntan en un bloque: solo si no caben, y solo las que ya tienen todas. */
  function juntas(migraciones, filas, caben) {
    if (abierto || migraciones.length <= caben) return 0;
    const con = filas.filter(f => f.conectada);
    let n = 0;
    while (con.length && n < migraciones.length && con.every(f => f.situacion(migraciones[n]) === 'aplicada')) n++;
    n = Math.min(n, migraciones.length - Math.min(6, Math.max(2, caben - 3)));
    return n >= 3 ? n : 0;
  }

  function pintar(datos) {
    ultimo = datos;
    ancho = caja.clientWidth;
    medirAlto();
    const { columnas, filas, base, capa } = datos;
    const mano = filas.some(f => f.drift), acciones = !capa && filas.some(f => f.pend && f.nombre !== base); // con la ficha abierta no hay lugar
    const migraciones = columnas.filter(c => !c.sql), sql = columnas.filter(c => c.sql);
    const libre = ancho - 64 - CABEZA - (mano ? MANO : 0) - (acciones ? ACCION : 0) - sql.length * (MINIMO + HUECO * 3);
    const junta = juntas(migraciones, filas, Math.floor(libre / (MINIMO + HUECO)));
    const sueltas = [...migraciones.slice(junta), ...sql];
    const bloque = junta ? 190 : 0;
    const w = Math.max(MINIMO, Math.min(MAXIMO, Math.floor((ancho - 64 - CABEZA - HUECO - (mano ? MANO : 0) - (acciones ? ACCION : 0) - bloque - sql.length * HUECO * 2) / Math.max(1, sueltas.length)) - HUECO - 1));
    const texto = (c) => c.sql ? 'sql' : numero(c.version);
    const rango = junta ? `${numero(migraciones[0].version)} a ${numero(migraciones[junta - 1].version)}` : '';
    const abrir = (si) => () => { abierto = si; pintar(ultimo); };

    const cabezas = h('tr',
      h('td.esquina', abierto && migraciones.length > 3 ? h('button.enlace', { 'data-clave': 'juntar', onclick: abrir(false) }, 'Juntar las que tienen todas') : null),
      junta ? h('th.bloque', { scope: 'col' }, h('button', { 'data-clave': 'bloque', title: 'Verlas una por una', onclick: abrir(true) }, `Las ${junta} que ya tienen todas`)) : null,
      sueltas.map(c => h('th', { scope: 'col', clase: c.sql ? 'de-sql' : '' }, h('button', { 'data-clave': 'c' + c.id, 'aria-pressed': String(c.id === capa), 'aria-label': c.sql ? c.titulo : `${c.version} ${c.titulo}`, title: c.sql ? c.titulo : c.id, onclick: () => alElegirCapa(c.id) }, c.titulo))),
      mano ? h('th.mano', { scope: 'col' }, 'Cambios a mano') : null, acciones ? h('td.accion') : null);

    const cuerpo = filas.map(f => {
      const conocida = conocidas.has(f.nombre);
      return h('tr', { 'data-color': f.color, 'data-hilera': f.nombre, clase: f.nombre === base ? 'elegida' : '' },
        h('th.base', { scope: 'row' }, h('button', { 'data-clave': 'b' + f.nombre, 'data-base': f.nombre, 'aria-pressed': String(f.nombre === base), title: f.titulo, onclick: () => alElegirBase(f.nombre) }, h('b.corta', f.nombre), h('span', f.resumen))),
        junta ? h('td', { onclick: abrir(true) }, h('span.cuadro', { clase: f.conectada ? 'llena' : 'sin-dato' }, f.conectada ? rango : '')) : null,
        sueltas.map(c => {
          const s = f.situacion(c), llave = `${f.nombre}|${c.id}`, llena = s === 'aplicada' || s === 'mal';
          const cae = conocida && f.conectada && llena && visto.get(llave) === false;
          if (f.conectada) visto.set(llave, llena);
          return h('td', { clase: [c.sql ? 'de-sql' : '', c.id === capa ? 'vista-capa' : ''].join(' ').trim(), onclick: () => alElegirCapa(c.id) },
            h('span.cuadro', { clase: [!f.conectada ? 'sin-dato' : llena ? 'llena' : '', s === 'mal' ? 'no-cuadra' : '', cae ? 'cae' : '', letra(texto(c))].filter(Boolean).join(' '), title: s === 'mal' ? 'No cuadra con su archivo' : null },
              !f.conectada ? '' : texto(c), h('span.solo-voz', !f.conectada ? 'sin conexión' : s === 'mal' ? ', no cuadra con su archivo' : llena ? ', aplicada' : ', pendiente')));
        }),
        mano ? h('td.mano', f.drift ? h('span.cuadro.llena.inclinada', { title: f.titulo }, String(f.drift)) : null) : null,
        acciones ? h('td.accion', f.pend && f.nombre !== base ? h('button.boton', { 'data-corre': true, onclick: () => alAplicar(f.nombre) }, f.verbo) : null) : null);
    });
    filas.forEach(f => { if (f.conectada) conocidas.add(f.nombre); });

    const enfocado = caja.contains(document.activeElement) ? document.activeElement.dataset.clave : null, [x, y] = [caja.scrollLeft, caja.scrollTop];
    caja.replaceChildren(h('table.mosaico', { 'aria-label': 'Migraciones en cada base' },
      h('colgroup', h('col', { style: `width:${CABEZA + HUECO}px` }), junta ? h('col', { style: `width:${bloque}px` }) : null, sueltas.map(c => h('col', { style: `width:${w + HUECO + (c.sql ? HUECO * 2 : 0)}px` })), mano ? h('col', { style: `width:${MANO}px` }) : null, acciones ? h('col', { style: `width:${ACCION}px` }) : null),
      h('thead', cabezas), h('tbody', cuerpo)));
    // Si no caben, lo reciente es lo que importa: se empieza por la derecha.
    if (!estrenado && filas.some(f => f.conectada)) { estrenado = true; caja.scrollLeft = caja.scrollWidth; } else { caja.scrollLeft = x; caja.scrollTop = y; }
    if (enfocado) [...caja.querySelectorAll('[data-clave]')].find(b => b.dataset.clave === enfocado)?.focus({ preventScroll: true });
  }
  return { pintar };
}

/** La portada: cuatro columnas del mosaico, con un cuadro fuera de lugar. */
export function pintarPortada(caja, h) {
  caja.replaceChildren(...[['rosa', 7], ['morado', 7], ['naranja', 5, true], ['amarillo', 3]].map(([color, n, suelto]) =>
    h('div', { 'data-color': color }, suelto ? h('span.inclinada') : null, Array.from({ length: n }, () => h('span')))));
}
