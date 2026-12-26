/**
 * El corte: el proyecto dibujado como un terreno.
 *
 * Cada migración es una capa; la más vieja, abajo. A la izquierda están las que hay en tus archivos y
 * cada base es una perforación. Donde una base no tiene una migración, la capa se adelgaza y se acaba
 * antes de llegar: el terreno baja justo lo que le falta.
 */
import { s, CLASES, semilla, ponerDefiniciones } from './rocas.js';

const PASO = 9;            // cada cuántos px se calcula el contorno
const CIELO = 150;         // lugar para los nombres de las bases
const ROCA_MADRE = 74;
const MARGEN = 248;        // a la izquierda van los nombres de las capas
const ANCHO_BASE = 176;
const MESETA = 46;         // alrededor de una perforación el terreno es plano
const BROCA = 30;

const suave = (t) => t * t * t * (t * (t * 6 - 15) + 10);
const grosor = (c) => c.clase === 'suelo' ? 15 : Math.round(Math.min(72, Math.max(31, 25 + 6 * Math.sqrt(c.lineas || 1))));
const quieto = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

/** Ondulación del terreno: casi igual entre capas vecinas, para que no se crucen. */
function relieve(texto, fuerza = 1) {
  const r = semilla(texto), a = r() * 6.3, b = r() * 6.3, c = r() * 6.3;
  return (x, k) => fuerza * (6 * Math.sin(x / 190 + a + k * .17) + 3 * Math.sin(x / 71 + b + k * .31) + 1.1 * Math.sin(x / 23 + c + k * .8));
}

const trazo = (pts) => pts.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join('');

/** Dibuja las capas entre contornos (lista de puntos, de abajo hacia arriba). */
function pintarCapas(clases, contornos, prefijo, extra = () => ({})) {
  return clases.map((clase, i) => {
    const c = CLASES[clase] || CLASES.otra, abajo = contornos[i], arriba = contornos[i + 1];
    const d = trazo(abajo) + trazo([...arriba].reverse()).replace('M', 'L') + 'Z', id = `${prefijo}-${i}`;
    return s('g', { class: 'capa', ...extra(i) },
      s('clipPath', { id }, s('path', { d })),
      s('path', { d, fill: c.claro }),
      // La capa es más intensa en su base y se aclara hacia arriba, como en el mapa de Smith de 1815.
      s('g', { 'clip-path': `url(#${id})`, fill: 'none', stroke: c.fuerte },
        s('path', { d: trazo(abajo), 'stroke-width': 34, opacity: .2 }), s('path', { d: trazo(abajo), 'stroke-width': 19, opacity: .28 }), s('path', { d: trazo(abajo), 'stroke-width': 8, opacity: .5 })),
      s('path', { d, fill: 'url(#acuarela)' }),
      s('path', { class: 'trama', d, fill: `url(#trama-${clase})` }),
      s('path', { class: 'contorno', d: trazo(arriba) }));
  });
}

export function crearCorte(caja, { alElegirBase, alElegirCapa, h }) {
  ponerDefiniciones();
  const lienzo = h('div.corte-lienzo');
  caja.append(lienzo);
  let datos = null, ancho = 0, animacion = 0;
  const visto = new Map(); // "base|capa" -> presencia que se está enseñando (0 a 1)
  let conocidas = new Set(); // bases de las que ya se enseñó algo: solo en ellas se anima un cambio

  function presencias(meta) {
    const p = new Map();
    for (const c of datos.capas) {
      p.set('|' + c.id, c.archivo ? 1 : 0);
      for (const b of datos.bases) p.set(b.nombre + '|' + c.id, meta || !conocidas.has(b.nombre) ? b.tiene(c) : (visto.get(b.nombre + '|' + c.id) ?? b.tiene(c)));
    }
    return p;
  }

  function dibujar(p) {
    const { capas, bases } = datos;
    const W = Math.max(caja.clientWidth, MARGEN + bases.length * ANCHO_BASE + 30);
    ancho = caja.clientWidth;
    const minimo = capas.reduce((n, c) => n + grosor(c), 0);
    // Con pocas capas, más gruesas: que el terreno llene la vista.
    const escala = Math.min(1.75, Math.max(1, (caja.clientHeight - CIELO - ROCA_MADRE - 30) / (minimo || 1)));
    const ancha = (c) => grosor(c) * (c.clase === 'suelo' ? 1 : escala), total = capas.reduce((n, c) => n + ancha(c), 0);
    const H = Math.max(caja.clientHeight, CIELO + total + ROCA_MADRE + 14);
    const suelo = H - ROCA_MADRE;
    const libre = W - MARGEN - 40;
    const xs = bases.map((_, j) => MARGEN + 30 + libre * (j + .5) / bases.length);
    const onda = relieve(datos.semilla);
    // De una base sin conexión no se sabe nada: el terreno pasa de largo.
    const nodos = [['', MARGEN - 120, 120], ...bases.flatMap((b, j) => b.conectada ? [[b.nombre, xs[j], MESETA]] : [])];

    // Presencia de una capa en cada x: 1 donde está, y una cuña suave hasta donde ya no.
    const en = (x, id) => {
      let i = 0;
      while (i < nodos.length - 1 && x > nodos[i + 1][1] - nodos[i + 1][2]) i++;
      const a = p.get(nodos[i][0] + '|' + id), sig = nodos[i + 1];
      const desde = nodos[i][1] + nodos[i][2];
      if (!sig || x <= desde) return a;
      return a + (p.get(sig[0] + '|' + id) - a) * suave((x - desde) / (sig[1] - sig[2] - desde));
    };
    const X = [];
    for (let x = 0; x < W; x += PASO) X.push(x);
    X.push(W);
    const contornos = [X.map(x => [x, suelo - onda(x, 0)])];
    const acumulado = X.map(() => [0, 0]); // [alto, capas]
    for (const c of capas) {
      const g = ancha(c);
      contornos.push(X.map((x, i) => {
        const v = en(x, c.id);
        acumulado[i][0] += g * v; acumulado[i][1] += v;
        return [x, suelo - acumulado[i][0] - onda(x, acumulado[i][1])];
      }));
    }
    const alturaEn = (k, x) => { // interpola el contorno k en x
      const i = Math.min(X.length - 2, Math.floor(x / PASO)), [x0, y0] = contornos[k][i], [x1, y1] = contornos[k][i + 1];
      return y0 + (y1 - y0) * (x - x0) / (x1 - x0 || 1);
    };
    const cima = (x) => alturaEn(capas.length, x);

    const elegida = datos.capa;
    const partes = pintarCapas(capas.map(c => c.clase), contornos, 'k', (i) => ({ 'data-capa': capas[i].id, 'data-elegida': capas[i].id === elegida ? '' : null }));
    const madre = CLASES.basamento, dMadre = trazo(contornos[0]) + `L${W} ${H}L0 ${H}Z`;
    const roca = s('g', {}, s('path', { d: dMadre, fill: madre.claro }), s('path', { d: dMadre, fill: 'url(#acuarela)' }), s('path', { class: 'trama', d: dMadre, fill: 'url(#trama-basamento)' }),
      s('path', { class: 'contorno', d: trazo(contornos[0]) }));

    const perforaciones = bases.map((b, j) => {
      const x = xs[j], arriba = cima(x), izq = x - BROCA / 2;
      const g = s('g', { class: 'perforacion', 'data-elegida': b.nombre === datos.base ? '' : null });
      g.append(s('path', { class: 'cable', d: `M${x} ${CIELO - 38}V${arriba}` }));
      if (b.conectada) {
        // El testigo que saca la broca: las mismas capas, más vivas.
        const id = 'broca-' + j;
        g.append(s('clipPath', { id }, s('rect', { x: izq, y: arriba, width: BROCA, height: H - arriba })));
        const nucleo = s('g', { 'clip-path': `url(#${id})` });
        capas.forEach((c, k) => {
          const y1 = alturaEn(k, x), y0 = alturaEn(k + 1, x);
          if (y1 - y0 > .5) nucleo.append(s('rect', { x: izq, y: y0, width: BROCA, height: y1 - y0, fill: (CLASES[c.clase] || CLASES.otra).fuerte, opacity: .62 }), s('path', { class: 'contorno', d: `M${izq} ${y0}h${BROCA}` }));
        });
        g.append(nucleo, s('path', { class: 'tubo', d: `M${izq} ${arriba - 9}V${H}M${izq + BROCA} ${arriba - 9}V${H}` }));
        // Lo que falta depositar.
        let y = arriba;
        capas.forEach(c => {
          const t = ancha(c) * (1 - p.get(b.nombre + '|' + c.id));
          if (!c.archivo || t < 1) return;
          g.append(s('rect', { class: 'fantasma', x: izq, y: y - t, width: BROCA, height: t, fill: (CLASES[c.clase] || CLASES.otra).claro }));
          y -= t;
        });
        if (b.drift) { // una falla: el terreno se movió sin que ninguna capa lo explique
          const f = arriba - 22;
          g.append(s('path', { class: 'falla', d: `M${x - 34} ${f + 86}L${x + 22} ${f}` }), s('path', { class: 'falla flecha', d: `M${x + 27} ${f + 34}L${x + 11} ${f + 58}m0-9v9l8.5-3.5M${x - 24} ${f + 48}L${x - 8} ${f + 24}m0 9v-9l-8.5 3.5` }));
        }
      } else g.append(s('path', { class: 'tubo cortado', d: `M${izq} ${arriba - 9}v60M${izq + BROCA} ${arriba - 9}v60` }));
      return g;
    });

    const svg = s('svg', { width: W, height: H, 'aria-hidden': 'true' }, roca, partes, perforaciones);
    svg.addEventListener('click', (ev) => { const c = ev.target.closest('[data-capa]'); if (c) alElegirCapa(c.dataset.capa); });

    // Los rótulos son botones de verdad: se leen con lector de pantalla y con el teclado.
    const rotulos = capas.map((c, k) => {
      const dueno = c.archivo ? 20 : xs[Math.max(0, bases.findIndex(b => b.tiene(c)))] + 26;
      const xm = c.archivo ? 110 : dueno + 40, y = (alturaEn(k, xm) + alturaEn(k + 1, xm)) / 2;
      const boton = h('button.rotulo', {
        clase: (c.clase === 'suelo' ? 'fino' : ''), style: `left:${dueno}px;top:${y}px`, 'aria-pressed': String(c.id === elegida), title: c.nombre, onclick: () => alElegirCapa(c.id),
        onpointerenter: () => svg.querySelector(`[data-capa="${CSS.escape(c.id)}"]`)?.classList.add('encima'), onpointerleave: () => svg.querySelector('.encima')?.classList.remove('encima'),
      }, c.version && h('b', c.version), h('span', c.titulo));
      return boton;
    });
    const nombres = bases.map((b, j) => h('div.base-cabeza', { style: `left:${xs[j]}px`, clase: b.nombre === datos.base ? 'elegida' : '' },
      h('button', { 'data-base': b.nombre, title: b.estado, 'aria-pressed': String(b.nombre === datos.base), onclick: () => alElegirBase(b.nombre) }, b.nombre),
      h('span', { clase: 't-' + b.tono }, b.estado)));
    lienzo.style.cssText = `width:${W}px;height:${H}px`;
    lienzo.replaceChildren(h('div.cabezas', nombres), svg, ...rotulos, h('span.motor', { style: `top:${H - 34}px` }, datos.motor));
  }

  function pintar(nuevos, animar = true) {
    cancelAnimationFrame(animacion);
    const primera = !datos;
    datos = nuevos;
    const desde = presencias(false), hasta = presencias(true);
    const cambia = [...hasta].some(([k, v]) => desde.get(k) !== v);
    const fijar = () => { conocidas = new Set(datos.bases.filter(b => b.conectada).map(b => b.nombre)); visto.clear(); for (const [k, v] of hasta) visto.set(k, v); };
    if (primera || !cambia || !animar || quieto()) { fijar(); return dibujar(hasta); }
    // Al aplicar una migración su capa se deposita; al revertirla, se erosiona.
    const t0 = performance.now(), dura = 1100;
    const cuadro = (t) => {
      const a = suave(Math.min(1, (t - t0) / dura));
      const p = new Map([...hasta].map(([k, v]) => [k, desde.get(k) + (v - desde.get(k)) * a]));
      for (const [k, v] of p) visto.set(k, v);
      dibujar(p);
      if (a < 1) animacion = requestAnimationFrame(cuadro); else fijar();
    };
    animacion = requestAnimationFrame(cuadro);
  }

  new ResizeObserver(() => { if (datos && caja.clientWidth && caja.clientWidth !== ancho) pintar(datos, false); }).observe(caja);
  return { pintar, alInicio() { caja.scrollTop = 0; } };
}

/** El testigo de una base: su columna, para tenerla a la vista en las demás pantallas. */
export function pintarTestigo(caja, capas, base) {
  ponerDefiniciones();
  const H = caja.clientHeight, W = caja.clientWidth;
  if (!H || !W) return;
  const madre = 40, lista = capas.filter(c => c.archivo || base?.tiene(c));
  const total = lista.reduce((n, c) => n + grosor(c), 0);
  const f = Math.min(1.25, (H - madre - 70) / (total || 1));
  const onda = relieve(base?.nombre || 'x', W < 90 ? .5 : 1);
  const orden = [...lista.filter(c => base?.tiene(c)), ...lista.filter(c => !base?.tiene(c))];
  const hay = orden.filter(c => base?.tiene(c));
  let y = H - madre;
  const X = [];
  for (let x = 0; x <= W; x += W < 90 ? 7 : PASO) X.push(x);
  X.push(W);
  const lento = W < 90 ? 4 : 1, contornos = [X.map(x => [x, y - onda(x * lento, 0)])];
  hay.forEach((c, k) => { y -= grosor(c) * f; contornos.push(X.map(x => [x, y - onda(x * lento, k + 1)])); });
  const dM = trazo(contornos[0]) + `L${W} ${H}L0 ${H}Z`;
  const svg = s('svg', { width: W, height: H, 'aria-hidden': 'true' }, s('path', { d: dM, fill: CLASES.basamento.claro }), s('path', { class: 'trama', d: dM, fill: 'url(#trama-basamento)' }), s('path', { class: 'contorno', d: trazo(contornos[0]) }),
    pintarCapas(hay.map(c => c.clase), contornos, 'testigo'));
  for (const c of orden.slice(hay.length)) {
    const t = grosor(c) * f;
    svg.append(s('rect', { class: 'fantasma', x: 5, y: y - t - 6, width: W - 10, height: t, fill: (CLASES[c.clase] || CLASES.otra).claro }));
    y -= t;
  }
  if (base?.drift) svg.append(s('path', { class: 'falla', d: W < 90 ? `M4 ${H * .62}L${W - 4} ${H * .62 - 46}` : `M${W * .5} ${y + 128}l50 -116` }));
  caja.replaceChildren(svg);
}

/** Una sola capa a lo ancho: la que se va a depositar. */
export function pintarBanda(caja, clase, texto) {
  ponerDefiniciones();
  const W = Math.max(caja.clientWidth, 300), H = 96, onda = relieve(texto, 1.1), X = [];
  for (let x = 0; x <= W + PASO; x += PASO) X.push(x);
  const contornos = [X.map(x => [x, H - 12 - onda(x, 0)]), X.map(x => [x, 24 - onda(x, 1.4)])];
  caja.replaceChildren(s('svg', { width: W, height: H, 'aria-hidden': 'true' }, pintarCapas([clase], contornos, 'banda')));
}

/** El paisaje de la bienvenida: capas plegadas y una falla, a todo lo ancho. */
export function pintarPaisaje(caja) {
  ponerDefiniciones();
  const W = caja.clientWidth, H = caja.clientHeight;
  if (!W) return;
  const clases = ['basamento', 'tabla', 'altera', 'indice', 'tabla', 'objeto', 'datos', 'altera', 'quita', 'tabla', 'altera', 'suelo'];
  const alto = [70, 74, 38, 26, 60, 48, 34, 52, 24, 58, 40, 14], unidad = H / 540;
  const onda = relieve('paisaje', 2.1), X = [], falla = W * .67;
  for (let x = 0; x <= W + PASO; x += PASO) X.push(x);
  const pliegue = (x) => 92 * Math.sin(x / W * 5.1 + 2.5) + 38 * Math.sin(x / W * 11.5 + .4) + (x > falla ? 58 : 0);
  let y = H + 50;
  const contornos = [X.map(x => [x, H + 200])];
  clases.forEach((c, k) => { y -= alto[k] * unidad; contornos.push(X.map(x => [x, y + unidad * (pliegue(x) * (1 - k * .035)) - onda(x, k)])); });
  caja.replaceChildren(s('svg', { width: W, height: H, 'aria-hidden': 'true' }, pintarCapas(clases, contornos, 'paisaje')));
}
