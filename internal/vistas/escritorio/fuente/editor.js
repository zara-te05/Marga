// El editor de SQL de la app: CodeMirror con los colores de Marga y una interfaz mínima.
// Después de cambiarlo: npm ci && npm run editor
import { EditorState, Compartment } from '@codemirror/state';
import {
  EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, highlightSpecialChars,
  drawSelection, rectangularSelection, placeholder,
} from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab, toggleComment } from '@codemirror/commands';
import { HighlightStyle, syntaxHighlighting, bracketMatching, indentOnInput, indentUnit } from '@codemirror/language';
import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap } from '@codemirror/autocomplete';
import { search, searchKeymap, highlightSelectionMatches } from '@codemirror/search';
import { sql, PostgreSQL, MySQL, MSSQL } from '@codemirror/lang-sql';
import { tags as t } from '@lezer/highlight';

const dialectos = { postgresql: PostgreSQL, mysql: MySQL, sqlserver: MSSQL };

// Los colores salen de app.css.
const colores = HighlightStyle.define([
  { tag: [t.keyword, t.operatorKeyword, t.modifier], color: 'var(--sql-clave)' },
  { tag: [t.string, t.special(t.string)], color: 'var(--sql-cadena)' },
  { tag: [t.number, t.bool, t.null], color: 'var(--sql-numero)' },
  { tag: t.typeName, color: 'var(--sql-tipo)' },
  { tag: t.comment, color: 'var(--sql-comentario)', fontStyle: 'italic' },
  { tag: [t.punctuation, t.operator, t.bracket], color: 'var(--tenue)' },
]);

const frases = {
  Find: 'Buscar', Replace: 'Reemplazar', next: 'siguiente', previous: 'anterior', all: 'todos',
  'match case': 'mayúsculas', regexp: 'regexp', 'by word': 'palabra', replace: 'reemplazar', 'replace all': 'reemplazar todos',
  close: 'cerrar', 'current match': 'resultado actual', 'on line': 'en la línea', Completions: 'Sugerencias',
};

/**
 * Crea un editor dentro de `padre`. Maneja varios documentos: cada uno conserva su historial de
 * deshacer, su cursor y su desplazamiento al cambiar de pestaña.
 */
export function crearEditor(padre, { alCambiar, alEjecutar, alGuardar, alSeleccionar } = {}) {
  const lenguaje = new Compartment();
  let configuracion = { motor: 'postgresql', tablas: {} };
  const deSQL = () => lenguaje.of(sqlDe(configuracion));
  const sqlDe = (c) => sql({ dialect: dialectos[c.motor] || PostgreSQL, schema: c.tablas, upperCaseKeywords: true });

  const comunes = (soloLectura) => [
    lineNumbers(), highlightActiveLineGutter(), highlightSpecialChars(), history(), drawSelection(), rectangularSelection(),
    indentUnit.of('    '), EditorState.tabSize.of(4), indentOnInput(), bracketMatching(), closeBrackets(),
    autocompletion(), highlightActiveLine(), highlightSelectionMatches(), search({ top: true }),
    EditorState.phrases.of(frases), syntaxHighlighting(colores), deSQL(),
    EditorState.readOnly.of(!!soloLectura),
    soloLectura ? [] : placeholder('Escribe SQL… Ctrl+Enter lo ejecuta'),
    keymap.of([
      { key: 'Mod-Enter', run: () => { alEjecutar?.(); return true; } },
      { key: 'Mod-s', run: () => { alGuardar?.(); return true; }, preventDefault: true },
      { key: 'Mod-/', run: toggleComment },
      ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...completionKeymap, indentWithTab,
    ]),
    EditorView.updateListener.of(u => {
      if (u.docChanged) alCambiar?.(actual, u.state.doc.toString());
      if (u.selectionSet || u.docChanged) alSeleccionar?.(!u.state.selection.main.empty);
    }),
    EditorView.contentAttributes.of({ 'aria-label': 'Editor de SQL' }),
  ];

  const vista = new EditorView({ parent: padre });
  const documentos = new Map(); // id -> { estado, arriba }
  let actual = null;

  const dejar = () => {
    if (actual !== null && documentos.has(actual)) documentos.set(actual, { estado: vista.state, arriba: vista.scrollDOM.scrollTop });
  };

  return {
    /** Muestra el documento; la primera vez, con ese texto. */
    mostrar(id, texto = '', soloLectura = false) {
      dejar();
      if (!documentos.has(id)) documentos.set(id, { estado: EditorState.create({ doc: texto, extensions: comunes(soloLectura) }), arriba: 0 });
      const d = documentos.get(id);
      actual = id;
      vista.setState(d.estado);
      vista.dispatch({ effects: lenguaje.reconfigure(sqlDe(configuracion)) }); // pudo cambiar mientras no se veía
      vista.scrollDOM.scrollTop = d.arriba;
      alSeleccionar?.(!vista.state.selection.main.empty);
    },
    /** Olvida un documento (al cerrar su pestaña). */
    cerrar(id) { documentos.delete(id); if (actual === id) actual = null; },
    texto: () => vista.state.doc.toString(),
    /** Lo seleccionado, o todo. */
    aEjecutar() {
      const s = vista.state.selection.main;
      return s.empty ? { texto: vista.state.doc.toString(), linea: 1 }
        : { texto: vista.state.sliceDoc(s.from, s.to), linea: vista.state.doc.lineAt(s.from).number };
    },
    poner(texto) { vista.dispatch({ changes: { from: 0, to: vista.state.doc.length, insert: texto } }); },
    insertar(texto) { vista.dispatch(vista.state.replaceSelection(texto)); vista.focus(); },
    irALinea(n) {
      const l = vista.state.doc.line(Math.max(1, Math.min(n, vista.state.doc.lines)));
      vista.dispatch({ selection: { anchor: l.from }, scrollIntoView: true });
      vista.focus();
    },
    /** Motor y tablas ({ tabla: [columnas] }) para los colores y el autocompletado. */
    configurar(motor, tablas) {
      configuracion = { motor, tablas };
      if (actual !== null) vista.dispatch({ effects: lenguaje.reconfigure(sqlDe(configuracion)) });
    },
    enfocar() { vista.focus(); },
  };
}

/** Resalta un SQL que no se edita (la vista previa de una migración). */
export function mostrarSQL(padre, motor, texto) {
  padre.replaceChildren();
  return new EditorView({
    parent: padre,
    state: EditorState.create({
      doc: texto,
      extensions: [lineNumbers(), drawSelection(), syntaxHighlighting(colores), sql({ dialect: dialectos[motor] || PostgreSQL }),
        EditorState.readOnly.of(true), EditorView.editable.of(false), EditorView.lineWrapping],
    }),
  });
}
