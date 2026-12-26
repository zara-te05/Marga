/**
 * Piezas que comparten las pantallas donde se revisa SQL (commits y objetos repetibles):
 * el diff, las etiquetas de riesgo y aprobación, y el panel para aprobar o pedir cambios.
 * Requiere marga-common.js y marga-api.js.
 */
window.MargaRevision = (function () {
  const e = (v) => MargaAPI.escapeHTML(v);

  const CONTEXTO = 3; // líneas sin cambios visibles alrededor de cada cambio

  const NIVEL = {
    alto: { txt: 'Riesgo alto', icon: 'error' },
    medio: { txt: 'Riesgo medio', icon: 'warning' },
    bajo: { txt: 'Riesgo bajo', icon: 'info' }
  };

  function chips(c) {
    const partes = [];
    if (c.nivel_riesgo === 'alto' || c.nivel_riesgo === 'medio') {
      partes.push(`<span class="px-2 py-0.5 rounded text-[10px] font-mono border ${c.nivel_riesgo === 'alto' ? 'border-neutral-300 text-white' : 'border-neutral-600 text-neutral-300'} flex items-center gap-1">
        <span class="material-symbols-outlined text-[12px]">${NIVEL[c.nivel_riesgo].icon}</span>${e(NIVEL[c.nivel_riesgo].txt)}</span>`);
    }
    if (c.aprobaciones > 0) {
      partes.push(`<span class="px-2 py-0.5 rounded text-[10px] font-mono border border-neutral-600 text-neutral-200 flex items-center gap-1">
        <span class="material-symbols-outlined text-[12px]">verified</span>${c.aprobaciones} ${c.aprobaciones === 1 ? 'aprobación' : 'aprobaciones'}</span>`);
    }
    if (c.cambios_pedidos > 0) {
      partes.push(`<span class="px-2 py-0.5 rounded text-[10px] font-mono border border-neutral-500 text-white flex items-center gap-1">
        <span class="material-symbols-outlined text-[12px]">rate_review</span>cambios pedidos</span>`);
    }
    return partes.length ? `<div class="flex flex-wrap items-center gap-1.5 mt-2">${partes.join('')}</div>` : '';
  }

  // lineas dibuja un diff (las líneas que devuelve la API).
  function lineas(ls) {
    // Mostrar solo el contexto cercano a los cambios.
    const visible = ls.map(() => false);
    ls.forEach((l, i) => {
      if (l.tipo !== ' ') for (let k = Math.max(0, i - CONTEXTO); k <= Math.min(ls.length - 1, i + CONTEXTO); k++) visible[k] = true;
    });
    // Un hueco de una sola línea no vale la pena ocultarlo.
    visible.forEach((v, i) => {
      if (!v && (i === 0 || visible[i - 1]) && (i === visible.length - 1 || visible[i + 1])) visible[i] = true;
    });
    const parts = [];
    let skipped = false;
    ls.forEach((l, i) => {
      if (!visible[i]) {
        if (!skipped) parts.push('<div class="px-2 py-0.5 text-neutral-600 select-none">⋯</div>');
        skipped = true;
        return;
      }
      skipped = false;
      const txt = `<span class="whitespace-pre">${e(l.texto) || ' '}</span>`;
      if (l.tipo === '+') {
        parts.push(`<div class="flex items-center gap-3 px-2 py-0.5 bg-white/5 text-brand-cyan rounded border border-white/10">
          <span class="w-8 text-right shrink-0 select-none text-[10px] opacity-20">…</span>
          <span class="w-8 text-right shrink-0 select-none text-[10px] font-bold">${l.b}</span>
          <span class="select-none font-bold">+</span>${txt}</div>`);
      } else if (l.tipo === '-') {
        parts.push(`<div class="flex items-center gap-3 px-2 py-0.5 bg-neutral-500/10 text-neutral-400 rounded border border-neutral-500/20">
          <span class="w-8 text-right shrink-0 select-none text-[10px] opacity-50">${l.a}</span>
          <span class="w-8 text-right shrink-0 select-none text-[10px] opacity-20">…</span>
          <span class="select-none font-bold">-</span>${txt}</div>`);
      } else {
        parts.push(`<div class="flex items-center gap-3 px-2 py-0.5 text-neutral-400">
          <span class="w-8 text-right shrink-0 select-none text-[10px] opacity-40">${l.a}</span>
          <span class="w-8 text-right shrink-0 select-none text-[10px] opacity-40">${l.b}</span>
          <span class="select-none">&nbsp;</span>${txt}</div>`);
      }
    });
    return parts.join('');
  }

  // o: { ruta, permiso, sinRevisar, esTuya, aprobado, alCambiar }
  function panel(el, c, o) {
    const riesgo = (c.riesgo || []).length ? `
      <ul class="divide-y divide-marga-border">${c.riesgo.map(h => `
        <li class="px-4 py-3 flex gap-3">
          <span class="material-symbols-outlined text-[18px] ${h.nivel === 'alto' ? 'text-white' : 'text-neutral-400'}">${NIVEL[h.nivel].icon}</span>
          <div class="min-w-0">
            <div class="text-sm ${h.nivel === 'alto' ? 'text-white' : 'text-neutral-200'}">${e(h.mensaje)}</div>
            <div class="text-[11px] text-neutral-500 mt-0.5">${e(h.nivel.toUpperCase())}${h.linea ? ' · línea ' + h.linea : ''}${h.sugerencia ? ' · ' + e(h.sugerencia) : ''}</div>
          </div>
        </li>`).join('')}</ul>`
      : '<div class="px-4 py-4 text-sm text-neutral-400">No se detectó nada que pueda perder datos o bloquear tablas.</div>';

    const yo = MargaAPI.me ? MargaAPI.me.id : null;
    const esAutor = yo !== null && c.autor_id === yo;
    const puedeRevisar = o.permiso === 'escritura' || o.permiso === 'admin';
    const mia = (c.revisiones || []).find(r => r.usuario_id === yo);
    const lista = (c.revisiones || []).length ? `
      <ul class="divide-y divide-marga-border">${c.revisiones.map(r => `
        <li class="px-4 py-3">
          <div class="flex items-center gap-2 text-sm">
            <span class="material-symbols-outlined text-[16px] ${r.estado === 'aprobado' ? 'text-white' : 'text-neutral-400'}">${r.estado === 'aprobado' ? 'verified' : 'rate_review'}</span>
            <span class="text-white">${e(r.usuario)}</span>
            <span class="text-neutral-400">${r.estado === 'aprobado' ? 'aprobó' : 'pidió cambios'}</span>
            <span class="ml-auto text-[11px] text-neutral-500">${e(MargaAPI.timeAgo(r.fecha))}</span>
          </div>
          ${r.comentario ? `<p class="text-sm text-neutral-300 mt-1.5 ml-6 whitespace-pre-line">${e(r.comentario)}</p>` : ''}
        </li>`).join('')}</ul>`
      : `<div class="px-4 py-3 text-sm text-neutral-500">${e(o.sinRevisar)}</div>`;

    let formulario = '';
    if (puedeRevisar) {
      formulario = `
        <div class="px-4 py-3 border-t border-marga-border flex flex-col gap-2">
          <textarea id="rev-comentario" rows="2" maxlength="4000" placeholder="Comentario (obligatorio si pides cambios)"
            class="w-full rounded-md bg-marga-bg border border-marga-border px-3 py-2 text-sm text-white placeholder:text-neutral-500 focus:outline-none focus:border-neutral-500">${mia ? e(mia.comentario) : ''}</textarea>
          <div class="flex items-center gap-2">
            ${esAutor ? '<span class="text-[11px] text-neutral-500">' + e(o.esTuya) + '</span>'
              : `<button type="button" data-estado="aprobado" class="rev-btn h-8 px-3 rounded-md bg-brand-violet hover:bg-neutral-300 text-neutral-950 text-xs font-medium">Aprobar</button>`}
            <button type="button" data-estado="cambios" class="rev-btn shrink-0 whitespace-nowrap h-8 px-3 rounded-md border border-marga-border text-xs text-neutral-200 hover:border-neutral-500">Pedir cambios</button>
            ${mia ? '<button type="button" id="rev-quitar" class="ml-auto text-xs text-neutral-500 hover:text-white">Quitar mi revisión</button>' : ''}
          </div>
        </div>`;
    }

    const tarjeta = (titulo, extra, cuerpo) => `
      <section class="bg-marga-surface rounded-xl border border-marga-border overflow-hidden">
        <div class="flex items-center justify-between px-4 py-2 bg-marga-card border-b border-marga-border text-xs font-mono">
          <span class="text-white font-semibold">${titulo}</span><span class="text-neutral-500">${extra}</span>
        </div>${cuerpo}
      </section>`;

    el.innerHTML =
      tarjeta('Análisis de riesgo', c.nivel_riesgo ? e(NIVEL[c.nivel_riesgo].txt) : 'sin riesgos', riesgo) +
      tarjeta('Revisiones', `${c.aprobaciones} ${c.aprobaciones === 1 ? 'aprobación' : 'aprobaciones'}`, lista + formulario);

    el.querySelectorAll('.rev-btn').forEach(b => b.addEventListener('click', async () => {
      try {
        await MargaAPI.post(o.ruta, {
          estado: b.dataset.estado, comentario: el.querySelector('#rev-comentario').value
        });
        showToast(b.dataset.estado === 'aprobado' ? o.aprobado : 'Cambios solicitados', 'success');
        await o.alCambiar();
      } catch (err) { showToast(err.message, 'error'); }
    }));
    el.querySelector('#rev-quitar')?.addEventListener('click', async () => {
      try {
        await MargaAPI.del(o.ruta);
        await o.alCambiar();
      } catch (err) { showToast(err.message, 'error'); }
    });
  }

  return { NIVEL, chips, lineas, panel };
})();
