/**
 * Objetos repetibles del proyecto (repetibles.html): lo que hay en sql/ de cada rama,
 * qué cambió desde la última versión aprobada y quién lo aprobó.
 */
(function () {
  const API = window.MargaAPI;
  const $ = (id) => document.getElementById(id);
  const e = (v) => API.escapeHTML(v);
  let repo = null;
  let rama = 'main';
  let lista = [];
  let elegido = null; // archivo

  if (!API.online) return;

  document.addEventListener('marga:repo', async (ev) => {
    repo = ev.detail;
    try {
      const ramas = (await API.get(`/repos/${repo.id}/branches`)).map(b => b.nombre);
      const q = new URLSearchParams(location.search);
      if (ramas.includes(q.get('rama'))) rama = q.get('rama');
      const sel = $('r-rama');
      sel.innerHTML = ramas.map(n => `<option value="${e(n)}" ${n === rama ? 'selected' : ''}>${e(n)}</option>`).join('');
      sel.classList.toggle('hidden', ramas.length < 2);
      sel.addEventListener('change', () => { rama = sel.value; cargar(elegido).catch(fallo); });
      await cargar(q.get('archivo'));
    } catch (err) { fallo(err); }
  });

  const fallo = (err) => showToast(err.message, 'error');

  async function cargar(archivo) {
    const pedida = rama;
    const rs = await API.get(`/repos/${repo.id}/repetibles?rama=${encodeURIComponent(pedida)}`);
    if (pedida !== rama) return; // cambió de rama mientras cargaba
    lista = rs;
    $('r-vacio').classList.toggle('hidden', lista.length > 0);
    $('r-contenido').classList.toggle('hidden', !lista.length);
    elegido = lista.some(r => r.archivo === archivo) ? archivo : (lista[0] ? lista[0].archivo : null);
    recordar();
    if (!elegido) return;
    pintarLista();
    await seleccionar(elegido);
  }

  // La URL dice qué se está viendo, para poder compartirla.
  function recordar() {
    const url = new URL(location.href);
    url.searchParams.set('rama', rama);
    if (elegido) url.searchParams.set('archivo', elegido); else url.searchParams.delete('archivo');
    history.replaceState(null, '', url);
  }

  function estado(r) {
    if (r.aprobaciones > 0) return { txt: 'Aprobado', icon: 'verified', fuerte: false };
    if (r.cambios_pedidos > 0) return { txt: 'Cambios pedidos', icon: 'rate_review', fuerte: true };
    return { txt: 'Sin aprobar', icon: 'schedule', fuerte: true };
  }

  function pintarLista() {
    $('r-lista').innerHTML = lista.map(r => {
      const st = estado(r);
      const riesgo = r.nivel_riesgo === 'alto' || r.nivel_riesgo === 'medio' ? MargaRevision.NIVEL[r.nivel_riesgo] : null;
      return `
      <button type="button" data-a="${e(r.archivo)}" class="r-item text-left rounded-lg border border-marga-border bg-marga-surface px-4 py-3 hover:border-neutral-600 transition-colors">
        <div class="font-mono text-sm text-white truncate" title="${e(r.archivo)}">${e(r.archivo)}</div>
        <div class="flex items-center gap-3 mt-2 text-xs ${st.fuerte ? 'text-white' : 'text-neutral-400'}">
          <span class="flex items-center gap-1.5"><span class="material-symbols-outlined text-[15px]">${st.icon}</span>${e(st.txt)}</span>
          ${riesgo ? `<span class="flex items-center gap-1.5 text-neutral-300"><span class="material-symbols-outlined text-[15px]">${riesgo.icon}</span>${e(riesgo.txt)}</span>` : ''}
        </div>
        <div class="text-[11px] text-neutral-500 mt-1">${e(API.timeAgo(r.fecha))}${r.autor ? ' por ' + e(r.autor) : ''}</div>
      </button>`;
    }).join('');
    document.querySelectorAll('.r-item').forEach(b => b.addEventListener('click', () => seleccionar(b.dataset.a).catch(fallo)));
  }

  async function seleccionar(archivo) {
    elegido = archivo;
    document.querySelectorAll('.r-item').forEach(b => {
      const on = b.dataset.a === archivo;
      b.classList.toggle('border-neutral-400', on);
      b.classList.toggle('border-marga-border', !on);
    });
    recordar();
    const fila = lista.find(r => r.archivo === archivo);
    $('r-detalle').innerHTML = '<div class="text-sm text-neutral-500">Cargando…</div>';
    const r = await API.get(`/repos/${repo.id}/repetibles/${fila.id}`);
    if (elegido === archivo && lista.includes(fila)) pintarDetalle(r);
  }

  function pintarDetalle(r) {
    const mas = r.lineas.filter(l => l.tipo === '+').length;
    const menos = r.lineas.filter(l => l.tipo === '-').length;
    const cambios = r.anterior
      ? (mas + menos ? `+${mas} −${menos} desde la última versión aprobada` : 'igual a la última versión aprobada')
      : 'todavía no hay ninguna versión aprobada';

    $('r-detalle').innerHTML = `
      <div>
        <div class="font-mono text-lg text-white break-all">sql/${e(r.archivo)}</div>
        <div class="text-xs text-neutral-500 mt-1">Versión <span class="font-mono">${e(r.checksum.slice(0, 7))}</span> · enviada ${e(API.timeAgo(r.fecha))}${r.autor ? ' por ' + e(r.autor) : ''}</div>
      </div>
      <section class="rounded-xl border border-marga-border bg-marga-surface overflow-hidden">
        <div class="flex items-center justify-between gap-3 px-4 py-2 bg-marga-card border-b border-marga-border text-xs font-mono">
          <div class="flex items-center gap-3">
            <button type="button" data-v="cambios" class="r-vista">Cambios</button>
            <button type="button" data-v="sql" class="r-vista">SQL completo</button>
          </div>
          <span class="text-neutral-500 truncate">${e(cambios)}</span>
        </div>
        <div id="r-codigo" class="p-2 font-mono text-xs overflow-x-auto"></div>
      </section>
      <div id="r-revision" class="grid grid-cols-1 xl:grid-cols-2 gap-4"></div>`;

    const ver = (v) => {
      document.querySelectorAll('.r-vista').forEach(b => {
        const on = b.dataset.v === v;
        b.classList.toggle('text-white', on);
        b.classList.toggle('font-semibold', on);
        b.classList.toggle('text-neutral-500', !on);
      });
      $('r-codigo').innerHTML = v === 'cambios' && mas + menos
        ? MargaRevision.lineas(r.lineas)
        : `<pre class="px-2 py-1 text-neutral-200 whitespace-pre">${e(r.sql)}</pre>`;
    };
    document.querySelectorAll('.r-vista').forEach(b => b.addEventListener('click', () => ver(b.dataset.v)));
    ver(r.anterior && mas + menos ? 'cambios' : 'sql');

    MargaRevision.panel($('r-revision'), r, {
      ruta: `/repos/${repo.id}/repetibles/${r.id}/revisiones`,
      permiso: repo.permiso,
      sinRevisar: 'Nadie ha revisado esta versión todavía.',
      esTuya: 'Tú enviaste esta versión: otra persona debe aprobarla.',
      aprobado: 'Objeto aprobado',
      alCambiar: () => cargar(r.archivo)
    });
  }
})();
