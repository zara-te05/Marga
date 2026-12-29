/**
 * Pasa los cambios como los escribe Marga («+ columna clientes.telefono varchar(20)») a frases
 * («Agregaste la columna telefono en clientes»). Lo que no reconoce se enseña tal cual.
 */

// Quién lo hizo: tú (tu base), alguien (una compartida) o en infinitivo (para nombrar la migración).
const VERBOS = {
  agregar: ['Agregaste', 'Se agregó'], crear: ['Creaste', 'Se creó'], borrar: ['Borraste', 'Se borró'], quitar: ['Quitaste', 'Se quitó'],
  cambiar: ['Cambiaste', 'Se cambió'], renombrar: ['Renombraste', 'Se renombró'], permitir: ['Permitiste', 'Se permitió'], volver: ['Volviste', 'Se volvió'],
  convertir: ['Convertiste', 'Se convirtió'], separar: ['Separaste', 'Se separó'], activar: ['Activaste', 'Se activó'], desactivar: ['Desactivaste', 'Se desactivó'],
};
const SIGNO = { '+': 'agregar', '-': 'quitar', '~': 'cambiar' };
const ALTA = { '+': 'crear', '-': 'borrar', '~': 'cambiar' };
const OBJETOS = { 'función': 'la función', procedimiento: 'el procedimiento', 'vista materializada': 'la vista materializada', vista: 'la vista', trigger: 'el trigger', secuencia: 'la secuencia', dominio: 'el dominio', tipo: 'el tipo' };

const conArticulo = (t) => t.replace(/^(tabla|columna) /, 'la $1 ').replace(/^(función|procedimiento|vista materializada|vista|trigger|secuencia|dominio|tipo) /, (_, o) => OBJETOS[o] + ' ');

// Cada regla: lo que reconoce y cómo se dice. Sale [verbo, frase, versión corta para el nombre].
const REGLAS = [
  [/^\+ partición (\S+) de (\S+) /, (m) => ['crear', `la partición ${m[1]} de ${m[2]}`]],
  [/^\+ tabla (.+) \((\d+) columnas\)$/, (m) => ['crear', `la tabla ${m[1]}`, `tabla ${m[1]}`]],
  [/^- tabla (.+)$/, (m) => ['borrar', `la tabla ${m[1]}`, `tabla ${m[1]}`]],
  [/^\+ columna (\S+)\.(\S+) .+$/, (m) => ['agregar', `la columna ${m[2]} en ${m[1]}`, `${m[2]} en ${m[1]}`]],
  [/^- columna (\S+)\.(\S+)$/, (m) => ['borrar', `la columna ${m[2]} de ${m[1]}`, `${m[2]} de ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): tipo (.+) → (.+)$/, (m) => ['cambiar', `el tipo de ${m[2]} en ${m[1]}, de ${m[3]} a ${m[4]}`, `tipo de ${m[2]} en ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): ahora acepta NULL$/, (m) => ['permitir', `que ${m[2]} quede sin valor en ${m[1]}`, `${m[2]} sin valor en ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): ahora es NOT NULL$/, (m) => ['volver', `obligatoria la columna ${m[2]} en ${m[1]}`, `obligatoria ${m[2]} en ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): identidad cambió$/, (m) => ['cambiar', `la numeración automática de ${m[2]} en ${m[1]}`, `numeración de ${m[2]} en ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): default ".*" → ""$/, (m) => ['quitar', `el valor inicial de ${m[2]} en ${m[1]}`, `valor inicial de ${m[2]} en ${m[1]}`]],
  [/^~ columna (\S+)\.(\S+): default /, (m) => ['cambiar', `el valor inicial de ${m[2]} en ${m[1]}`, `valor inicial de ${m[2]} en ${m[1]}`]],
  [/^~ llave primaria de (\S+): /, (m) => ['cambiar', `la llave primaria de ${m[1]}`]],
  [/^([+-]) llave foránea (\S+)\((.+)\) → (.+)$/, (m) => [SIGNO[m[1]], `la relación de ${m[2]} con ${m[4]}`, `relación de ${m[2]} con ${m[4]}`]],
  [/^([+-]) UNIQUE \((.+)\) en (\S+)$/, (m) => [SIGNO[m[1]], `la regla de no repetir ${m[2]} en ${m[3]}`, `único ${m[2]} en ${m[3]}`]],
  [/^([+~-]) índice (\S+) en (\S+)( cambió)?$/, (m) => [SIGNO[m[1]], `el índice ${m[2]} en ${m[3]}`, `índice ${m[2]}`]],
  [/^([+~-]) check (\S+) en (\S+?)(: .*)?$/, (m) => [SIGNO[m[1]], `la validación ${m[2]} en ${m[3]}`, `validación ${m[2]} en ${m[3]}`]],
  [/^([+~-]) comentario en ([^:]+)(: .*)?$/, (m) => [SIGNO[m[1]], `el comentario de ${conArticulo(m[2])}`, `comentario de ${m[2]}`]],
  [/^~ tabla (\S+): ahora es una partición de (\S+) /, (m) => ['convertir', `${m[1]} en una partición de ${m[2]}`]],
  [/^~ tabla (\S+): ya no es una partición de (\S+)$/, (m) => ['separar', `la partición ${m[1]} de ${m[2]}`]],
  [/^~ partición (\S+): /, (m) => ['cambiar', `los límites de la partición ${m[1]}`]],
  [/^~ particiones de (\S+): /, (m) => ['cambiar', `la forma de partir ${m[1]}`]],
  [/^~ seguridad por filas de (\S+): (activada|desactivada)$/, (m) => [m[2] === 'activada' ? 'activar' : 'desactivar', `la seguridad por filas en ${m[1]}`]],
  [/^([+~-]) política (.+) en (\S+?)(: cambió su definición)?$/, (m) => [ALTA[m[1]], `la política ${m[2]} en ${m[3]}`, `política ${m[2]} en ${m[3]}`]],
  [/^~ tipo (\S+): ([+-]) valor '(.*)'$/, (m) => [SIGNO[m[2]], `el valor ${m[3]} ${m[2] === '+' ? 'al' : 'del'} tipo ${m[1]}`, `${m[3]} ${m[2] === '+' ? 'a' : 'de'} ${m[1]}`]],
  [/^\+ tipo (\S+) \(/, (m) => ['crear', `el tipo ${m[1]}`, `tipo ${m[1]}`]],
  [/^\+ dominio (\S+) \(/, (m) => ['crear', `el dominio ${m[1]}`, `dominio ${m[1]}`]],
  [/^~ (dominio|tipo) (\S+): /, (m) => ['cambiar', `${OBJETOS[m[1]]} ${m[2]}`, `${m[1]} ${m[2]}`]],
  [/^([+~-]) (función|procedimiento|vista materializada|vista|trigger|secuencia|dominio|tipo) (.+?)(: cambió.*)?$/, (m) => [ALTA[m[1]], `${OBJETOS[m[2]]} ${m[3]}`, `${m[2]} ${m[3].replace(/\(.*/, '')}`]],
  [/^(tabla) (\S+) → (\S+)$/, (m) => ['renombrar', `la tabla ${m[2]} a ${m[3]}`, `${m[2]} a ${m[3]}`]],
  [/^(\S+) (\S+)\.(\S+) → (\S+)$/, (m) => ['renombrar', `${m[1] === 'columna' ? 'la columna' : 'el valor'} ${m[3]} a ${m[4]} en ${m[2]}`, `${m[3]} a ${m[4]} en ${m[2]}`]],
];

function leer(linea) {
  for (const [re, decir] of REGLAS) {
    const m = linea.match(re);
    if (m) { const [verbo, frase, corta = frase] = decir(m); return { verbo, frase, corta }; }
  }
  return null;
}

/** El cambio como frase; `quien` es 'tu' o 'alguien'. */
export function enFrase(linea, quien = 'tu') {
  const x = leer(linea);
  if (x) return `${VERBOS[x.verbo][quien === 'tu' ? 0 : 1]} ${x.frase}`;
  return linea.replace(/^[+~-] /, (s) => ({ '+': 'Nuevo: ', '-': 'Quitado: ', '~': 'Cambió: ' })[s[0]]);
}

/** Con los renombres elegidos, «se borró a» y «se agregó b» son un solo cambio. */
export function conRenombres(cambios, renombres) {
  const quitar = [];
  for (const t of renombres) {
    const m = t.match(/^tabla (\S+) → (\S+)$/), c = t.match(/^columna (\S+)\.(\S+) → (\S+)$/), v = t.match(/^valor (\S+)\.(.+) → (.+)$/);
    if (m) quitar.push(`- tabla ${m[1]}`, `+ tabla ${m[2]} `);
    if (c) quitar.push(`- columna ${c[1]}.${c[2]}`, `+ columna ${c[1]}.${c[3]} `);
    if (v) quitar.push(`~ tipo ${v[1]}: - valor '${v[2]}'`, `~ tipo ${v[1]}: + valor '${v[3]}'`);
  }
  return [...renombres, ...cambios.filter(x => !quitar.some(q => q.endsWith(' ') ? x.startsWith(q) : x === q))];
}

/** Un nombre para la migración: «agregar telefono en clientes». */
export function sugerirNombre(cambios) {
  const xs = cambios.map(leer);
  if (!xs.length || !xs[0]) return '';
  // Con varios se nombra lo principal: lo que se crea, y si no, lo primero.
  const que = xs.find(x => x?.verbo === 'crear') || xs[0], otros = xs.length - 1;
  return `${que.verbo} ${que.corta}${otros ? ` y ${otros === 1 ? 'otro cambio' : `${otros} cambios más`}` : ''}`;
}

/** Qué hace sobre todo una migración (la clase la dice el servidor). */
export const HACE = { tabla: 'Crea tablas', altera: 'Cambia tablas', quita: 'Borra tablas o columnas', objeto: 'Crea vistas, funciones o tipos', indice: 'Crea o quita índices', datos: 'Cambia datos', otra: 'Hace otra cosa' };
