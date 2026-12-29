const statuses = {pending: "Aguardando revisão", unstable: "Aguardando cópia", queued: "Na fila", moving: "Importando", error: "Requer revisão", missing: "Origem ausente"};
const $ = id => document.getElementById(id);
let state = {files: {}, options: {}}, selected = new Set(), descriptions = {}, mergedDescription = "", planned = null, loadVersion = 0, planVersion = 0;
let selectionBoxes = [], importMode = "custom", defaultDescriptions = {};
let filesLoaded = false, loadError = null, filesLoading = 0, loadRetryAt = 0, loadRetryDelay = 3000;
const expandedDays = new Set();
let auxiliaryExpanded = false;
const previews = new Map();
let previewQueue = [], previewActive = 0, dayMetadataSummaries = new Map();
let dayProgressFrame = null;
const dialog = $("custom-dialog");
function el(tag, text, cls) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}
function formatSize(bytes) {
 const gb=bytes>=1024**3;return `${new Intl.NumberFormat("pt-BR",{minimumFractionDigits:1,maximumFractionDigits:1}).format(bytes/(gb?1024**3:1024**2))} ${gb?"GB":"MB"}`;
}
function scheduleDayProgress() {
  if (dayProgressFrame !== null) return;
  dayProgressFrame = requestAnimationFrame(() => { dayProgressFrame = null; renderDayMetadata(); });
}
const auxiliary = file => ["unknown", "trash", "proxy"].includes(file.kind);
function hasPreview(file) { return ["photos", "videos"].includes(file.kind); }
function previewKey(file) { return file.previewKey || `${file.id}:${file.modified}`; }
function cameraLabel(file) {return (!file.metadataRead || (!file.dateRead && ["photos","videos"].includes(file.kind))) ? (file.camera ? `${file.camera} · Verificando metadados…` : "Verificando metadados…") : file.camera || "Câmera não identificada";}
function previewFor(file) {
  const key = previewKey(file);
  if (previews.has(key)) {
    const entry = previews.get(key), node = el("div", undefined, "preview");
    entry.nodes.add(node); entry.ids.add(file.id);
    if (file.previewSourceId || !state.files[entry.id] || ["done", "missing"].includes(state.files[entry.id].status)) entry.id = file.id;
    if (entry.settled) node.append(entry.failed ? el("small", "Miniatura indisponível") : entry.image.cloneNode(true));
    else node.append(el("small", "Carregando miniatura…"));
    return node;
  }
  const node = el("div", undefined, "preview");
  if (!hasPreview(file) || !["pending", "error", "queued", "moving"].includes(file.status)) {
    node.append(el("small", "Miniatura indisponível"));
    return node;
  }
  node.append(el("small", "Carregando miniatura…"));
  const entry = {key, id: file.id, nodes: new Set([node]), ids: new Set([file.id]), settled: false, failed: false};
  previews.set(key, entry); previewQueue.push(entry);
  return node;
}
function pumpPreviews() {
  previewQueue.sort((a,b) => Number([...b.ids].some(id => expandedDays.has(state.files[id]?.date))) - Number([...a.ids].some(id => expandedDays.has(state.files[id]?.date))));
  while (previewActive < 6 && previewQueue.length) {
    const entry = previewQueue.shift();
    if (previews.get(entry.key) !== entry) continue;
    previewActive++;
    const image = new Image(); image.alt = "Miniatura do arquivo";
    function finish(ok) {
      image.onload = image.onerror = null;
      if (previews.get(entry.key) === entry) {
        entry.settled = true; entry.failed = !ok;
        entry.image = image;
        for (const node of entry.nodes) node.replaceChildren(ok ? image.cloneNode(true) : el("small", "Miniatura indisponível"));
        scheduleDayProgress();
      }
      previewActive--; pumpPreviews();
    }
    image.onload = () => finish(true); image.onerror = () => finish(false);
    fetch(`/api/preview/${entry.id}?v=${encodeURIComponent(entry.key)}`)
      .then(response => { if (!response.ok) throw Error("Miniatura indisponível"); return response.blob(); })
      .then(blob => {
        if (previews.get(entry.key) !== entry) { finish(false); return; }
        entry.url = URL.createObjectURL(blob); image.src = entry.url;
      }).catch(() => finish(false));
  }
}
function resetPreviews() { for (const entry of previews.values()) if (entry.url) URL.revokeObjectURL(entry.url); previews.clear(); previewQueue = []; }
async function api(path, body) {
  const response = await fetch(`/api/${path}`, body ? {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)} : (path === "files" ? {signal: AbortSignal.timeout(15000)} : {}));
  if (!response.ok) throw Error(await response.text());
  return response.json();
}
function syncPage() {
  const hasFiles = filesLoaded && Object.values(state.files).some(f => f.status !== "done");
  for (const id of ["page-header", "selection-bar", "page-footer"]) $(id).hidden = !hasFiles;
  const notice = $("notice"), hasError = notice.classList.contains("error") && !!notice.textContent;
  notice.hidden = !notice.textContent || (!hasFiles && !hasError);
  $("empty-state").hidden = !filesLoaded || hasFiles || hasError;
}
function report(message, isError = true) {
  const notice = dialog.open ? $("custom-notice") : $("notice");
  notice.textContent = message.message || message;
  notice.classList.toggle("error", isError);
  syncPage();
}
function invalidate() { ++planVersion; planned = null; $("review").hidden = true; $("custom-controls").hidden = false; }
function eligible(file) { return !auxiliary(file) && ["pending", "error"].includes(file.status); }
function chosenFiles() { return Object.values(state.files).filter(f => selected.has(f.id) && eligible(f)); }
function chosenDays() { return [...new Set(chosenFiles().map(f => f.date))].sort(); }
function syncSelection() {
  for (const {box, ids} of selectionBoxes) {
    const count = ids.filter(id => selected.has(id)).length;
    box.checked = ids.length > 0 && count === ids.length;
    box.indeterminate = count > 0 && count < ids.length;
    box.disabled = ids.length === 0;
  }
  $("edit-date").disabled = !dateFiles().length;
  const count = chosenFiles().length;
  $("open-delete").disabled = !count;
  $("selection-count").textContent = count ? `${count} arquivo${count === 1 ? "" : "s"} selecionado${count === 1 ? "" : "s"}` : "Nenhum arquivo selecionado";
}
function selectionBox(files, existing) {
  const box = existing || el("input"); box.type = "checkbox";
  const ids = files.filter(eligible).map(f => f.id);
  selectionBoxes.push({box, ids});
  box.onchange = () => {
    for (const id of ids) { if (box.checked) selected.add(id); else selected.delete(id); }
    invalidate(); syncSelection();
  };
  return box;
}
function options() {
  if (importMode === "default") return {ids: chosenFiles().map(f => f.id), layout: "default", descriptions: defaultDescriptions};
  return {
    ids: chosenFiles().map(f => f.id), descriptions,
    custom: {mergeDays: $("merge-days").checked, exactDays: $("exact-days").checked, separateCameras: $("separate-cameras").checked, description: mergedDescription}
  };
}
async function load(initial = false) {
  const version = ++loadVersion;
  let latest; filesLoading++;
  try { latest = await api("files"); }
  catch (error) { if (version === loadVersion) { loadError = error; loadRetryAt = Date.now() + loadRetryDelay; loadRetryDelay = Math.min(loadRetryDelay * 2, 30000); report(error); } return; }
  finally { filesLoading--; }
  if (version !== loadVersion) return;
  if ((!filesLoaded && $("notice").textContent === "Carregando arquivos…") || (loadError && $("notice").textContent === loadError.message)) {
    $("notice").textContent = "";
    $("notice").classList.remove("error");
  }
  const firstLoad = !filesLoaded;
  loadError = null; loadRetryAt = 0; loadRetryDelay = 3000; filesLoaded = true;
  const previousCleanupError = state.cleanupError;
  state = latest;
  if (state.cleanupError) report(state.cleanupError);
  else if (previousCleanupError && $("notice").textContent === previousCleanupError) { $("notice").textContent = ""; $("notice").classList.remove("error"); }
  selected = new Set([...selected].filter(id => state.files[id] && eligible(state.files[id])));
  if (initial || firstLoad) {
    if (!state.options.custom && state.options.layout === "default") defaultDescriptions = state.options.descriptions || {};
    else descriptions = state.options.descriptions || {};
    // New imports start with the three optional divisions unchecked.
  }
  render(); renderNotifications();
}
function render() {
  const focusedToggle = document.activeElement?.matches(".day-toggle, #auxiliary-toggle") ? document.activeElement.id : null;
  const root = $("files"); root.replaceChildren(); selectionBoxes = [];
  const files = Object.values(state.files).filter(f => f.status !== "done").sort((a, b) => a.date.localeCompare(b.date) || a.path.localeCompare(b.path));
  for (const entry of previews.values()) { entry.nodes.clear(); entry.ids.clear(); }
  const previewKeys = new Set(files.map(previewKey));
  for (const [key,entry] of previews) if (!previewKeys.has(key)) {if(entry.url)URL.revokeObjectURL(entry.url);previews.delete(key);}
  selectionBox(files.filter(f => f.kind !== "unknown"), $("select-all"));
  const days = {};
  for (const file of files) if (!auxiliary(file)) (days[file.date] ??= []).push(file);
  for (const [day, list] of Object.entries(days)) {
    const article = el("article"), head = el("div", undefined, "day"), dayLabel = el("label");
    dayLabel.append(selectionBox(list), el("span", day));
    const heading = el("div", undefined, "day-heading"), toggle = el("button", undefined, "day-toggle");
    const content = el("div", undefined, "day-content"), icon = el("span", undefined, "chevron");
    toggle.type = "button"; toggle.id = `day-toggle-${day}`;
    content.id = `day-content-${day}`;
    icon.setAttribute("aria-hidden", "true"); toggle.append(icon);
    toggle.setAttribute("aria-controls", content.id);
    function syncExpanded() {
      const expanded = expandedDays.has(day);
      content.hidden = !expanded;
      toggle.setAttribute("aria-expanded", String(expanded));
      toggle.setAttribute("aria-label", `${expanded ? "Recolher" : "Expandir"} dia ${day}`);
    }
    toggle.onclick = () => {
      if (expandedDays.has(day)) expandedDays.delete(day); else expandedDays.add(day);
      syncExpanded(); pumpPreviews();
    };
    syncExpanded();
    heading.append(dayLabel, toggle);
    const metadataStatus = el("span", undefined, "day-metadata");
    metadataStatus.dataset.day = day;
    head.append(heading, metadataStatus, el("span", `${list.length} arquivos`, "hint")); article.append(head, content);
    const groups = {};
    for (const file of list) (groups[`${cameraLabel(file)} · ${file.kind}`] ??= []).push(file);
    for (const [name, group] of Object.entries(groups)) {
      const title = el("label", undefined, "group");
      title.append(selectionBox(group), el("strong", `${name} (${group.length})`)); content.append(title);
      const grid = el("div", undefined, "grid");
      for (const file of group) {
        const card = el("div", undefined, "file"), label = el("label");
        label.append(selectionBox([file]), el("span", file.path)); card.append(label);
        if (file.sonyOriginal) card.append(el("small", `Original Sony: ${file.sonyOriginal}`));
        if (file.sonyXML) card.append(el("small", `Metadados Sony: ${file.sonyXML}`));
        card.append(previewFor(file), el("small", `${formatSize(file.size)} · ${statuses[file.status] || file.status}`));
        const remaining = Math.max(0, Math.ceil((new Date(file.firstSeen).getTime() + 30 * 86400000 - Date.now()) / 86400000));
        card.append(el("small", `${remaining} dias até importação padrão · ${file.cameraSource || "sem identificação"}`));
        if (file.conflict) card.append(el("p", "Câmeras divergentes na associação", "error"));
        if(file.status === "pending" && file.error) card.append(el("small",file.error));
        if(file.metadataEdit?.status === "queued" || file.metadataEdit?.status === "writing") card.append(el("small","Alterando data…"));
        if(file.metadataEdit?.status === "error") card.append(el("small",`Falha ao alterar data: ${file.metadataEdit.errors?.[0]?.technical || "Revise e salve novamente."}`));
        if(file.metadataErrors?.length)card.append(el("small",file.metadataRead ? `Metadados indisponíveis: ${file.metadataErrors[0].description}` : "Falha na leitura; nova tentativa de metadados pendente."));
        if (file.error) card.append(el("p", file.error, "error"));
        grid.append(card);
      }
      content.append(grid);
    }
    root.append(article);
  }
  const extras = files.filter(auxiliary).sort((a, b) => a.path.localeCompare(b.path));
  if (extras.length) root.append(auxiliarySection(extras));
  dayMetadataSummaries.clear();
  renderDayMetadata();
  pumpPreviews();
  syncSelection(); syncPage();
  if (focusedToggle) $(focusedToggle)?.focus({preventScroll: true});
}
// Auxiliary files need no review, so they stay in one collapsed list.
function auxiliarySection(files) {
  const section = el("details", undefined, "auxiliary-files"), summary = el("summary", `Arquivos auxiliares (${files.length})`);
  summary.id = "auxiliary-toggle";
  section.open = auxiliaryExpanded;
  section.ontoggle = () => { auxiliaryExpanded = section.open; };
  const list = el("ul");
  for (const file of files) {
    const item = el("li", `${file.path} · ${formatSize(file.size)}`);
    if (file.error) item.append(el("span", ` · ${file.error}`, "error"));
    list.append(item);
  }
  section.append(summary, el("p", "Proxies, miniaturas e outros arquivos do cartão. Não são importados e saem na limpeza ao final de todas as importações.", "hint"), list);
  return section;
}
function metadataComplete(file) {
  return file.metadataRead && (file.dateRead || !["photos", "videos"].includes(file.kind));
}
function renderDayMetadata(days) {
  if (days) dayMetadataSummaries = new Map(days.map(day => [day.date, day]));
  const grouped = new Map();
  for (const file of Object.values(state.files)) {
    if (file.status === "done" || auxiliary(file)) continue;
    if (!grouped.has(file.date)) grouped.set(file.date, []);
    grouped.get(file.date).push(file);
  }
  for (const node of document.querySelectorAll(".day-metadata")) {
    const files = grouped.get(node.dataset.day) || [];
    const summary = dayMetadataSummaries.get(node.dataset.day) || {
      total: files.length,
      done: files.filter(f => metadataComplete(f) || f.status === "missing").length,
      failed: files.filter(f => f.status === "missing" || (metadataComplete(f) && f.metadataErrors?.length)).length
    };
    const images = files.filter(hasPreview);
    const unavailable = file => file.status === "missing";
    const loaded = file => previews.get(previewKey(file));
    const imageDone = images.filter(f => unavailable(f) || loaded(f)?.settled).length;
    const imageFailed = images.filter(f => unavailable(f) || loaded(f)?.failed).length;
    const complete = summary.done >= summary.total && imageDone >= images.length;
    node.replaceChildren(); node.hidden = complete && !summary.failed && !imageFailed;
    if (complete) {
      if (summary.failed) node.append(el("span", `⚠ Metadados: ${summary.failed} falhas`));
      if (imageFailed) node.append(el("span", `⚠ Imagens: ${imageFailed} indisponíveis`));
      continue;
    }
    if (summary.failed) node.append(el("span", `⚠ Metadados: ${summary.failed} falhas`));
    if (imageFailed) node.append(el("span", `⚠ Imagens: ${imageFailed} indisponíveis`));
    for (const [label, done, total] of [["Metadados", summary.done, summary.total], ["Imagens", imageDone, images.length]]) {
      if (done >= total) continue;
      const counter = el("span", undefined, "day-counter");
      if (done < total) {
        const circle = el("span", undefined, "metadata-circle");
        circle.style.setProperty("--progress", `${100 * done / total}%`);
        circle.setAttribute("role", "progressbar"); circle.setAttribute("aria-valuemin", "0");
        circle.setAttribute("aria-valuemax", String(total)); circle.setAttribute("aria-valuenow", String(done));
        circle.setAttribute("aria-label", label);
        counter.append(circle);
      }
      counter.append(el("span", `${label} ${done}/${total}`)); node.append(counter);
    }
  }
}
function renderDescriptions() {
  const root = $("day-descriptions"); root.replaceChildren();
  const days = chosenDays(), merge = importMode === "custom" && $("merge-days").checked;
  const draft = importMode === "default" ? defaultDescriptions : descriptions;
  for (const day of merge ? days.slice(0, 1) : days) {
    const label = el("label", merge ? "Descrição da pasta principal (opcional)" : `Descrição de ${day} (opcional)`, "field");
    const input = el("input"); input.placeholder = "Ex.: trilha guararema";
    input.value = merge ? mergedDescription : draft[day] || "";
    const example = el("small");
    function preview() { example.textContent = `Pasta: ${day}${input.value.trim() ? " " + input.value.trim() : ""}`; }
    input.oninput = () => { if (merge) mergedDescription = input.value; else draft[day] = input.value; preview(); invalidate(); };
    preview(); label.append(input, example); root.append(label);
  }
}
function modalSummary() {
  const files = chosenFiles(), days = chosenDays();
  $("custom-summary").textContent = files.length ? `${files.length} arquivos · ${days.length} dia${days.length === 1 ? "" : "s"} · ${formatSize(files.reduce((sum, f) => sum + f.size, 0))}\n${days.join(", ")}` : "Selecione arquivos ou dias na página para configurar a importação.";
  $("custom-summary").hidden = false;
  const residues = Object.values(state.files).filter(f => f.status !== "done" && auxiliary(f)).length;
  $("custom-summary").textContent += `\nAo terminar todas as importações, a entrada será limpa (${residues} arquivos auxiliares atuais). XMLs Sony serão conferidos antes da exclusão.`;
  $("custom-controls").disabled = !files.length;
  renderDescriptions();
}
function destinationTree(items) {
  const root = new Map();
  const reorganized = new Map();
  for (const item of items) for (const move of item.moves || []) reorganized.set(move.id, move);
  for (const item of [...items, ...[...reorganized.values()].map(move => ({action:"move", destination:move.destination}))]) {
    if (item.action !== "move" || !item.destination) continue;
    let node = root;
    for (const part of item.destination.split("/")) { if (!node.has(part)) node.set(part, new Map()); node = node.get(part); }
  }
  const lines = [];
  function walk(node, prefix) {
    const entries = [...node.entries()].sort(([a], [b]) => a.localeCompare(b));
    entries.forEach(([name, child], index) => {
      const last = index === entries.length - 1;
      lines.push(`${prefix}${last ? "└─ " : "├─ "}${name}${child.size ? "/" : ""}`);
      walk(child, prefix + (last ? "   " : "│  "));
    });
  }
  walk(root, "");
  for (const item of items.filter(p => p.action !== "move")) lines.push(`${item.action === "delete" ? "EXCLUIR" : "PRESERVAR"}: ${item.source}`);
  for (const move of reorganized.values()) lines.push(`REORGANIZAR: ${move.source} → ${move.destination}`);
  for (const item of items) for (const warning of item.warnings || []) lines.push(`AVISO [${warning.code}]: ${warning.technical}`);
  return lines.join("\n");
}
function action(id, fn) { $(id).onclick = () => Promise.resolve().then(fn).catch(report); }
function openImport(mode) {
  importMode = mode;
  invalidate();
  $("custom-title").textContent = mode === "default" ? "Importar default" : "Importar custom";
  $("close-custom").setAttribute("aria-label", `Fechar importação ${mode === "default" ? "default" : "customizada"}`);
  $("custom-notice").textContent = "";
  for (const section of document.querySelectorAll(".custom-only")) section.hidden = mode === "default";
  $("organization-legend").hidden = mode === "default";
  $("back-default").hidden = mode !== "default";
  $("plan").textContent = mode === "default" ? "Avançar" : "Revisar destinos";
  modalSummary();
  dialog.showModal();
}
action("open-default", () => openImport("default"));
action("open-custom", () => openImport("custom"));
action("back-default", () => { invalidate(); $("custom-notice").textContent = ""; document.querySelector("#day-descriptions input")?.focus(); });
action("close-custom", () => dialog.close());
dialog.addEventListener("keydown", event => {
  if (event.key !== "Tab") return;
  const controls = [...dialog.querySelectorAll('button,input,select,textarea,a[href],[tabindex]:not([tabindex="-1"])')]
    .filter(node => !node.matches(":disabled") && node.getClientRects().length > 0);
  const first = controls[0], last = controls.at(-1);
  if (!first) { event.preventDefault(); return; }
  if (event.shiftKey && (document.activeElement === first || !controls.includes(document.activeElement))) {
    event.preventDefault(); last.focus();
  } else if (!event.shiftKey && (document.activeElement === last || !controls.includes(document.activeElement))) {
    event.preventDefault(); first.focus();
  }
});
dialog.addEventListener("close", () => { invalidate(); $(importMode === "default" ? "open-default" : "open-custom").focus(); });
$("merge-days").onchange = () => {
  $("exact-days").disabled = !$("merge-days").checked;
  if (!$("merge-days").checked) $("exact-days").checked = false;
  invalidate(); renderDescriptions();
};
$("exact-days").onchange = invalidate;
$("separate-cameras").onchange = invalidate;
function dateFiles() { return chosenFiles().filter(f => ["photos", "videos"].includes(f.kind)); }
let editorDateChanged = false, editorCameraChanged = false;
$("date-input").oninput = () => { editorDateChanged = true; };
$("camera-input").oninput = () => { editorCameraChanged = true; };
action("edit-date", () => {
 const files = dateFiles(); if (!files.length) return;
 $("date-summary").textContent = `${files.length} arquivos selecionados. Altere a data, a câmera ou ambos; campos não editados serão preservados.`;
 $("date-input").value = files.every(f => f.date === files[0].date) ? files[0].date : "";
 const sameCamera = files.every(f => (f.camera || "") === (files[0].camera || ""));
 $("camera-input").value = sameCamera ? files[0].camera || "" : "";
 $("camera-input").placeholder = sameCamera ? "Câmera não identificada" : "Câmeras diferentes — mantenha para não alterar";
 editorDateChanged = editorCameraChanged = false;
 $("date-error").textContent = ""; $("date-dialog").showModal();
});
action("cancel-date", () => $("date-dialog").close());
action("apply-date", async () => {
 if (!editorDateChanged && !editorCameraChanged) { selected.clear(); syncSelection(); $("date-dialog").close(); return; }
 if (editorDateChanged && (!$("date-input").value || !$("date-input").reportValidity())) { $("date-error").textContent = "Informe uma data válida ou cancele para manter as datas atuais."; return; }
 const body = {ids: dateFiles().map(f => f.id)};
 if (editorDateChanged) body.date = $("date-input").value;
 if (editorCameraChanged) body.camera = $("camera-input").value;
 $("apply-date").disabled = true;
 try { await api("update", body); selected.clear(); invalidate(); syncSelection(); await load(); $("date-dialog").close(); }
 catch (e) { $("date-error").textContent = e.message; }
 finally { $("apply-date").disabled = false; }
});
$("date-dialog").addEventListener("close", () => $("edit-date").focus());
let deletion = null;
action("open-delete", async () => {
 const ids = chosenFiles().map(f => f.id); if (!ids.length) return;
 $("open-delete").disabled = true;
 let review;
 try { review = await api("delete", {ids}); }
 finally { syncSelection(); }
 const items = review.items, main = items.filter(i => !i.auxiliary), extra = items.length - main.length;
 deletion = {ids, expected: Object.fromEntries(items.map(i => [i.id, i.version]))};
 $("delete-summary").textContent = `${main.length} arquivo${main.length === 1 ? "" : "s"}${extra ? ` e ${extra} auxiliar${extra === 1 ? "" : "es"}` : ""} · ${formatSize(items.reduce((sum, i) => sum + i.size, 0))}`;
 $("delete-list").replaceChildren(...items.map(i => el("li", `${i.path}${i.auxiliary ? " (auxiliar)" : ""}`)));
 $("delete-error").textContent = ""; $("confirm-delete").disabled = false;
 $("delete-dialog").showModal();
});
action("cancel-delete", () => $("delete-dialog").close());
action("confirm-delete", async () => {
 if (!deletion) return;
 $("confirm-delete").disabled = true;
 let result;
 // The reviewed list is no longer valid after a refusal: only a new review can confirm.
 try { result = await api("delete", deletion); }
 catch (e) { $("delete-error").textContent = e.message; await load(); return; }
 selected.clear(); invalidate(); syncSelection();
 $("delete-dialog").close();
 await load();
 const count = result.deleted.length, done = `${count} arquivo${count === 1 ? " apagado" : "s apagados"}.`;
 if (result.failed.length) report(`${done} Não foi possível apagar:\n${result.failed.map(f => `${f.path}: ${f.error}`).join("\n")}`);
 else if (!loadError) report(done, false);
});
$("delete-dialog").addEventListener("close", () => { deletion = null; ($("open-delete").disabled ? $("select-all") : $("open-delete")).focus(); });
function renderNotifications(){
 const notices=state.notifications||[], unread=notices.filter(n=>!n.read).length;
 $("unread-count").textContent=unread||"";$("notifications").setAttribute("aria-label",`Notificações, ${unread} não lidas`);
 const root=$("notifications-list");root.replaceChildren();
 if(!notices.length) root.append(el("p","Nenhuma notificação."));
 for(const n of [...notices].reverse()){const item=el("article");item.append(el("strong",n.file),el("p",n.message),el("small",`${new Date(n.created).toLocaleString()} · ${n.read?"Lida":"Não lida"}`));root.append(item);}
}
action("notifications",async()=>{state.notifications=await api("notifications");renderNotifications();$("notifications-dialog").showModal();});
action("close-notifications",()=>$("notifications-dialog").close());
action("read-notifications",async()=>{await api("notifications/read",{});state.notifications=await api("notifications");renderNotifications();});
$("notifications-dialog").addEventListener("close",()=>$("notifications").focus());
action("plan", async () => {
  invalidate(); const version = planVersion, selectedOptions = structuredClone(options());
  if (!selectedOptions.ids.length) throw Error("Selecione arquivos primeiro.");
  $("plan").disabled = true;
  try {
    const items = await api("plan", selectedOptions);
    // Do not offer confirmation if the form changed during the request.
    if (!dialog.open || version !== planVersion || JSON.stringify(options()) !== JSON.stringify(selectedOptions)) return;
    $("destinations").textContent = destinationTree(items);
    $("plan-errors").textContent = items.filter(p => p.error).map(p => `${p.source}: ${p.error}`).join("\n");
    $("confirm").disabled = items.some(p => p.error);
    planned = {...selectedOptions, expected: Object.fromEntries(items.map(p => [p.id, p.action === "delete" ? "DELETE" : p.destination]))};
    for (const item of items) if (item.moves?.length) planned.expected["layout:"+item.group]=item.layoutRevision;
    $("custom-controls").hidden = importMode === "default";
    $("review").hidden = false; $("custom-notice").textContent = "Confira a árvore de destinos antes de confirmar.";
    $("review").scrollIntoView({behavior: "smooth", block: "nearest"});
  } finally { $("plan").disabled = false; }
});
action("confirm", async () => {
  if (!planned) return;
  $("confirm").disabled = true;
  try { await api("import", planned); pollProgress(); selected.clear(); dialog.close(); report("Importação na fila. O andamento aparece nos arquivos.", false); await load(); }
  finally { $("confirm").disabled = false; }
});
action("refresh",()=>{$("refresh-error").textContent="";$("refresh-dialog").showModal();});
action("cancel-refresh",()=>$("refresh-dialog").close());
action("confirm-refresh",async()=>{
 const mode=document.querySelector('input[name="refresh-mode"]:checked').value;
 $("confirm-refresh").disabled=true;invalidate();++loadVersion;
 try{await api("refresh",{mode});if(mode==="all")resetPreviews();await load();$("refresh-dialog").close();}
 catch(error){$("refresh-error").textContent=error.message;}finally{$("confirm-refresh").disabled=false;}
});
$("refresh-dialog").addEventListener("close",()=>$("refresh").focus());
load(true).catch(report);
