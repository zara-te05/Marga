/**
 * Las rocas de Marga. Cada clase de migración tiene un color y una trama, como en los mapas
 * geológicos: la trama la distingue también sin color.
 *
 * Los colores salen de la escala cromática de los periodos geológicos; las tramas, de las que usan
 * los servicios geológicos para dibujar columnas estratigráficas (dibujadas aquí de nuevo).
 */
const NS = 'http://www.w3.org/2000/svg';
export function s(etiqueta, attrs = {}, ...hijos) {
  const el = document.createElementNS(NS, etiqueta);
  for (const [k, v] of Object.entries(attrs)) if (v !== null && v !== undefined && v !== false) el.setAttribute(k, v);
  el.append(...hijos.flat().filter(Boolean));
  return el;
}

export const CLASES = {
  tabla: { nombre: 'Crea tablas', claro: '#93c9d6', fuerte: '#2c86a1' },
  altera: { nombre: 'Cambia tablas', claro: '#abc88f', fuerte: '#5b8641' },
  quita: { nombre: 'Borra tablas o columnas', claro: '#e59d8b', fuerte: '#b23d29' },
  objeto: { nombre: 'Vistas, funciones y tipos', claro: '#c5abd1', fuerte: '#7a4a91' },
  indice: { nombre: 'Índices', claro: '#f2d272', fuerte: '#c2941a' },
  datos: { nombre: 'Cambia datos', claro: '#f4bb88', fuerte: '#cf7730' },
  otra: { nombre: 'Otros cambios', claro: '#bcc5c6', fuerte: '#77858a' },
  suelo: { nombre: 'Vistas y funciones de sql/', claro: '#cdb08a', fuerte: '#7d5c3a' },
  basamento: { nombre: 'Motor', claro: '#dcb9b5', fuerte: '#9f6764' },
};

const TRAMAS = {
  tabla: [30, 16, 'M0 .5H30M0 8.5H30M8 .5V8.5M23 8.5V16.5'],
  altera: [34, 16, 'M1 4H14M7 4V10M18 12H32M25 12V18M25 0V2'],
  objeto: [30, 16, 'M0 .5H30M0 8.5H30M12 .5 7 8.5M27 8.5 22 16.5'],
  indice: [34, 22, 'M5 8l4.5-6 4.5 6zM21 19l4.5-6 4.5 6z'],
  quita: [12, 12, 'M0 12 12 0M-3 3 3-3M9 15 15 9M3 3 9 9'],
  otra: [28, 14, 'M2 3.5H11M17 10.5H26M15 3.5h.01M20 3.5h.01M4 10.5h.01M9 10.5h.01'],
  datos: [22, 18, 'M3 4h.01M12 2h.01M18 7h.01M7 10h.01M15 13h.01M2 15h.01M20 16h.01M10 6h.01'],
  suelo: [14, 10, 'M3 10C3 6 2 4 1 2M4 10C4 6 5 4 7 2M10 10V5'],
  basamento: [40, 34, 'M6 8h7M9.5 4.5v7M27 5l3 6 3-6M17 21h7M20.5 17.5v7M3 24l3 6 3-6M32 27h6M35 24v6'],
};

/** Definiciones que usan todos los dibujos: se ponen una vez en la página. */
export function ponerDefiniciones() {
  if (document.getElementById('rocas')) return;
  // Manchas de acuarela: ruido suave, siempre el mismo.
  const c = document.createElement('canvas');
  c.width = c.height = 192;
  const g = c.getContext('2d');
  const azar = semilla('marga');
  for (let i = 0; i < 90; i++) {
    const x = azar() * 192, y = azar() * 192, r = 14 + azar() * 46;
    for (const dx of [-192, 0, 192]) for (const dy of [-192, 0, 192]) { // que se repita sin costura
      const m = g.createRadialGradient(x + dx, y + dy, 0, x + dx, y + dy, r);
      const claro = i % 4, t = claro ? '255,255,255' : '20,38,59', a = claro ? .055 : .035;
      m.addColorStop(0, `rgba(${t},${a})`); m.addColorStop(.8, `rgba(${t},${a * .7})`); m.addColorStop(1, `rgba(${t},0)`);
      g.fillStyle = m;
      g.fillRect(0, 0, 192, 192);
    }
  }
  document.body.append(s('svg', { id: 'rocas', width: 0, height: 0, 'aria-hidden': 'true', style: 'position:absolute' }, s('defs', {},
    Object.entries(TRAMAS).map(([id, [w, h, d]]) => s('pattern', { id: 'trama-' + id, width: w, height: h, patternUnits: 'userSpaceOnUse' },
      s('path', { d, fill: 'none', stroke: '#14263b', 'stroke-width': id === 'datos' ? 2 : 1, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }))),
    s('pattern', { id: 'acuarela', width: 192, height: 192, patternUnits: 'userSpaceOnUse' }, s('image', { href: c.toDataURL(), width: 192, height: 192 })))));
}

/** Números al azar que siempre salen iguales para el mismo texto. */
export function semilla(texto) {
  let a = 2166136261;
  for (const ch of texto) a = Math.imul(a ^ ch.codePointAt(0), 16777619);
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** Una muestra de la roca, para la leyenda y las fichas. */
export function muestra(clase, ancho = 34, alto = 20) {
  const c = CLASES[clase] || CLASES.otra;
  return s('svg', { class: 'muestra', width: ancho, height: alto, 'aria-hidden': 'true' },
    s('rect', { width: ancho, height: alto, fill: c.claro }), s('rect', { width: ancho, height: alto, fill: `url(#trama-${clase})`, opacity: .6 }),
    s('rect', { x: .5, y: .5, width: ancho - 1, height: alto - 1, fill: 'none', stroke: '#14263b' }));
}
