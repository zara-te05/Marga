/**
 * El diagrama del esquema: cajas planas y líneas rectas. Las tablas de las que dependen las demás
 * quedan abajo; las que dependen de ellas, encima. Solo la elegida y sus relaciones llevan color.
 */
const ANCHO = 270, FILA = 25, CABEZA = 42, SEP_X = 54, SEP_Y = 92, MAX = 9;

function s(etiqueta, atributos = {}) {
  const el = document.createElementNS('http://www.w3.org/2000/svg', etiqueta);
  for (const [k, v] of Object.entries(atributos)) if (v !== null) el.setAttribute(k, v);
  return el;
}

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
    zoom = Math.min(1, (caja.clientWidth - 60) / tam[0], (caja.clientHeight - 104) / tam[1]);
    zoom = Math.max(.2, zoom);
    tx = (caja.clientWidth - tam[0] * zoom) / 2; ty = (caja.clientHeight - 64 - tam[1] * zoom) / 2; // abajo van los botones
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
    let via = 0;
    for (const { t, x, y, alto } of cajas.values()) (t.fks || []).forEach((f, i) => {
      const o = cajas.get(f.tabla);
      if (!o) return;
      const viva = elegida === t.nombre || elegida === f.tabla;
      const n = t.fks.length, x1 = x + ANCHO * (i + 1) / (n + 1);
      if (o.t === t) { ps.push(s('path', { class: viva ? 'viva' : null, d: `M${x + ANCHO} ${y + 14}h20v28h-20` })); return; }
      const y1 = y + alto, x2 = o.x + ANCHO / 2, y2 = o.y;
      // Cada relación baja por su propia vía para que no se encimen.
      const medio = Math.abs(x1 - x2) < 1 ? y1 : y2 > y1 ? y1 + 18 + (via++ % 6) * 10 : y1 + 18;
      ps.push(s('path', { class: viva ? 'viva' : null, d: `M${x1} ${y1}V${medio}H${x2}V${y2}` }), s('path', { class: 'punta' + (viva ? ' viva' : ''), d: `M${x2 - 7} ${y2 - 14}h14v14h-14z` }));
    });
    // Las de la tabla elegida, encima.
    lineas.replaceChildren(...ps.sort((a, b) => a.classList.contains('viva') - b.classList.contains('viva')));
  }
  function elegir(n, centrar) {
    elegida = n;
    plano.querySelectorAll('.tabla').forEach(b => b.setAttribute('aria-pressed', String(b.dataset.tabla === n)));
    relaciones();
    const c = centrar && cajas.get(n);
    if (!c) return;
    // Si quedó fuera de la vista, se trae.
    const x = tx + c.x * zoom, y = ty + c.y * zoom;
    if (x < 0 || y < 0 || x + ANCHO * zoom > caja.clientWidth || y + c.alto * zoom > caja.clientHeight) {
      tx = caja.clientWidth / 2 - (c.x + ANCHO / 2) * zoom; ty = caja.clientHeight / 2 - (c.y + c.alto / 2) * zoom;
      mover();
    }
  }

  return {
    elegir,
    pintar(tablas) {
      const nv = niveles(tablas), max = Math.max(0, ...nv.values()), filas = Array.from({ length: max + 1 }, () => []);
      tablas.forEach(t => filas[max - nv.get(t.nombre)].push(t));
      // Un nivel con muchas tablas se reparte en varias hileras.
      const cabe = Math.max(4, Math.ceil(Math.sqrt(tablas.length) * 1.5));
      const hileras = filas.flatMap((f) => { const o = []; f.sort((a, b) => a.nombre.localeCompare(b.nombre)); for (let j = 0; j < f.length; j += cabe) o.push(f.slice(j, j + cabe)); return o; });
      const alto = (t) => CABEZA + Math.min(t.columnas.length, MAX) * FILA + (t.columnas.length > MAX ? FILA : 0) + 10;
      const W = Math.max(...hileras.map(f => f.length * (ANCHO + SEP_X) - SEP_X), ANCHO);
      cajas = new Map();
      let y = 0;
      for (const f of hileras) {
        // Cada tabla, debajo de las que la usan: se cruzan menos líneas.
        const centro = new Map(f.map(t => { const xs = [...cajas.values()].filter(c => c.t.fks?.some(k => k.tabla === t.nombre)).map(c => c.x); return [t, xs.length ? xs.reduce((a, b) => a + b) / xs.length : W / 2]; }));
        f.sort((a, b) => centro.get(a) - centro.get(b));
        const hMax = Math.max(...f.map(alto)), w = f.length * (ANCHO + SEP_X) - SEP_X;
        f.forEach((t, i) => cajas.set(t.nombre, { t, x: (W - w) / 2 + i * (ANCHO + SEP_X), y: y + hMax - alto(t), alto: alto(t) }));
        y += hMax + SEP_Y;
      }
      tam = [W, y - SEP_Y];
      lineas.setAttribute('width', W + 40); lineas.setAttribute('height', tam[1]);
      plano.querySelectorAll('.tabla').forEach(b => b.remove());
      for (const { t, x, y: arriba, alto: a } of cajas.values()) {
        const fk = new Set((t.fks || []).flatMap(f => f.columnas));
        plano.append(h('button.tabla', { 'data-tabla': t.nombre, 'aria-pressed': 'false', style: `left:${x}px;top:${arriba}px;width:${ANCHO}px;height:${a}px`, onclick: () => { elegir(t.nombre); alElegir(t); } },
          h('span.titulo', t.nombre),
          t.columnas.slice(0, MAX).map(c => h('span.columna', { clase: c.pk ? 'llave' : fk.has(c.nombre) ? 'ajena' : '' }, h('span', c.nombre), h('span', tipoCorto(c.tipo)))),
          t.columnas.length > MAX ? h('span.columna', h('span', `y ${t.columnas.length - MAX} más`)) : null));
      }
      elegir(cajas.has(elegida) ? elegida : null);
      ajustar();
    },
  };
}
