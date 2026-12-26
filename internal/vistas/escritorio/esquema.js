/**
 * El diagrama del esquema. Las tablas de las que dependen las demás quedan abajo, como las capas
 * viejas; las que dependen de ellas, encima.
 */
import { s, CLASES } from './rocas.js';

const ANCHO = 232, FILA = 22, CABEZA = 34, SEP_X = 46, SEP_Y = 92, MAX = 9;
const COLORES = ['tabla', 'altera', 'objeto', 'indice', 'datos', 'quita'];

function niveles(tablas) {
  const por = new Map(tablas.map(t => [t.nombre, t])), memo = new Map();
  const nivel = (n, pila) => {
    if (memo.has(n)) return memo.get(n);
    if (pila.has(n)) return -1; // un ciclo: no cuenta
    pila.add(n);
    let m = -1;
    for (const f of por.get(n).fks || []) if (f.tabla !== n && por.has(f.tabla)) m = Math.max(m, nivel(f.tabla, pila));
    pila.delete(n);
    memo.set(n, m + 1);
    return m + 1;
  };
  tablas.forEach(t => nivel(t.nombre, new Set()));
  return memo;
}

export function crearEsquema(caja, { h, tipoCorto, alElegir }) {
  let cajas = new Map(), zoom = 1, tx = 0, ty = 0, tam = [1, 1], elegida = null;
  const lineas = s('svg', { 'aria-hidden': 'true' }), plano = h('div.plano', lineas);
  const cuanto = h('span.cuanto');
  caja.replaceChildren(plano, h('div.lupa', h('button', { 'aria-label': 'Alejar', onclick: () => acercar(1 / 1.25) }, '−'), cuanto, h('button', { 'aria-label': 'Acercar', onclick: () => acercar(1.25) }, '+'), h('button.ajustar', { onclick: ajustar }, 'Ver todo')));

  const mover = () => { plano.style.transform = `translate(${tx}px,${ty}px) scale(${zoom})`; cuanto.textContent = Math.round(zoom * 100) + '%'; };
  function acercar(f, x = caja.clientWidth / 2, y = caja.clientHeight / 2) {
    const z = Math.min(2, Math.max(.2, zoom * f));
    tx = x - (x - tx) * z / zoom; ty = y - (y - ty) * z / zoom; zoom = z;
    mover();
  }
  function ajustar() {
    zoom = Math.min(1, (caja.clientWidth - 60) / tam[0], (caja.clientHeight - 60) / tam[1]);
    zoom = Math.max(.2, zoom);
    tx = (caja.clientWidth - tam[0] * zoom) / 2; ty = (caja.clientHeight - tam[1] * zoom) / 2;
    mover();
  }
  caja.addEventListener('wheel', (ev) => {
    ev.preventDefault();
    const r = caja.getBoundingClientRect();
    if (ev.ctrlKey || !ev.shiftKey && Math.abs(ev.deltaY) >= Math.abs(ev.deltaX)) acercar(Math.exp(-ev.deltaY / 500), ev.clientX - r.left, ev.clientY - r.top);
    else { tx -= ev.deltaX || ev.deltaY; mover(); }
  }, { passive: false });
  caja.addEventListener('pointerdown', (ev) => {
    if (ev.button || ev.target.closest('button')) return;
    let [x, y] = [ev.clientX, ev.clientY];
    caja.setPointerCapture(ev.pointerId);
    caja.classList.add('arrastrando');
    const m = (e) => { tx += e.clientX - x; ty += e.clientY - y; [x, y] = [e.clientX, e.clientY]; mover(); };
    caja.addEventListener('pointermove', m);
    caja.addEventListener('pointerup', () => { caja.removeEventListener('pointermove', m); caja.classList.remove('arrastrando'); }, { once: true });
  });

  function relaciones() {
    const ps = [];
    for (const { t, x, y, alto } of cajas.values()) (t.fks || []).forEach((f, i) => {
      const o = cajas.get(f.tabla);
      if (!o) return;
      const viva = elegida === t.nombre || elegida === f.tabla;
      const n = t.fks.length, x1 = x + ANCHO * (i + 1) / (n + 1);
      if (o.t === t) { ps.push(s('path', { class: viva ? 'viva' : null, d: `M${x + ANCHO} ${y + 12}h20v26h-20` })); return; }
      const y1 = y + alto, x2 = o.x + ANCHO / 2, y2 = o.y, c = Math.max(40, Math.abs(y2 - y1) / 2);
      ps.push(s('path', { class: viva ? 'viva' : null, d: `M${x1} ${y1}C${x1} ${y1 + c} ${x2} ${y2 - c} ${x2} ${y2 - 6}m-4.5-5 4.5 6 4.5-6` }));
    });
    lineas.replaceChildren(...ps);
  }
  function elegir(n) {
    elegida = n;
    plano.querySelectorAll('.tabla').forEach(b => b.setAttribute('aria-pressed', String(b.dataset.tabla === n)));
    relaciones();
  }

  return {
    elegir,
    pintar(tablas) {
      const nv = niveles(tablas), max = Math.max(0, ...nv.values()), filas = Array.from({ length: max + 1 }, () => []);
      tablas.forEach(t => filas[max - nv.get(t.nombre)].push(t));
      // Un nivel con muchas tablas se reparte en varias hileras.
      const cabe = Math.max(4, Math.ceil(Math.sqrt(tablas.length) * 1.5));
      const hileras = filas.flatMap((f, i) => { const o = []; f.sort((a, b) => a.nombre.localeCompare(b.nombre)); for (let j = 0; j < f.length; j += cabe) o.push([f.slice(j, j + cabe), max - i]); return o; });
      const alto = (t) => CABEZA + Math.min(t.columnas.length, MAX) * FILA + (t.columnas.length > MAX ? FILA : 0) + 8;
      const W = Math.max(...hileras.map(([f]) => f.length * (ANCHO + SEP_X) - SEP_X), ANCHO);
      cajas = new Map();
      let y = 0;
      for (const [f, n] of hileras) {
        // Cada tabla, debajo de las que la usan: se cruzan menos líneas.
        const centro = new Map(f.map(t => { const xs = [...cajas.values()].filter(c => c.t.fks?.some(k => k.tabla === t.nombre)).map(c => c.x); return [t, xs.length ? xs.reduce((a, b) => a + b) / xs.length : W / 2]; }));
        f.sort((a, b) => centro.get(a) - centro.get(b));
        const hMax = Math.max(...f.map(alto)), w = f.length * (ANCHO + SEP_X) - SEP_X;
        f.forEach((t, i) => cajas.set(t.nombre, { t, x: (W - w) / 2 + i * (ANCHO + SEP_X), y: y + hMax - alto(t), alto: alto(t), n }));
        y += hMax + SEP_Y;
      }
      tam = [W, y - SEP_Y];
      lineas.setAttribute('width', W + 40); lineas.setAttribute('height', tam[1]);
      plano.querySelectorAll('.tabla').forEach(b => b.remove());
      for (const { t, x, y: arriba, alto: a, n } of cajas.values()) {
        const fk = new Set((t.fks || []).flatMap(f => f.columnas));
        plano.append(h('button.tabla', { 'data-tabla': t.nombre, 'aria-pressed': 'false', style: `left:${x}px;top:${arriba}px;width:${ANCHO}px;height:${a}px`, onclick: () => { elegir(t.nombre); alElegir(t); } },
          h('span.titulo', { style: `background:${CLASES[COLORES[n % COLORES.length]].claro}` }, t.nombre),
          t.columnas.slice(0, MAX).map(c => h('span.columna', { clase: c.pk ? 'llave' : fk.has(c.nombre) ? 'ajena' : '' }, h('span', c.nombre), h('span', tipoCorto(c.tipo)))),
          t.columnas.length > MAX ? h('span.columna', h('span', `y ${t.columnas.length - MAX} más`)) : null));
      }
      elegir(cajas.has(elegida) ? elegida : null);
      ajustar();
    },
  };
}
