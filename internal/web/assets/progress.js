let progressBusy = false, lastProgress = null, progressSource = null, listDirty = false, lastListLoad = 0, failureVersion = -1, failuresBusy = false;
const progressStages = {queued: "Na fila", preparing: "Preparando", copying: "Copiando", metadata: "Atualizando metadados", verifying: "Verificando", finalizing: "Finalizando", recovering: "Recuperando importação"};
function renderProgress(p) {
  if(lastProgress && p.revision!==lastProgress.revision) listDirty=true;
  const meta=p.metadata;
  if(meta){$("metadata-progress").hidden=!meta.active;$("metadata-status").textContent=`Verificando metadados — ${meta.done} de ${meta.total} arquivos${meta.failed?` · ${meta.failed} indisponíveis`:""}`;$("metadata-bar").max=meta.total||1;$("metadata-bar").value=meta.done;}
  lastProgress = p; $("import-progress").hidden = !p.visible;
  if (!p.visible) return;
  const errors = p.failed.count + p.discardFailures;
  $("progress-title").textContent = p.active ? "Importação em andamento" : errors ? "Importação encerrada com falhas" : "Importação concluída";
  $("progress-status").textContent = `${p.done.count} de ${p.total.count} arquivos concluídos${errors ? ` · ${errors} ${errors===1?"falha":"falhas"}` : ""}`;
  $("dismiss-progress").hidden = p.active;
  $("show-failures").hidden=!errors;
  $("progress-volume").textContent=`${formatGB(p.done.bytes)} / ${formatGB(p.total.bytes)}`;
  $("progress-left").textContent=`Faltam ${formatGB(p.total.bytes-p.done.bytes)}${p.failed.bytes?` · ${formatGB(p.failed.bytes)} com falha`:""}`;
  if($("failures-dialog").open && p.failuresRevision!==failureVersion) loadFailures();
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
function formatGB(bytes){return `${new Intl.NumberFormat("pt-BR",{minimumFractionDigits:1,maximumFractionDigits:1}).format(bytes/1024**3)} GB`;}
function connectProgress(){
 if(document.hidden){progressSource?.close();progressSource=null;return;}
 if(progressSource)return;
 progressSource=new EventSource("/api/import-progress/events");
 progressSource.onopen=()=>{if(!filesLoaded || loadError)listDirty=true;};
 progressSource.onmessage=event=>{try{$("progress-connection").hidden=true;renderProgress(JSON.parse(event.data));}catch(error){$("progress-connection").hidden=false;}};
 progressSource.onerror=()=>{$("import-progress").hidden=false;$("progress-connection").hidden=false;$("dismiss-progress").hidden=true;};
}
document.addEventListener("visibilitychange",connectProgress);
async function refreshChangedList(){
 const retry=loadRetryAt && Date.now()>=loadRetryAt;
 if(!document.hidden && !filesLoading && (loadError ? retry : listDirty) && !document.querySelector("dialog[open]") && !document.querySelector("input:focus") && Date.now()-lastListLoad>=2000){listDirty=false;lastListLoad=Date.now();await load();}
}
setInterval(refreshChangedList,2000);
async function loadFailures(){
 if(failuresBusy)return;failuresBusy=true;
 const version=lastProgress?.failuresRevision;
 try{
 const failures=await api("import-progress/failures"),root=$("failures-list"),scroll=$("failures-dialog").scrollTop;root.replaceChildren();
 for(const failure of failures){const article=el("article");article.append(el("strong",failure.path));for(const error of failure.errors){article.append(el("p",`${error.code} · ${error.name}`),el("p",error.description));const details=el("details");details.append(el("summary","Detalhe técnico"),el("pre",error.technical));article.append(details);}root.append(article);}
 if(!failures.length)root.append(el("p","Nenhuma falha registrada."));failureVersion=version;$("failures-dialog").scrollTop=scroll;
 }catch(error){$("failures-list").textContent="Não foi possível carregar os detalhes das falhas.";}finally{failuresBusy=false;}
}
action("show-failures",()=>{$("failures-dialog").showModal();loadFailures();});
action("close-failures",()=>$("failures-dialog").close());
const failuresDialog=$("failures-dialog");let outsideDown=false;
function outside(event){const r=failuresDialog.getBoundingClientRect();return event.clientX<r.left||event.clientX>r.right||event.clientY<r.top||event.clientY>r.bottom;}
failuresDialog.addEventListener("pointerdown",event=>{outsideDown=outside(event);});
failuresDialog.addEventListener("pointerup",event=>{if(outsideDown&&outside(event))failuresDialog.close();outsideDown=false;});
failuresDialog.addEventListener("close",()=>$("show-failures").focus());
connectProgress();
