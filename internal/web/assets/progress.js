let progressBusy = false, lastProgress = null;
const progressStages = {queued: "Na fila", preparing: "Preparando", copying: "Copiando", metadata: "Atualizando metadados", verifying: "Verificando", finalizing: "Finalizando", recovering: "Recuperando importação"};
function renderProgress(p) {
  lastProgress = p; $("import-progress").hidden = !p.visible;
  if (!p.visible) return;
  const errors = p.failed.count + p.discardFailures;
  $("progress-title").textContent = p.active ? "Importação em andamento" : errors ? "Importação encerrada com falhas" : "Importação concluída";
  $("progress-status").textContent = `${p.done.count} de ${p.total.count} arquivos concluídos · ${p.remaining.count} restantes${errors ? ` · ${errors} falhas` : ""}`;
  $("dismiss-progress").hidden = p.active;
  $("progress-total").value = p.total.bytes ? p.done.bytes / p.total.bytes : (!p.active && !errors ? 1 : 0);
  const rows = $("progress-rows"); rows.replaceChildren();
  for (const [label, amount] of [["Total", p.total], ["Concluídos", p.done], ["Restantes", p.remaining], ["Falhas", p.failed]]) {
    const row = el("tr"), head = el("th", label); head.scope = "row";
    row.append(head, el("td", String(amount.count)), el("td", formatSize(amount.bytes))); rows.append(row);
  }
  $("progress-discards").hidden = !p.discards.count;
  $("progress-discards").textContent = `Descartes: ${p.discarded.count} de ${p.discards.count}${p.discardFailures ? ` · ${p.discardFailures} falhas` : ""}`;
  const current = p.current, bar = $("progress-file"); bar.hidden = !p.active || !current.id;
  $("progress-current").textContent = p.active ? (current.id ? `${current.path} · ${progressStages[current.stage] || "Preparando"}${current.total ? ` — ${formatSize(current.bytes)} de ${formatSize(current.total)}` : ""}` : "Na fila") : "";
  if (current.total > 0) { bar.max = current.total; bar.value = current.bytes; } else { bar.removeAttribute("value"); }
}
async function pollProgress() {
  if (progressBusy) return;
  progressBusy = true;
  try {
    const p = await api("import-progress"); $("progress-connection").hidden = true; renderProgress(p);
  } catch (error) {
    $("import-progress").hidden = false; $("progress-connection").hidden = false; $("dismiss-progress").hidden = true;
    if (!lastProgress) $("progress-status").textContent = "Aguardando status da importação…";
  } finally { progressBusy = false; }
}
action("dismiss-progress", async () => { await api("import-progress/dismiss", {}); await pollProgress(); });
pollProgress(); setInterval(pollProgress, 1000);
