"use strict";
const TOKEN = document.querySelector('meta[name="aicm-token"]').content;
let S = null;            // latest status
let JOBS = [];           // latest jobs
let page = "home";
let lastHash = "";
const ui = { project: localStorage.getItem("proj") || "", model: "", testResults: {}, showAddPath: false, ctxChoice: null, dismissInstall: false };
try { ui.dismissInstall = sessionStorage.getItem("dismissInstall") === "1"; } catch (e) {}

// ---------- helpers ----------
const $ = (s, el = document) => el.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const gb = (n) => (n >= 10 ? n.toFixed(0) : n.toFixed(1)) + " GB";

async function api(path, body) {
  const opt = { headers: { "X-AICM-Token": TOKEN } };
  if (body !== undefined) {
    opt.method = "POST";
    opt.headers["Content-Type"] = "application/json";
    opt.body = JSON.stringify(body);
  }
  const r = await fetch(path, opt);
  if (r.headers.get("X-AICM-Reload")) reloadForNewApp();
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || "Something went wrong");
  return j;
}
// The app restarted (after an update, say): load the page again to get the new version.
function reloadForNewApp() {
  let last = 0;
  try { last = +sessionStorage.getItem("reloadedAt") || 0; } catch {}
  if (Date.now() - last < 8000) return;   // never loop
  try { sessionStorage.setItem("reloadedAt", String(Date.now())); } catch {}
  document.body.insertAdjacentHTML("beforeend", '<div class="restart-veil">Loading the new version…</div>');
  setTimeout(() => location.reload(), 300);
}

async function act(action, extra = {}, okMsg) {
  try {
    const r = await api("/api/action", { action, ...extra });
    if (okMsg) toast(okMsg);
    refreshSoon();
    return r;
  } catch (e) {
    if (/no folder chosen/i.test(e.message)) return null;
    if (action === "launch" || action === "install-opencode" || e.message.length > 140) {
      modal(`<h2>Couldn't do that</h2><pre class="mono" style="white-space:pre-wrap;background:var(--panel-2);padding:10px;border-radius:8px;max-height:260px;overflow:auto">${esc(e.message)}</pre>
        <div class="actions"><button class="btn" id="mDiag">Copy details for help</button><button class="btn primary" data-close>OK</button></div>`, () => { $("#mDiag").onclick = copyDiagnostics; });
    } else toast(e.message, true);
    return null;
  }
}

function toast(msg, isErr) {
  const t = document.createElement("div");
  t.className = "toast" + (isErr ? " error" : "");
  t.textContent = msg;
  $("#toasts").appendChild(t);
  setTimeout(() => t.remove(), isErr ? 7000 : 3500);
}

function modal(html, onMount) {
  $("#modalBox").classList.remove("wide", "wide-ish");
  $("#modalBox").innerHTML = html;
  $("#modal").hidden = false;
  const close = () => ($("#modal").hidden = true);
  $("#modalBox").querySelectorAll("[data-close]").forEach((b) => (b.onclick = close));
  onMount && onMount(close);
  const first = $("#modalBox input");
  first && first.focus();
}

function confirmBox(title, text, okLabel, danger) {
  return new Promise((res) => {
    modal(`<h2>${esc(title)}</h2><p>${esc(text)}</p>
      <div class="actions"><button class="btn" data-close>Cancel</button>
      <button class="btn ${danger ? "danger" : "primary"}" id="mOk">${esc(okLabel)}</button></div>`, (close) => {
      $("#mOk").onclick = () => { close(); res(true); };
      $("#modalBox").querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => res(false)));
    });
  });
}

function promptBox(title, text, placeholder, okLabel, value) {
  return new Promise((res) => {
    modal(`<h2>${esc(title)}</h2><p>${esc(text)}</p>
      <input type="text" id="mIn" placeholder="${esc(placeholder)}" value="${esc(value || "")}" style="width:100%">
      <div class="actions"><button class="btn" data-close>Cancel</button>
      <button class="btn primary" id="mOk">${esc(okLabel)}</button></div>`, (close) => {
      const go = () => { const v = $("#mIn").value.trim(); if (!v) return; close(); res(v); };
      $("#mOk").onclick = go;
      $("#mIn").onkeydown = (e) => { if (e.key === "Enter") go(); };
      $("#modalBox").querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => res(null)));
    });
  });
}

function jobFor(kind, key) { return JOBS.find((j) => j.kind === kind && (key === undefined || j.key === key) && j.status === "running"); }

function bar(p) {
  const indet = p < 0 || p === undefined;
  return `<div class="bar ${indet ? "indet" : ""}"><i style="width:${indet ? 35 : Math.round(p * 100)}%"></i></div>`;
}

const ctxLabel = (n) => (n ? Math.round(n / 1024) + "k" : "default");
const colors = ["#5560e0", "#14a89a", "#d9622b", "#9b4fd5", "#2b8ad9", "#c23d74", "#3c9d4a", "#b8860b"];
const projColor = (s) => colors[[...s].reduce((a, c) => a + c.charCodeAt(0), 0) % colors.length];

// ---------- navigation ----------
document.querySelectorAll(".nav").forEach((b) => (b.onclick = () => go(b.dataset.page)));
function go(p) {
  page = p;
  document.querySelectorAll(".nav").forEach((b) => b.classList.toggle("active", b.dataset.page === p));
  document.querySelectorAll(".page").forEach((s) => (s.hidden = s.id !== "page-" + p));
  $("#main").classList.toggle("chatmode", p === "chat" || p === "code");
  if (p === "chat") return renderChat($("#page-chat"));
  if (p === "code") return renderCode($("#page-code"));
  render(true);
  $("#main").scrollTop = 0;
}

// ---------- polling ----------
let refreshTimer = null;
async function refresh() {
  clearTimeout(refreshTimer);
  try {
    S = await api("/api/status");
    if (window.__appVersion && S.app && S.app.version !== window.__appVersion) return reloadForNewApp();
    if (S.app) window.__appVersion = S.app.version;
    if (S.notice && S.notice.kind === "risky" && !ui.noticeShown) {
      ui.noticeShown = true;
      api("/api/action", { action: "clear-pending", notice: true }).catch(() => {});
      confirmRiskyFolder(S.notice.reason, S.notice.path).then(() => (ui.noticeShown = false));
    }
    if (S.pendingPage === "settings" && !S.pendingOpen) {
      api("/api/action", { action: "clear-pending" }).catch(() => {});
      go("settings");
    }
    if (S.pendingOpen) {
      ui.project = S.pendingOpen; localStorage.setItem("proj", ui.project);
      api("/api/action", { action: "clear-pending" }).catch(() => {});
      if (S.pendingPage === "code") { code.project = S.pendingOpen; go("code"); }
      else {
        if (page !== "home") go("home");
        if (S.ready) toast("Project added. Press Start coding when you're ready.");
      }
    }
    render(false);
  } catch (e) {
    $("#enginePill .txt").textContent = "App not responding";
  }
  refreshTimer = setTimeout(refresh, 4000);
}
function refreshSoon() { clearTimeout(refreshTimer); refreshTimer = setTimeout(refresh, 250); }

let jobsTimer = null;
let prevRunning = 0;
async function pollJobs() {
  clearTimeout(jobsTimer);
  try {
    JOBS = await api("/api/jobs");
    for (const j of JOBS) if (j.kind === "test" && j.result) ui.testResults[j.key] = j.result;
    renderJobs();
    const running = JOBS.filter((j) => j.status === "running").length;
    if (running !== prevRunning) { prevRunning = running; refreshSoon(); }
    if (page === "models" || page === "home") patchProgress();
  } catch (e) {}
  jobsTimer = setTimeout(pollJobs, JOBS.some((j) => j.status === "running") ? 800 : 2500);
}
setInterval(() => api("/api/ping").catch(() => {}), 5000);
api("/api/ping").catch(() => {});

const dismissedJobs = new Set();
function renderJobs() {
  const shown = JOBS.filter((j) => !dismissedJobs.has(j.id) && (j.status === "running" || j.status === "error"));
  $("#jobs").innerHTML = shown.slice(0, 4).map((j) => `
    <div class="job ${j.status}">
      <div class="job-title">${j.status === "running" ? '<span class="spin"></span>' : "⚠"} ${esc(j.title)}
        <span class="spacer"></span>
        ${j.status === "running" && (j.kind === "pull" || j.kind === "ollama-install" || j.kind === "test" || j.kind === "fix-all") ? `<button class="btn ghost sm" data-cancel="${j.id}">Cancel</button>` : ""}
        ${j.status === "error" ? `<button class="btn ghost sm" data-dismiss="${j.id}">✕</button>` : ""}
      </div>
      <div class="job-detail" style="white-space:pre-wrap">${esc(j.status === "error" ? j.error : j.detail || "Working…")}</div>
      ${j.status === "error" ? `<div class="row" style="gap:6px">${retryFor(j) ? `<button class="btn primary sm" data-retry="${j.id}">Retry</button>` : ""}<button class="btn sm" data-copydiag>Copy details for help</button></div>` : ""}
      ${j.status === "running" ? bar(j.progress) : ""}
    </div>`).join("");
  $("#jobs").querySelectorAll("[data-cancel]").forEach((b) => (b.onclick = () => act("cancel-job", { id: b.dataset.cancel })));
  $("#jobs").querySelectorAll("[data-retry]").forEach((b) => (b.onclick = () => {
    const j = JOBS.find((x) => x.id === b.dataset.retry);
    dismissedJobs.add(j.id); renderJobs();
    const r = retryFor(j); act(r[0], r[1] || {});
  }));
  $("#jobs").querySelectorAll("[data-copydiag]").forEach((b) => (b.onclick = copyDiagnostics));
  $("#jobs").querySelectorAll("[data-dismiss]").forEach((b) => (b.onclick = () => { dismissedJobs.add(b.dataset.dismiss); renderJobs(); }));
}

function retryFor(j) {
  return { pull: ["pull", { model: j.key }], "ollama-install": ["update-ollama"], "ollama-start": ["start-ollama"], test: ["test-model", { model: j.key }], "fix-all": ["fix-all"], context: ["set-context-rec"] }[j.kind];
}

async function copyDiagnostics() {
  const r = await act("diagnostics");
  if (!r) return;
  try { await navigator.clipboard.writeText(r.text); toast("Copied. Paste it into your message when asking for help."); }
  catch (e) { modal(`<h2>Details</h2><p>Select all and copy this:</p><textarea style="width:100%;height:260px" readonly>${esc(r.text)}</textarea><div class="actions"><button class="btn" data-close>Close</button></div>`); }
}

// update inline progress bars without a full re-render
function patchProgress() {
  document.querySelectorAll("[data-pull]").forEach((el) => {
    const j = jobFor("pull", el.dataset.pull);
    if (j) el.innerHTML = `<div class="small muted" style="margin-bottom:6px">${esc(j.detail || "Starting…")}</div>${bar(j.progress)}`;
  });
  const fx = $("#fixProgress");
  if (fx) {
    const j = jobFor("fix-all");
    if (j) fx.innerHTML = `<div class="small muted" style="margin:10px 0 6px">${esc(j.detail || "Working…")}</div>${bar(j.progress)}`;
  }
}

// ---------- render ----------
function render(force) {
  if (!S) return;
  renderChrome();
  if (page === "chat") return updateChatModels();
  if (page === "code") return updateCodeTop();
  if ((page === "storage" || page === "bench") && !force) return;
  const h = JSON.stringify([S, page, ui.testResults, ui.showAddPath, ui.ctxChoice, JOBS.filter((j) => j.status === "running").map((j) => j.kind + j.key)]);
  const el = $("#page-" + page);
  // Don't clobber what the user is typing.
  if (!force && (h === lastHash || el.contains(document.activeElement) && /INPUT|SELECT/.test(document.activeElement.tagName))) return;
  lastHash = h;
  ({ bench: renderBench, storage: renderStorage, chat: renderChat, home: renderHome, projects: renderProjects, models: renderModels, health: renderHealth, settings: renderSettings, activity: renderActivity })[page](el);
  patchProgress();
}

function renderChrome() {
  const o = S.ollama;
  let cls = "bad", txt = "AI engine not installed";
  if (o.running) { cls = "ok"; txt = "AI engine running"; }
  else if (o.installed) { cls = "warn"; txt = "AI engine stopped"; }
  $("#enginePill").innerHTML = `<span class="dot ${cls}"></span><span class="txt">${txt}</span>`;
  $("#healthDot").hidden = !S.health.some((c) => c.level === "bad" || c.level === "warn");
  const net = S.netActivity || [];
  const offJob = jobFor("offline");
  $("#netBox").innerHTML = `<div class="offline-toggle ${S.offline ? "on" : ""}" id="offToggle" title="Offline mode stops all downloads, update checks and cloud features">
      <label class="switch" style="transform:scale(.8);margin:-4px"><input type="checkbox" ${S.offline ? "checked" : ""} ${offJob ? "disabled" : ""}><span></span></label>${S.offline ? "Offline mode" : "Online"}</div>
    <div class="net-line">${S.offline ? "No internet use" : net.length ? "⬇ " + esc(net.join(", ")) : "Network idle"}</div>`;
  $("#offToggle input").onchange = (e) => setOffline(e.target.checked);
}

function modelOptions(selected, includeDefault) {
  const opts = S.models.map((m) => `<option value="${esc(m.name)}" ${m.name === selected ? "selected" : ""}>${esc(m.title)}${m.name === S.config.defaultModel ? " (default)" : ""}</option>`);
  if (includeDefault) opts.unshift(`<option value="" ${!selected ? "selected" : ""}>Use the default model</option>`);
  return opts.join("");
}

async function setOffline(on) {
  if (on && (S.netActivity || []).length && !(await confirmBox("Stop downloads?", "Turning on offline mode cancels downloads in progress.", "Go offline"))) return render(true);
  if (on) for (const j of JOBS) if (j.status === "running" && (j.kind === "pull" || j.kind === "ollama-install")) await act("cancel-job", { id: j.id });
  await act("set-offline", { on }, on ? "Offline mode on. Nothing will use the internet." : "Offline mode off");
}

async function updateApp() {
  if (!(await confirmBox(`Update to version ${S.update.latest}?`, "The app downloads the new version from GitHub, checks it, and restarts. Your projects, chats and settings stay. If the assistant is working, it will be stopped.", "Update now"))) return;
  await act("update-install");
  toast("Updating… the app will restart by itself.");
  refresh();
}

// ----- Home -----
function renderHome(el) {
  const c = S.config;
  let html = "";
  if (S.app.os === "windows" && !S.app.installed && !ui.dismissInstall) {
    html += `<div class="banner"><div class="banner-icon">📌</div>
      <div class="spacer"><b>Keep this app on your PC</b><div class="small muted">Adds Desktop and Start menu shortcuts so it's always one click away.</div></div>
      <button class="btn primary" id="installSelf">Install</button><button class="btn ghost" id="noInstall">Not now</button></div>`;
  }

  if (S.update && S.update.available && S.update.supported && !ui.dismissUpdate) {
    const uj = jobFor("app-update");
    html += `<div class="banner"><div class="banner-icon">⬆</div>
      <div class="spacer"><b>Version ${esc(S.update.latest)} is available</b><div class="small muted">${uj ? esc(uj.detail || "Updating…") : `You have ${esc(S.app.version)}. Takes a few seconds; the app restarts and everything else stays.`}</div></div>
      ${S.update.notes ? `<button class="btn ghost" id="updNotes">What's new</button>` : ""}<button class="btn primary" id="updHome" ${uj ? "disabled" : ""}>${uj ? "Updating…" : "Update now"}</button>${uj ? "" : `<button class="btn ghost" id="updLater">Later</button>`}</div>`;
  }
  const ctxOk = (c.contextLength || +S.ollama.contextEnv || 0) >= 32768;
  if (!S.ready || (!ctxOk && !c.firstRunDone)) {
    html += renderSetup();
  } else {
    if (!c.firstRunDone) api("/api/action", { action: "settings", firstRunDone: true }).catch(() => {});
    if (ui.project && !c.projects.some((p) => p.id === ui.project)) ui.project = "";
    if (!ui.project && c.projects.length) ui.project = c.projects[0].id;
    const proj = c.projects.find((p) => p.id === ui.project);
    const model = ui.model || (proj && proj.model) || c.defaultModel;
    html += `<div class="hero">
      <h1>Ready when you are</h1>
      <p>Pick a project and start. The assistant reads, writes and runs the code in that folder, all on this computer, and asks before changing anything. Just want to ask questions? Use <button class="link" data-go="chat" style="color:#fff;text-decoration:underline">Chat</button>.</p>
      <div class="controls">
        <label>Project
          <select id="heroProj">
            ${c.projects.map((p) => `<option value="${esc(p.id)}" ${p.id === ui.project ? "selected" : ""}>${esc(p.name)}</option>`).join("")}
            <option value="" ${!ui.project ? "selected" : ""}>Scratch folder (no project)</option>
            <option value="__new">＋ New project…</option>
            <option value="__add">＋ Add an existing folder…</option>
          </select></label>
        <label>Model<select id="heroModel">${modelOptions(model)}</select></label>
        <label>Assistant<div class="seg" id="heroMode">
          <button data-mode="builtin" class="${c.launchMode === "builtin" ? "on" : ""}" title="Works right here in this app, even offline">Built-in</button>
          <button data-mode="window" class="${c.launchMode === "window" ? "on" : ""}" title="OpenCode's own window (needs internet)">OpenCode</button>
          <button data-mode="terminal" class="${c.launchMode === "terminal" ? "on" : ""}" title="OpenCode in a terminal">Terminal</button></div></label>
        <button class="btn big" id="startBtn">▶&nbsp; Start coding</button>
      </div>
    </div>`;
    const loaded = S.models.filter((m) => m.loaded);
    html += `<div class="stats">
      <div class="stat"><div class="k">AI engine</div><div class="v">Running · v${esc(S.ollama.version)}</div></div>
      <div class="stat"><div class="k">In memory now</div><div class="v">${loaded.length ? esc(loaded.map((m) => m.title).join(", ")) : "Nothing loaded"}</div></div>
      <div class="stat"><div class="k">Working memory</div><div class="v">${ctxLabel(c.contextLength || +S.ollama.contextEnv)} tokens</div></div>
      <div class="stat"><div class="k">Your computer</div><div class="v">${S.system.gpu && S.system.vramGB >= 2 ? esc(S.system.gpu) : gb(S.system.ramGB) + " memory"}</div></div>
    </div>`;
    const warn = S.health.filter((h) => h.level === "bad" || h.level === "warn");
    if (warn.length) {
      html += `<div class="banner warn" style="margin-top:16px"><div class="banner-icon">💡</div><div class="spacer"><b>${esc(warn[0].title)}</b><div class="small muted">${esc(warn[0].text)}</div></div>
        ${warn[0].fix ? `<button class="btn" data-fix="${esc(warn[0].fix)}">${esc(warn[0].fixLabel)}</button>` : ""}</div>`;
    }
    html += `<div class="section"><div class="row"><h2>Recent projects</h2><span class="spacer"></span><button class="link" data-go="projects">All projects →</button></div>`;
    html += c.projects.length ? `<div class="grid three">${c.projects.slice(0, 6).map(projectCard).join("")}</div>`
      : `<div class="card empty"><div class="big-emoji">📁</div>No projects yet. A project is just a folder where the assistant keeps your code.<div style="margin-top:12px" class="row" style="justify-content:center"><button class="btn primary" id="emptyNew">New project</button> <button class="btn" id="emptyAdd">Add existing folder</button></div></div>`;
    html += `</div>`;
    html += `<div class="section glossary card" style="box-shadow:none;background:var(--panel-2)">
      <b>How it works:</b> the <b>AI engine</b> (Ollama) runs AI models on your computer. A <b>model</b> is the AI "brain" you download once.
      The <b>coding assistant</b> (OpenCode) talks to the model and reads and writes files in your project folder. This app sets all three up and keeps them working.</div>`;
  }
  el.innerHTML = html;
  wireCommon(el);
  const ip = $("#installSelf", el);
  if (ip) ip.onclick = async () => {
    const r = await act("install-self");
    if (r) toast(S.app.installed ? "Shortcuts added" : "Installed. Reopening from your Programs folder…");
  };
  const ni = $("#noInstall", el);
  const uh = $("#updHome", el); if (uh) uh.onclick = () => updateApp();
  const ul = $("#updLater", el); if (ul) ul.onclick = () => { ui.dismissUpdate = true; render(true); };
  const unn = $("#updNotes", el); if (unn) unn.onclick = () => modal(`<h2>What's new in ${esc(S.update.latest)}</h2><div class="bubble" style="max-height:60vh;overflow:auto">${md(S.update.notes)}</div><div class="actions"><button class="btn" data-close>Close</button><button class="btn primary" id="updM">Update now</button></div>`, (close) => { $("#updM").onclick = () => { close(); updateApp(); }; });
  if (ni) ni.onclick = () => { ui.dismissInstall = true; try { sessionStorage.setItem("dismissInstall", "1"); } catch (e) {} render(true); };
  const hp = $("#heroProj", el);
  if (hp) hp.onchange = async () => {
    if (hp.value === "__new") return newProjectFlow();
    if (hp.value === "__add") return addProjectFlow();
    ui.project = hp.value; ui.model = "";
    localStorage.setItem("proj", ui.project);
    render(true);
  };
  const hm = $("#heroModel", el);
  if (hm) hm.onchange = () => (ui.model = hm.value);
  el.querySelectorAll("#heroMode [data-mode]").forEach((b) => (b.onclick = () => act("settings", { launchMode: b.dataset.mode })));
  const sb = $("#startBtn", el);
  if (sb) sb.onclick = async () => {
    sb.disabled = true; sb.innerHTML = '<span class="spin"></span>&nbsp; Starting…';
    await startCoding(ui.project, $("#heroModel").value);
    setTimeout(() => { sb.disabled = false; sb.innerHTML = "▶&nbsp; Start coding"; }, 2500);
  };
  const en = $("#emptyNew", el); if (en) en.onclick = newProjectFlow;
  const ea = $("#emptyAdd", el); if (ea) ea.onclick = addProjectFlow;
}

function renderSetup() {
  const o = S.ollama;
  const fixing = jobFor("fix-all");
  const engineOk = o.running && o.launchSupported;
  const modelOk = S.models.length > 0 && S.models.some((m) => m.name === S.config.defaultModel);
  const ctxOk = (S.config.contextLength || +o.contextEnv || 0) >= 32768;
  const rec = S.recommended;
  const step = (n, done, title, text, btn) => `<div class="step ${done ? "done" : ""}">
    <div class="step-num">${done ? "✓" : n}</div>
    <div class="step-body"><div class="step-title">${title}</div><div class="step-text">${text}</div></div>${done ? "" : btn || ""}</div>`;
  const pull = jobFor("pull");
  return `<h1>Let's get you set up</h1>
    <p class="lead">Three things need to be in place before your AI coding assistant can run. You don't need to understand any of them. Press the button and this app does it all.</p>
    <div class="card">
      <div class="row wrap"><button class="btn primary big" id="fixAll" ${fixing ? "disabled" : ""}>${fixing ? '<span class="spin"></span>&nbsp; Setting up…' : "✨ Set everything up for me"}</button>
      <span class="muted small" style="max-width:420px">${S.models.length ? "Takes about a minute." : `Downloads about ${Math.round(rec.sizeGB + (o.installed ? 0 : 1))} GB in total. You can keep using your computer while it works.`}</span></div>
      <div id="fixProgress"></div>
      <div class="steps">
        ${step(1, engineOk, "Install the AI engine", !o.installed ? "Ollama, the free program that runs AI on your PC." : !o.running ? "Installed but not running." : !o.launchSupported ? "Needs an update to run the coding assistant." : "Ollama is running.",
          `<button class="btn" data-fix="${!o.installed ? "install-ollama" : !o.running ? "start-ollama" : "update-ollama"}" ${fixing ? "disabled" : ""}>${!o.installed ? "Install" : !o.running ? "Start" : "Update"}</button>`)}
        ${step(2, modelOk, "Download an AI model", S.models.length && !modelOk ? "Pick which model to use by default." :
          `We picked <b>${esc(rec.title)}</b> for your computer (${gb(rec.sizeGB)}). ${esc(rec.fitText)}${pull ? "" : ` <button class="link" data-go="models">See other options</button>`}`,
          S.models.length ? `<button class="btn" data-fix="pick-default" ${!o.running ? "disabled" : ""}>Use ${esc(S.models[0].title)}</button>` :
          `<button class="btn" data-fix="pull-recommended" ${!o.running || pull ? "disabled" : ""}>${pull ? "Downloading…" : "Download"}</button>`)}
        ${step(3, ctxOk, "Give the assistant enough working memory", `So it can keep your whole task in mind. We'll set ${ctxLabel(S.recContext)} tokens for your computer.`,
          `<button class="btn" data-fix="set-context-rec" ${fixing ? "disabled" : ""}>Set it</button>`)}
      </div>
      <div class="small faint" style="margin-top:6px">The coding assistant itself (OpenCode) installs automatically the first time you start coding.</div>
    </div>`;
}

function projectCard(p) {
  return `<div class="card proj" data-dropproj="${esc(p.id)}">
    <div class="proj-top"><div class="proj-icon" style="background:${projColor(p.name)}">${esc((p.name[0] || "?").toUpperCase())}</div>
      <div style="min-width:0;flex:1"><div class="proj-name" title="${esc(p.name)}">${esc(p.name)}</div><div class="proj-path" title="${esc(p.path)}">&lrm;${esc(p.path)}</div></div></div>
    <div class="proj-actions">
      <button class="btn primary sm" data-launch="${esc(p.id)}" ${S.ready ? "" : "disabled"}>▶ Start coding</button>
      <button class="btn sm" data-open="${esc(p.id)}">Open folder</button>
      ${S.hasVSCode ? `<button class="btn sm" data-code="${esc(p.id)}">VS Code</button>` : ""}
    </div></div>`;
}

function wireCommon(el) {
  el.querySelectorAll("[data-fix]").forEach((b) => (b.onclick = () => act(b.dataset.fix)));
  el.querySelectorAll("[data-go]").forEach((b) => (b.onclick = () => go(b.dataset.go)));
  el.querySelectorAll("[data-launch]").forEach((b) => (b.onclick = () => startCoding(b.dataset.launch)));
  el.querySelectorAll("[data-open]").forEach((b) => (b.onclick = () => act("open-folder", { id: b.dataset.open })));
  el.querySelectorAll("[data-code]").forEach((b) => (b.onclick = () => act("open-vscode", { id: b.dataset.code })));
  const fa = $("#fixAll", el);
  if (fa) fa.onclick = () => act("fix-all");
}

async function startCoding(projectId, model) {
  if (S.config.launchMode === "builtin") {
    if (!projectId) return toast("Pick a project first. The assistant works inside a project folder.", true);
    code.project = projectId; if (model) code.model = model;
    return go("code");
  }
  if (S.config.launchMode === "window" && S.agent.installed) toast("Starting OpenCode… the window opens in a few seconds");
  const r = await act("launch", { projectId, model: model || "" });
  if (r && r.needsOpenCode) {
    modal(`<h2>One-time setup for the coding assistant</h2>
      <p>OpenCode, the part that works on your project files, isn't installed yet. We'll open a small window that installs and connects it. If it asks to install OpenCode, press <b>Y</b> or <b>Enter</b>.</p>
      <p>When it's done, close that window and press Start coding again. Or use the Terminal option, which installs it on the way.</p>
      <div class="actions"><button class="btn" data-close>Not now</button><button class="btn" id="mTerm">Use Terminal</button><button class="btn primary" id="mInst">Install OpenCode</button></div>`, (close) => {
      $("#mInst").onclick = () => { close(); act("install-opencode", { model: model || "" }, "Installer opened"); };
      $("#mTerm").onclick = () => { close(); act("launch", { projectId, model: model || "", mode: "terminal" }, "Opening the terminal…"); };
    });
  } else if (r && r.fellBack) {
    modal(`<h2>Opened in the terminal instead</h2>
      <p>The chat-style OpenCode window couldn't start, so your project opened in the terminal version (it works the same way, just in text). Here's what went wrong:</p>
      <pre class="mono" style="white-space:pre-wrap;background:var(--panel-2);padding:10px;border-radius:8px;max-height:200px;overflow:auto">${esc(r.fellBack)}</pre>
      <div class="actions"><button class="btn" id="mDiag">Copy details for help</button><button class="btn" id="mTermDefault">Always use Terminal</button><button class="btn primary" data-close>OK</button></div>`, (close) => {
      $("#mDiag").onclick = copyDiagnostics;
      $("#mTermDefault").onclick = () => { close(); act("settings", { launchMode: "terminal" }, "Start coding will now use the terminal"); };
    });
  } else if (r && S.config.launchMode === "terminal") toast("Your coding assistant is opening in a new window");
}

async function newProjectFlow() {
  const name = await promptBox("New project", `Name your project. We'll make a folder for it in ${S.config.projectsRoot}.`, "e.g. My website", "Create");
  if (!name) return render(true);
  const p = await act("new-project", { name }, "Project created");
  if (p && p.id) { ui.project = p.id; localStorage.setItem("proj", p.id); }
  render(true);
}

async function confirmRiskyFolder(reason, path) {
  const ok = await confirmBox("Use this whole folder?", `${reason}\n\nFolder: ${path}`, "Use it anyway", true);
  if (!ok) return null;
  const p = await act("add-project", { path, confirmRisky: true });
  if (p && p.id) { ui.project = p.id; localStorage.setItem("proj", p.id); toast("Added " + p.name); render(true); }
  return p;
}

async function addProjectChecked(params) {
  const r = await act("add-project", params);
  if (r && r.riskyFolder) return confirmRiskyFolder(r.riskyFolder, r.path);
  return r;
}

async function addProjectFlow() {
  toast("Choose your project folder in the window that opens");
  const p = await addProjectChecked({});
  if (p && p.id) { ui.project = p.id; localStorage.setItem("proj", p.id); toast("Added " + p.name); }
  else if (S.app.os !== "windows") { ui.showAddPath = true; go("projects"); }
  render(true);
}

// ----- Projects -----
function renderProjects(el) {
  const c = S.config;
  let html = `<div class="row"><div><h1>Projects</h1><p class="lead">Each project is a folder. The coding assistant only works inside the folder you start it in.</p></div></div>
    <div class="row wrap" style="margin-bottom:16px">
      <button class="btn primary" id="pNew">＋ New project</button>
      <button class="btn" id="pAdd">Add existing folder</button>
      <button class="link" id="pType">or paste a folder path</button>
    </div>
    <p class="small muted" style="margin-top:-6px">Tips: right-click a folder in File Explorer and choose <b>Code with local AI</b>, or drag a folder onto the app's desktop icon. Drag files onto a project below to copy them into it.</p>`;
  if (ui.showAddPath) {
    html += `<div class="card row" style="margin-bottom:16px"><input type="text" id="pPath" placeholder="C:\\Users\\you\\Documents\\my-project" style="flex:1"><button class="btn primary" id="pPathAdd">Add</button></div>`;
  }
  if (!c.projects.length) {
    html += `<div class="card empty"><div class="big-emoji">📁</div>No projects yet.</div>`;
  } else {
    html += c.projects.map((p) => `<div class="card" data-dropproj="${esc(p.id)}">
      <div class="proj-top"><div class="proj-icon" style="background:${projColor(p.name)}">${esc((p.name[0] || "?").toUpperCase())}</div>
        <div style="min-width:0;flex:1"><div class="proj-name">${esc(p.name)}</div><div class="small muted" style="word-break:break-all">${esc(p.path)}</div></div>
        <div class="row" style="flex:none">
          <select data-pmodel="${esc(p.id)}" title="Model for this project" ${S.models.length ? "" : "disabled"}>${modelOptions(p.model, true)}</select>
        </div></div>
      <div class="proj-actions" style="margin-top:12px">
        <button class="btn primary sm" data-launch="${esc(p.id)}" ${S.ready ? "" : "disabled"}>▶ Start coding</button>
        <button class="btn sm" data-open="${esc(p.id)}">Open folder</button>
        ${S.hasVSCode ? `<button class="btn sm" data-code="${esc(p.id)}">Open in VS Code</button>` : ""}
        <span class="spacer"></span>
        <button class="btn ghost sm" data-notes="${esc(p.id)}">📝 Notes${p.notes ? " ●" : ""}</button>
        <button class="btn ghost sm" data-protect="${esc(p.id)}">🔒 Protected${(p.protected || []).length ? " (" + p.protected.length + ")" : ""}</button>
        <button class="btn ghost sm" data-activity="${esc(p.id)}">📜 Activity</button>
        <button class="btn ghost sm" data-rename="${esc(p.id)}">Rename</button>
        <button class="btn ghost sm danger" data-remove="${esc(p.id)}">Remove from list</button>
      </div></div>`).join("");
  }
  el.innerHTML = html;
  wireCommon(el);
  $("#pNew", el).onclick = newProjectFlow;
  $("#pAdd", el).onclick = addProjectFlow;
  $("#pType", el).onclick = () => { ui.showAddPath = !ui.showAddPath; render(true); };
  const pa = $("#pPathAdd", el);
  if (pa) {
    const add = async () => { const v = $("#pPath").value.trim(); if (!v) return; const p = await addProjectChecked({ path: v }); if (p && p.id) { ui.showAddPath = false; toast("Added " + p.name); render(true); } };
    pa.onclick = add;
    $("#pPath").onkeydown = (e) => { if (e.key === "Enter") add(); };
  }
  el.querySelectorAll("[data-pmodel]").forEach((s) => (s.onchange = () => act("update-project", { id: s.dataset.pmodel, model: s.value }, "Saved")));
  el.querySelectorAll("[data-notes]").forEach((b) => (b.onclick = () => editNotes(b.dataset.notes)));
  el.querySelectorAll("[data-protect]").forEach((b) => (b.onclick = () => editProtection(b.dataset.protect)));
  el.querySelectorAll("[data-activity]").forEach((b) => (b.onclick = async () => { code.project = b.dataset.activity; localStorage.setItem("codeProj", code.project); go("code"); setTimeout(openActivity, 400); }));
  el.querySelectorAll(".card[data-dropproj]").forEach((c) => { const r = S.projectRisk && S.projectRisk[c.dataset.dropproj]; if (r) c.insertAdjacentHTML("beforeend", `<div class="small" style="color:var(--warn);margin-top:8px">⚠ ${esc(r)}</div>`); });
  el.querySelectorAll("[data-rename]").forEach((b) => (b.onclick = async () => {
    const name = await promptBox("Rename project", "This only changes the name shown here, not the folder.", "New name", "Rename");
    if (name) act("update-project", { id: b.dataset.rename, name, model: (c.projects.find((p) => p.id === b.dataset.rename) || {}).model || "" });
  }));
  el.querySelectorAll("[data-remove]").forEach((b) => (b.onclick = async () => {
    if (await confirmBox("Remove from list?", "The folder and your files stay where they are. It just won't show up here anymore.", "Remove")) act("remove-project", { id: b.dataset.remove });
  }));
}

// ----- Models -----
function renderModels(el) {
  const sys = S.system;
  const comp = [sys.ramGB ? gb(sys.ramGB) + " memory" : "", sys.gpu ? (sys.vramGB >= 2 ? `${sys.gpu} (${gb(sys.vramGB)})` : `${sys.gpu} (shared memory)`) : "no dedicated graphics card"].filter(Boolean).join(" · ");
  let html = `<h1>Models</h1><p class="lead">A model is the AI "brain". Bigger models are smarter but need more memory. Your computer: <b>${esc(comp)}</b>.</p>`;
  if (!S.ollama.running) {
    html += `<div class="banner warn"><div class="banner-icon">⏸</div><div class="spacer"><b>The AI engine isn't running</b><div class="small muted">Start it to see and manage your models.</div></div>
      <button class="btn primary" data-fix="${S.ollama.installed ? "start-ollama" : "install-ollama"}">${S.ollama.installed ? "Start it" : "Install it"}</button></div>`;
  }
  if (S.offline) html += `<div class="banner"><div class="banner-icon">✈</div><div class="spacer"><b>Offline mode is on</b><div class="small muted">Downloads are paused. Turn offline mode off (bottom left) to get new models.</div></div></div>`;
  html += `<h2>Your models</h2>`;
  if (!S.models.length) {
    html += `<div class="card empty"><div class="big-emoji">🧠</div>${S.ollama.running ? "You haven't downloaded any models yet. Pick one below." : "Nothing to show yet."}</div>`;
  } else {
    html += S.models.map((m) => {
      const tr = ui.testResults[m.name];
      const testing = jobFor("test", m.name);
      const fit = m.catalog ? `<span class="badge ${m.catalog.fit === "great" ? "ok" : m.catalog.fit === "ok" ? "info" : m.catalog.fit === "slow" ? "warn" : "bad"}">${esc(fitWord(m.catalog.fit))}</span>` : "";
      return `<div class="card">
        <div class="model">
          <div class="model-main">
            <div class="model-name">${esc(m.title)} ${m.default ? '<span class="badge star">★ Default</span>' : ""} ${m.loaded ? `<span class="badge ok">● In memory${m.onGpu > 0 ? (m.onGpu > 0.98 ? " · on graphics card" : ` · ${Math.round(m.onGpu * 100)}% on graphics card`) : " · on processor"}</span>` : ""} ${fit}</div>
            <div class="model-sub"><span class="mono">${esc(m.name)}</span> · ${esc(m.sizeText)}${m.params ? " · " + esc(m.params) + " parameters" : ""}</div>
          </div>
          <div class="row" style="flex:none">
            ${m.default ? "" : `<button class="btn sm" data-default="${esc(m.name)}">Make default</button>`}
            <button class="btn sm" data-test="${esc(m.name)}" ${testing ? "disabled" : ""}>${testing ? '<span class="spin"></span> Testing' : "Test speed"}</button>
            ${m.loaded ? `<button class="btn ghost sm" data-unload="${esc(m.name)}" title="Free up memory">Unload</button>` : ""}
            <button class="btn ghost sm danger" data-delete="${esc(m.name)}">Delete</button>
          </div>
        </div>
        ${tr ? `<div class="test-out"><b>${tr.tokensPerSec.toFixed(1)} tokens per second.</b> ${esc(tr.verdict)}${tr.loadSeconds > 1 ? ` <span class="muted">(Loading took ${tr.loadSeconds.toFixed(0)}s, only the first time.)</span>` : ""}<pre>${esc(tr.reply.slice(0, 800))}</pre></div>` : ""}
      </div>`;
    }).join("");
  }

  html += renderCatalog();
  const allCat = S.catalog.concat(S.chatCatalog || []);
  const otherPulls = JOBS.filter((j) => j.kind === "pull" && j.status === "running" && !allCat.some((c) => c.name === j.key && catalogVisible(c)));
  html += `<div class="section card"><h2>Get another model</h2>
    <p class="muted small" style="margin-top:-6px">Know the name of a model from <button class="link" data-url="https://ollama.com/search">the Ollama library</button>? Type it here. Any model works in Chat; it needs <button class="link" data-url="https://ollama.com/search?c=tools">"tools" support</button> to work with the coding assistant.</p>
    <div class="row"><input type="text" id="customModel" placeholder="e.g. qwen3.6:27b" style="flex:1"><button class="btn" id="customPull" ${S.ollama.running ? "" : "disabled"}>Download</button></div>
    ${otherPulls.map((j) => `<div style="margin-top:12px"><b class="small">${esc(j.key)}</b><div data-pull="${esc(j.key)}"></div></div>`).join("")}
  </div>`;
  el.innerHTML = html;
  wireCommon(el);
  el.querySelectorAll("[data-pull-btn]").forEach((b) => (b.onclick = () => {
    const c = allCat.find((x) => x.name === b.dataset.pullBtn);
    if (c && S.diskFree && S.diskFree / 2 ** 30 < c.sizeGB + 2) return toast(`Not enough disk space: this needs about ${gb(c.sizeGB)} and you have ${gb(S.diskFree / 2 ** 30)} free.`, true);
    act("pull", { model: b.dataset.pullBtn });
  }));
  el.querySelectorAll("[data-default]").forEach((b) => (b.onclick = () => act("set-default", { model: b.dataset.default }, "Default model updated")));
  el.querySelectorAll("[data-test]").forEach((b) => (b.onclick = () => act("test-model", { model: b.dataset.test })));
  el.querySelectorAll("[data-unload]").forEach((b) => (b.onclick = () => act("unload-model", { model: b.dataset.unload }, "Memory freed")));
  el.querySelectorAll("[data-delete]").forEach((b) => (b.onclick = async () => {
    const m = S.models.find((x) => x.name === b.dataset.delete);
    if (await confirmBox(`Delete ${m.title}?`, `This frees ${m.sizeText} of disk space. You can download it again later.`, "Delete", true)) act("delete-model", { model: m.name }, "Deleted");
  }));
  el.querySelectorAll("[data-url]").forEach((b) => (b.onclick = () => act("open-url", { url: b.dataset.url })));
  el.querySelectorAll("[data-ckind]").forEach((b) => (b.onclick = () => { catF.kind = b.dataset.ckind; saveCatF(); render(true); }));
  el.querySelectorAll("[data-ccontent]").forEach((b) => (b.onclick = () => { catF.content = b.dataset.ccontent; saveCatF(); render(true); }));
  el.querySelectorAll("[data-cfeat]").forEach((b) => (b.onclick = () => {
    const f = b.dataset.cfeat;
    catF.feats = catF.feats.includes(f) ? catF.feats.filter((x) => x !== f) : catF.feats.concat(f);
    saveCatF(); render(true);
  }));
  el.querySelectorAll("[data-catreset]").forEach((b) => (b.onclick = () => { catF.content = "any"; catF.feats = []; saveCatF(); render(true); }));
  const cp = $("#customPull", el);
  const pullCustom = () => { const v = $("#customModel").value.trim(); if (v) { act("pull", { model: v }); $("#customModel").value = ""; } };
  cp.onclick = pullCustom;
  $("#customModel", el).onkeydown = (e) => { if (e.key === "Enter") pullCustom(); };
}
// Model catalog with filters (kind: coding/chat, content: standard/uncensored, features).
const catF = (() => {
  try { const v = JSON.parse(localStorage.getItem("catFilters") || "{}"); return { kind: v.kind || "all", content: v.content || "any", feats: Array.isArray(v.feats) ? v.feats : [] }; }
  catch { return { kind: "all", content: "any", feats: [] }; }
})();
function saveCatF() { try { localStorage.setItem("catFilters", JSON.stringify(catF)); } catch {} }
const CAT_FEATS = [
  ["thinking", "🧠 Thinks", "Shows its reasoning before answering"],
  ["vision", "👁 Sees pictures", "You can give it images to look at"],
  ["tools", "🛠 Works on files", "Can use tools, so it works with the coding assistant"],
  ["small", "⚡ Small & quick", "Under 10 GB to download"],
  ["fits", "✓ Runs well here", "Runs well on this computer"],
];
const hasTag = (c, t) => (c.tags || []).includes(t);
function catalogVisible(c) {
  if (catF.kind !== "all" && c.kind !== catF.kind) return false;
  if (catF.content === "uncensored" && !hasTag(c, "uncensored")) return false;
  if (catF.content === "standard" && hasTag(c, "uncensored")) return false;
  for (const f of catF.feats) {
    if (f === "small" ? c.sizeGB >= 10 : f === "fits" ? !(S.sysReady && (c.fit === "great" || c.fit === "ok")) : !hasTag(c, f)) return false;
  }
  return true;
}
function catCard(c, have) {
  const pulling = jobFor("pull", c.name);
  const lower = c.name.toLowerCase();
  const installed = have.has(lower) || have.has(lower + ":latest");
  const isRec = S.sysReady && ((c.kind === "coding" && c.name === S.recommended.name) || (c.kind === "chat" && S.recChat && c.name === S.recChat.name));
  const tagBadges = [
    hasTag(c, "uncensored") ? '<span class="badge warn" title="Refusals removed">🔓 Uncensored</span>' : "",
    hasTag(c, "thinking") ? '<span class="badge" title="Shows its reasoning">🧠 Thinks</span>' : "",
    hasTag(c, "vision") ? '<span class="badge" title="Can look at pictures">👁 Pictures</span>' : "",
    hasTag(c, "tools") ? '<span class="badge" title="Works with the coding assistant">🛠 Files</span>' : "",
  ].join("");
  return `<div class="card cat ${isRec ? "recommended" : ""}">
    <div class="row"><div class="cat-title">${esc(c.title)}</div><span class="spacer"></span>${isRec ? `<span class="badge star nowrap">Best for your PC</span>` : ""}</div>
    <div class="cat-blurb">${esc(c.blurb)}</div>
    <div class="row wrap cat-tags">${tagBadges}</div>
    ${!S.sysReady ? `<div class="small muted">Checking your computer…</div>` : `<div class="row wrap"><span class="badge ${c.fit === "great" ? "ok" : c.fit === "ok" ? "info" : c.fit === "slow" ? "warn" : "bad"}">${esc(fitWord(c.fit))}</span><span class="small muted">${esc(c.fitText)}</span></div>`}
    ${pulling ? `<div data-pull="${esc(c.name)}"></div>` : `<div class="cat-foot"><span class="small muted">${gb(c.sizeGB)} download</span><span class="spacer"></span>
      ${installed ? '<span class="badge ok">✓ Downloaded</span>' : `<button class="btn ${isRec ? "primary" : ""} sm" data-pull-btn="${esc(c.name)}" ${S.ollama.running && !S.offline ? "" : "disabled"}>${c.fit === "no" ? "Download anyway" : "Download"}</button>`}</div>`}
  </div>`;
}
function renderCatalog() {
  const have = new Set(S.models.map((m) => m.name.toLowerCase()));
  const all = S.catalog.concat(S.chatCatalog || []);
  const shown = all.filter(catalogVisible);
  const seg = (attr, cur, opts) => `<div class="seg">${opts.map(([v, l]) => `<button class="${cur === v ? "on" : ""}" data-${attr}="${v}">${l}</button>`).join("")}</div>`;
  const filtered = catF.content !== "any" || catF.feats.length;
  let h = `<div class="section"><h2>Get a model</h2>
    <p class="muted small" style="margin-top:-6px">Coding models work with the coding assistant. Chat models are for the Chat page: talking, writing and questions. Sizes are approximate.</p>
    <div class="cat-filters">
      <div class="row wrap">
        ${seg("ckind", catF.kind, [["all", "All"], ["chat", "💬 Chat"], ["coding", "⌨ Coding"]])}
        ${seg("ccontent", catF.content, [["any", "Any"], ["standard", "🛡 Standard"], ["uncensored", "🔓 Uncensored"]])}
      </div>
      <div class="chips">${CAT_FEATS.map(([v, l, t]) => `<button class="chip ${catF.feats.includes(v) ? "on" : ""}" data-cfeat="${v}" title="${esc(t)}">${l}</button>`).join("")}</div>
      <div class="small muted">Showing ${shown.length} of ${all.length}${filtered ? ` · <button class="link" data-catreset>Clear filters</button>` : ""}</div>
    </div>`;
  if (catF.content === "uncensored") h += `<div class="banner"><div class="banner-icon">🔓</div><div class="spacer"><b>About uncensored models</b><div class="small muted">These have had their refusals removed, so they answer things standard models won't. They can still be wrong, and they can say offensive things. They're community-made, not from the original companies.</div></div></div>`;
  if (!shown.length) return h + `<div class="card empty">No models match these filters. <button class="link" data-catreset>Clear filters</button></div></div>`;
  const groups = catF.kind === "all" ? [["chat", "💬 Chat"], ["coding", "⌨ Coding"]] : [[catF.kind, ""]];
  for (const [k, label] of groups) {
    const list = shown.filter((c) => c.kind === k).sort((a, b) => (b.fit !== "no") - (a.fit !== "no") || b.tier - a.tier || a.sizeGB - b.sizeGB);
    if (!list.length) continue;
    if (label) h += `<h3 class="cat-group">${label}</h3>`;
    h += `<div class="grid two">${list.map((c) => catCard(c, have)).join("")}</div>`;
  }
  return h + `</div>`;
}
const fitWord = (f) => ({ great: "Runs great", ok: "Runs well", slow: "Slow here", no: "Too big" }[f] || f);

// ----- Health -----
function renderHealth(el) {
  const o = S.ollama;
  const fixing = jobFor("fix-all");
  const problems = S.health.filter((h) => h.fix && (h.level === "bad" || h.level === "warn"));
  let html = `<h1>Health</h1><p class="lead">Everything your coding assistant depends on, checked every few seconds.</p>
    <div class="card">
      <div class="row"><h2 style="margin:0">${problems.length ? `${problems.length} thing${problems.length > 1 ? "s" : ""} to fix` : "Everything looks good"}</h2><span class="spacer"></span>
      ${problems.some((h) => h.fix !== "install-opencode") ? `<button class="btn primary" id="fixAll" ${fixing ? "disabled" : ""}>${fixing ? '<span class="spin"></span> Fixing…' : "Fix everything"}</button>` : ""}</div>
      <div id="fixProgress"></div>
      ${S.health.map((h) => `<div class="check"><div class="check-icon ${h.level}">${{ ok: "✓", warn: "!", bad: "✕", info: "i" }[h.level]}</div>
        <div class="spacer"><div class="check-title">${esc(h.title)}</div><div class="check-text">${esc(h.text)}</div></div>
        ${h.fix ? `<button class="btn ${h.level === "bad" ? "primary" : ""} sm" data-fix="${esc(h.fix)}">${esc(h.fixLabel)}</button>` : ""}</div>`).join("")}
    </div>
    <div class="section card"><h2>AI engine controls</h2>
      <div class="row wrap">
        ${o.running ? `<button class="btn" id="stopEng">Stop</button><button class="btn" data-fix="restart-ollama">Restart</button>` : o.installed ? `<button class="btn primary" data-fix="start-ollama">Start</button>` : `<button class="btn primary" data-fix="install-ollama">Install</button>`}
        ${o.installed ? `<button class="btn" id="reinstall">Reinstall / update</button>` : ""}
        <button class="btn ghost" data-which="models">Open models folder</button>
        <button class="btn ghost" id="copyDiag">Copy details for help</button>
      </div>
      <p class="small muted" style="margin-bottom:0">Stopping the engine frees your computer's memory. It also closes any coding sessions that are open.</p>
    </div>
    <div class="section card"><h2>Details</h2>
      <div class="small" style="display:grid;grid-template-columns:180px 1fr;gap:6px 12px">
        <span class="muted">Ollama</span><span class="mono">${o.version ? "v" + esc(o.version) : o.installed ? "installed, not running" : "not installed"}${o.latest ? ` (latest v${esc(o.latest)})` : ""}</span>
        <span class="muted">Ollama program</span><span class="mono" style="word-break:break-all">${esc(o.path || "—")}</span>
        <span class="muted">OpenCode</span><span class="mono" style="word-break:break-all">${esc(S.agent.path || "not installed yet")}</span>
        <span class="muted">Models folder</span><span class="mono" style="word-break:break-all">${esc(o.modelsDir)}</span>
        <span class="muted">Free disk space</span><span class="mono">${S.diskFree ? gb(S.diskFree / 2 ** 30) : "—"}</span>
        <span class="muted">Context (OLLAMA_CONTEXT_LENGTH)</span><span class="mono">${esc(o.contextEnv || "not set")}</span>
        <span class="muted">This app</span><span class="mono">v${esc(S.app.version)}</span>
      </div>
    </div>`;
  el.innerHTML = html;
  wireCommon(el);
  $("#copyDiag", el).onclick = copyDiagnostics;
  const se = $("#stopEng", el);
  if (se) se.onclick = async () => { if (await confirmBox("Stop the AI engine?", "Any coding sessions that are open will stop working until you start it again.", "Stop")) act("stop-ollama", {}, "AI engine stopped"); };
  const ri = $("#reinstall", el);
  if (ri) ri.onclick = async () => { if (await confirmBox("Reinstall Ollama?", "Downloads the latest Ollama and installs it over the current one. Your models are kept.", "Reinstall")) act("update-ollama"); };
  el.querySelectorAll("[data-which]").forEach((b) => (b.onclick = () => act("open-folder", { which: b.dataset.which })));
}

// ----- Settings -----
function renderSettings(el) {
  const c = S.config;
  const curCtx = c.contextLength || +S.ollama.contextEnv || 0;
  const ctxOpts = [[16384, "16k"], [32768, "32k"], [65536, "64k"], [131072, "128k"]];
  const sw = (key, val) => `<label class="switch"><input type="checkbox" data-set="${key}" ${val ? "checked" : ""}><span></span></label>`;
  const isWin = S.app.os === "windows";
  const ctxJob = jobFor("context");
  let html = `<h1>Settings</h1><p class="lead">Sensible defaults are already set. Change things here only if you want to.</p>
    <div class="card"><h2>Coding assistant</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Working memory (context length)</div>
        <div class="setting-text">How much of your project the AI can keep in mind at once. More is better for coding but uses more memory. Suggested for your computer: <b>${ctxLabel(S.recContext)}</b>. Changing it restarts the AI engine.</div></div>
        <div class="seg">${ctxOpts.map(([v, l]) => `<button data-ctx="${v}" class="${curCtx === v ? "on" : ""}" ${ctxJob ? "disabled" : ""}>${l}</button>`).join("")}</div></div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Fast memory</div>
        <div class="setting-text">Turns on flash attention and an 8-bit memory cache in the AI engine. Roughly halves the graphics memory the working memory needs, so you can use a bigger one, with practically the same answers. Changing it restarts the AI engine.</div></div>
        <label class="switch"><input type="checkbox" id="fastMem" ${c.fastMemory ? "checked" : ""} ${ctxJob ? "disabled" : ""}><span></span></label></div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Default model</div><div class="setting-text">Used when you press Start coding, unless a project picks its own.</div></div>
        <select id="defModel" ${S.models.length ? "" : "disabled"}>${S.models.length ? modelOptions(c.defaultModel) : "<option>No models yet</option>"}</select></div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Start coding opens in</div><div class="setting-text">Built-in works inside this app and offline. OpenCode window is OpenCode's own interface (needs internet). Terminal is OpenCode's text version.</div></div>
        <div class="seg"><button data-lm="builtin" class="${c.launchMode === "builtin" ? "on" : ""}">Built-in</button><button data-lm="window" class="${c.launchMode === "window" ? "on" : ""}">OpenCode window</button><button data-lm="terminal" class="${c.launchMode === "terminal" ? "on" : ""}">Terminal</button></div></div>
      ${isWin ? `<div class="setting"><div class="setting-body"><div class="setting-title">Use Windows Terminal</div><div class="setting-text">Opens the assistant in Windows Terminal when it's installed (nicer colors and fonts).</div></div>${sw("useWindowsTerminal", c.useWindowsTerminal)}</div>` : ""}
      <div class="setting"><div class="setting-body"><div class="setting-title">New projects folder</div><div class="setting-text mono" style="word-break:break-all">${esc(c.projectsRoot)}</div></div>
        <button class="btn sm" id="pickRoot">Change…</button></div>
    </div>
    <div class="section card" id="voiceCard"><h2>Voice (read chats aloud)</h2><div class="small muted">Checking…</div></div>
    <div class="section card"><h2>Internet use</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Offline mode</div>
        <div class="setting-text">Nothing goes online: no model downloads, no update checks, and Ollama's cloud models and web search are switched off. Ollama's tray app (which downloads updates in the background) is closed and kept from starting at sign-in. Chat and the built-in assistant keep working. Note: commands the assistant runs for you (like installing packages) could still use the internet, and you approve each one.</div></div>
        <label class="switch"><input type="checkbox" id="offSet" ${S.offline ? "checked" : ""}><span></span></label></div>
    </div>
    <div class="section card"><h2>App behaviour</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Start the AI engine when this app opens</div><div class="setting-text">So it's ready the moment you want to code.</div></div>${sw("startOllamaOnOpen", c.startOllamaOnOpen)}</div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Keep running in the tray</div><div class="setting-text">When you close this window, the app stays in the corner of your taskbar. Right-click the icon to start coding or quit.</div></div>${sw("keepInTray", c.keepInTray)}</div>
      ${isWin ? `<div class="setting"><div class="setting-body"><div class="setting-title">"Code with local AI" in Explorer</div><div class="setting-text">Right-click any folder in File Explorer to open it as a project and start coding.</div></div><label class="switch"><input type="checkbox" id="expMenu" ${c.explorerMenu ? "checked" : ""}><span></span></label></div>` : ""}
      ${isWin ? `<div class="setting"><div class="setting-body"><div class="setting-title">Start with Windows</div><div class="setting-text">Opens quietly in the tray when you sign in.</div></div>${sw("startWithWindows", c.startWithWindows)}</div>` : ""}
    </div>
    <div class="section card"><h2>Storage</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Where models are stored</div><div class="setting-text mono" style="word-break:break-all">${esc(S.ollama.modelsDir)}</div>
        <div class="setting-text">Models are big. Move them to a drive with more space if needed. Models already downloaded stay in the old folder.</div></div>
        <div class="row"><button class="btn sm" data-which="models">Open</button><button class="btn sm" id="pickModels">Change…</button></div></div>
    </div>
    <div class="section card"><h2>Updates</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Version ${esc(S.app.version)}${S.update.available ? ` <span class="badge star">${esc(S.update.latest)} available</span>` : ""}</div>
        <div class="setting-text">${S.update.available ? "A new version is ready. Updating takes a few seconds and restarts the app; your projects, chats and settings stay." : S.update.checked && !S.update.error ? "You have the newest version." : S.update.error ? esc(S.update.error) + "." : "New versions come from github.com/kefirman9000/llmanager."}${S.update.checked ? ` <span class="faint">Checked ${new Date(S.update.checked).toLocaleString()}.</span>` : ""}</div></div>
        <div class="row">${S.update.available && S.update.supported ? `<button class="btn primary sm" id="updNow" ${jobFor("app-update") ? "disabled" : ""}>Update now</button>` : ""}<button class="btn sm" id="updCheck" ${S.offline ? "disabled" : ""}>Check now</button></div></div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Check for updates automatically</div><div class="setting-text">Looks at GitHub when the app starts and twice a day. Never in offline mode. Nothing is installed without your OK.</div></div>${sw("autoUpdateCheck", !c.noUpdateCheck)}</div>
    </div>
    ${isWin ? `<div class="section card"><h2>This app</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">${S.app.installed ? "Installed" : "Not installed"}</div><div class="setting-text mono" style="word-break:break-all">${esc(S.app.exe)}</div></div>
        ${S.app.installed ? `<button class="btn sm" id="mkShort">Re-create shortcuts</button>` : `<button class="btn primary sm" id="installSelf2">Install to this PC</button>`}</div>
      <div class="setting"><div class="setting-body"><div class="setting-title">Uninstall this app</div><div class="setting-text">Removes the app and its shortcuts. Ollama, your models and your projects are left alone.</div></div>
        <button class="btn danger sm" id="uninstall">Uninstall</button></div>
    </div>` : ""}
    <p class="small faint" style="margin-top:20px">${esc("Local AI Coding Manager v" + S.app.version)} · Runs OpenCode with Ollama. Nothing you type leaves your computer unless you choose a cloud model.</p>`;
  el.innerHTML = html;
  wireCommon(el);
  drawVoiceCard();
  refreshVoiceInfo().then(drawVoiceCard);
  el.querySelectorAll("[data-set]").forEach((i) => (i.onchange = () => act("settings", { [i.dataset.set]: i.checked }, "Saved")));
  const em = $("#expMenu", el); if (em) em.onchange = () => act("explorer-menu", { on: em.checked }, em.checked ? "Added to the right-click menu" : "Removed from the right-click menu");
  $("#offSet", el).onchange = (e) => setOffline(e.target.checked);
  el.querySelectorAll("[data-lm]").forEach((b) => (b.onclick = () => act("settings", { launchMode: b.dataset.lm }, "Saved")));
  el.querySelectorAll("[data-ctx]").forEach((b) => (b.onclick = () => act("set-context", { value: +b.dataset.ctx })));
  const fm = $("#fastMem", el); if (fm) fm.onchange = () => act("fast-memory", { on: fm.checked });
  const uc = $("#updCheck", el); if (uc) uc.onclick = async () => { uc.disabled = true; const r = await act("update-check"); await refresh(); render(true); if (r) toast(r.available ? `Version ${r.latest} is available` : "You have the newest version"); };
  const upn = $("#updNow", el); if (upn) upn.onclick = () => updateApp();
  el.querySelectorAll("[data-which]").forEach((b) => (b.onclick = () => act("open-folder", { which: b.dataset.which })));
  const dm = $("#defModel", el); if (dm) dm.onchange = () => act("set-default", { model: dm.value }, "Default model updated");
  $("#pickRoot", el).onclick = async () => { const r = await act("pick-folder"); if (r && r.path) act("settings", { projectsRoot: r.path }, "Saved"); };
  $("#pickModels", el).onclick = async () => {
    const r = await act("pick-folder");
    if (r && r.path && await confirmBox("Move model storage?", `New downloads will go to ${r.path}. The AI engine will restart. Models already downloaded stay where they are, so you may need to download them again.`, "Change")) act("set-models-dir", { path: r.path });
  };
  const ms = $("#mkShort", el); if (ms) ms.onclick = () => act("create-shortcuts", {}, "Shortcuts created on your Desktop and Start menu");
  const is2 = $("#installSelf2", el); if (is2) is2.onclick = () => act("install-self", {}, "Installed. Reopening from your Programs folder…");
  const un = $("#uninstall", el);
  if (un) un.onclick = async () => { if (await confirmBox("Uninstall this app?", "The app and its shortcuts will be removed and it will close. Ollama, your models and your projects stay.", "Uninstall", true)) { await act("uninstall"); document.body.innerHTML = '<div class="empty" style="padding-top:30vh">Uninstalled. You can close this window.</div>'; } };
}

// ----- Activity -----
async function renderActivity(el) {
  el.innerHTML = `<h1>App log</h1><p class="lead">What the app itself has been doing, across all projects. Useful if something goes wrong. For what happened inside a project, use 📜 Activity on the Code page.</p><div class="card log" id="logBox">Loading…</div>`;
  try {
    const logs = await api("/api/logs");
    $("#logBox").innerHTML = logs.length ? logs.slice().reverse().map((l) => `<div class="log-line ${esc(l.level)}"><span class="t">${new Date(l.time).toLocaleTimeString()}</span><span class="m">${esc(l.text)}</span></div>`).join("") : "Nothing yet.";
  } catch (e) {}
}

// ----- Chat -----
const chat = { attached: [], list: [], cur: null, streaming: null, model: localStorage.getItem("chatModel") || "", think: localStorage.getItem("chatThink") !== "0" };

// ----- Markdown for replies: headings, lists (nested, task lists), tables,
// quotes, rules, links, and code blocks with syntax colours. Everything is
// escaped first, so model output can't inject HTML. -----
function md(text) {
  const parts = String(text).split(/```/);
  let out = "";
  parts.forEach((part, i) => {
    if (i % 2 === 1) {
      const nl = part.indexOf("\n");
      const lang = nl >= 0 ? part.slice(0, nl).trim() : "";
      const code = nl >= 0 ? part.slice(nl + 1) : part;
      out += `<div class="codeblock"><div class="codeblock-head">${esc(lang || "code")}<button data-copy>Copy</button></div><pre>${highlight(code.replace(/\n$/, ""), lang)}</pre></div>`;
    } else out += mdBlocks(part);
  });
  return out;
}

function mdInline(s) {
  const codes = [];
  let h = esc(s).replace(/`([^`]+)`/g, (_, c) => { codes.push(c); return `\u0000${codes.length - 1}\u0000`; });
  const links = [];
  const keep = (html) => { links.push(html); return `\u0001${links.length - 1}\u0001`; };
  h = h
    .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, t, u) => keep(`<a href="#" data-link="${u}" title="${u}">${t}</a>`))
    .replace(/(^|[\s(])(https?:\/\/[^\s<)]+[^\s<).,;:!?'"])/g, (_, pre, u) => pre + keep(`<a href="#" data-link="${u}" title="${u}">${u}</a>`))
    .replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
    .replace(/__([^_]+)__/g, "<b>$1</b>")
    .replace(/~~([^~]+)~~/g, "<s>$1</s>")
    .replace(/(^|[^\w*])\*([^*\n]+)\*(?=[^\w*]|$)/g, "$1<i>$2</i>")
    .replace(/(^|[^\w])_([^_\n]+)_(?=[^\w]|$)/g, "$1<i>$2</i>");
  return h.replace(/\u0001(\d+)\u0001/g, (_, n) => links[+n]).replace(/\u0000(\d+)\u0000/g, (_, n) => `<code>${codes[+n]}</code>`);
}

const tableSepRe = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
function splitRow(line) {
  let l = line.trim();
  if (l.startsWith("|")) l = l.slice(1);
  if (l.endsWith("|") && !l.endsWith("\\|")) l = l.slice(0, -1);
  return l.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
}

function mdBlocks(s) {
  const lines = s.split("\n");
  let html = "", para = [], quote = [];
  const lists = []; // stack of { t: "ul"|"ol", indent }
  const flushP = () => { if (para.length) { html += `<p>${para.map(mdInline).join("<br>")}</p>`; para = []; } };
  const closeLists = (toIndent = -1) => {
    while (lists.length && lists[lists.length - 1].indent > toIndent) { html += `</li></${lists.pop().t}>`; }
  };
  const flushQ = () => { if (quote.length) { html += `<blockquote>${mdBlocks(quote.join("\n"))}</blockquote>`; quote = []; } };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if ((m = line.match(/^\s{0,3}>\s?(.*)$/))) { flushP(); closeLists(); quote.push(m[1]); continue; }
    flushQ();
    if (!line.trim()) { flushP(); continue; }
    if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) { flushP(); closeLists(); html += "<hr>"; continue; }
    if ((m = line.match(/^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/))) {
      flushP(); closeLists();
      const lvl = m[1].length <= 2 ? 3 : m[1].length === 3 ? 4 : 5;
      html += `<h${lvl}>${mdInline(m[2])}</h${lvl}>`; continue;
    }
    if (line.includes("|") && i + 1 < lines.length && tableSepRe.test(lines[i + 1])) {
      flushP(); closeLists();
      const head = splitRow(line);
      const align = splitRow(lines[i + 1]).map((c) => (c.startsWith(":") && c.endsWith(":") ? "center" : c.endsWith(":") ? "right" : ""));
      let rows = "";
      i += 2;
      while (i < lines.length && lines[i].includes("|") && lines[i].trim()) {
        rows += `<tr>${splitRow(lines[i]).map((c, k) => `<td${align[k] ? ` style="text-align:${align[k]}"` : ""}>${mdInline(c)}</td>`).join("")}</tr>`;
        i++;
      }
      i--;
      html += `<div class="table-wrap"><table><thead><tr>${head.map((c, k) => `<th${align[k] ? ` style="text-align:${align[k]}"` : ""}>${mdInline(c)}</th>`).join("")}</tr></thead><tbody>${rows}</tbody></table></div>`;
      continue;
    }
    if ((m = line.match(/^(\s*)([-*+•]|\d+[.)])\s+(.*)$/))) {
      flushP();
      const indent = m[1].replace(/\t/g, "    ").length;
      const t = /\d/.test(m[2]) ? "ol" : "ul";
      let item = m[3];
      const top = lists[lists.length - 1];
      if (!top || indent > top.indent + 1) {
        html += t === "ol" && /^\d+/.test(m[2]) && +m[2].match(/\d+/)[0] !== 1 ? `<ol start="${+m[2].match(/\d+/)[0]}">` : `<${t}>`;
        lists.push({ t, indent });
      } else {
        closeLists(indent + 1);
        const cur = lists[lists.length - 1];
        if (cur && cur.t !== t && cur.indent <= indent) { html += `</li></${lists.pop().t}><${t}>`; lists.push({ t, indent }); }
        else html += "</li>";
      }
      const task = item.match(/^\[( |x|X)\]\s+(.*)$/);
      if (task) item = null;
      html += task ? `<li class="task"><span class="tick ${task[1] !== " " ? "on" : ""}">${task[1] !== " " ? "✓" : ""}</span>${mdInline(task[2])}` : `<li>${mdInline(item)}`;
      continue;
    }
    if (lists.length && /^\s{2,}\S/.test(line) && !para.length) {
      // continuation of a list item
      html += "<br>" + mdInline(line.trim()); continue;
    }
    closeLists();
    para.push(line);
  }
  flushQ(); flushP(); closeLists();
  return html;
}

// --- syntax colours (small, offline, good enough for reading) ---
const hlLangs = (() => {
  const kw = (s) => new Set(s.split(" "));
  const js = kw("async await break case catch class const continue debugger default delete do else export extends finally for from function get if import in instanceof let new of return set static super switch this throw try typeof var void while with yield true false null undefined interface type enum implements private public protected readonly as declare namespace abstract");
  const py = kw("and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield True False None self match case");
  const go = kw("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var true false nil");
  const rs = kw("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while");
  const c = kw("auto break case catch char class const continue default delete do double else enum explicit extern false float for friend goto if inline int long namespace new nullptr operator private protected public return short signed sizeof static struct switch template this throw true try typedef typename union unsigned using virtual void volatile while bool string var let val fun override sealed abstract final interface package import extends implements internal async await is in out object when null");
  const sh = kw("if then else elif fi for while do done case esac in function return exit export local echo cd set unset source alias read shift");
  const ps = kw("function param if else elseif foreach for while do switch return break continue try catch finally throw begin process end in");
  const bat = kw("echo set if else goto call exit for in do not exist errorlevel setlocal endlocal rem pause cd start");
  const sql = kw("select from where and or not insert into values update set delete create table drop alter add primary key foreign references join left right inner outer on group by order having limit offset as distinct null is in like between union all index view");
  const lua = kw("and break do else elseif end false for function goto if in local nil not or repeat return then true until while");
  const rb = kw("alias and begin break case class def do else elsif end ensure false for if in module next nil not or redo rescue retry return self super then true undef unless until when while yield require attr_accessor");
  const hash = { line: /#.*/ }, slash = { line: /\/\/.*/, block: /\/\*[\s\S]*?\*\// };
  return {
    js: { kw: js, ...slash, str: /`(?:\\[\s\S]|[^`\\])*`|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/ },
    py: { kw: py, ...hash, str: /("""|''')[\s\S]*?\1|[rbfu]{0,2}"(?:\\.|[^"\\\n])*"|[rbfu]{0,2}'(?:\\.|[^'\\\n])*'/i },
    go: { kw: go, ...slash, str: /`[^`]*`|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/ },
    rs: { kw: rs, ...slash, str: /"(?:\\.|[^"\\])*"/ },
    c: { kw: c, ...slash, str: /"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/ },
    sh: { kw: sh, ...hash, str: /"(?:\\.|[^"\\])*"|'[^']*'/ },
    ps: { kw: ps, line: /#.*/, block: /<#[\s\S]*?#>/, str: /"(?:`.|[^"`])*"|'[^']*'/ },
    bat: { kw: bat, line: /(?:^|\n)\s*(?:rem\b|::).*/i, str: /"[^"\n]*"/ },
    sql: { kw: sql, line: /--.*/, block: /\/\*[\s\S]*?\*\//, str: /'(?:''|[^'])*'/, ci: true },
    lua: { kw: lua, line: /--.*/, block: /--\[\[[\s\S]*?\]\]/, str: /"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/ },
    rb: { kw: rb, ...hash, str: /"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/ },
    json: { kw: kw("true false null"), str: /"(?:\\.|[^"\\\n])*"/ },
    yaml: { kw: kw("true false null yes no on off"), ...hash, str: /"(?:\\.|[^"\\\n])*"|'[^'\n]*'/ },
    css: { kw: kw("important media import from to"), block: /\/\*[\s\S]*?\*\//, str: /"[^"\n]*"|'[^'\n]*'/ },
  };
})();
const hlAlias = { javascript: "js", jsx: "js", ts: "js", typescript: "js", tsx: "js", mjs: "js", cjs: "js", node: "js", vue: "js", svelte: "js",
  python: "py", py3: "py", python3: "py", gdscript: "py", gd: "py", golang: "go", rust: "rs", java: "c", cpp: "c", "c++": "c", h: "c", hpp: "c", cs: "c", csharp: "c", kotlin: "c", kt: "c", swift: "c", dart: "c", scala: "c", php: "c",
  bash: "sh", shell: "sh", zsh: "sh", console: "sh", powershell: "ps", ps1: "ps", pwsh: "ps", cmd: "bat", batch: "bat", ruby: "rb", yml: "yaml", toml: "yaml", ini: "yaml", scss: "css", less: "css", jsonc: "json" };

function highlight(code, lang) {
  lang = (lang || "").toLowerCase().split(/[\s{]/)[0];
  if (/^(html|xml|svg|vue-html)$/.test(lang)) return hlMarkup(code);
  const L = hlLangs[hlAlias[lang] || lang];
  if (!L || code.length > 60000) return esc(code);
  const parts = [L.block, L.line, L.str].filter(Boolean).map((r) => `(${r.source})`);
  const re = new RegExp(`${parts.join("|")}|(\\b\\d[\\d_]*(?:\\.\\d+)?(?:e[+-]?\\d+)?\\b|\\b0x[\\da-f]+\\b)|([A-Za-z_$@][\\w$]*)`, "gi");
  const nBlock = L.block ? 1 : 0, nLine = L.line ? 1 : 0;
  let out = "", last = 0, m;
  while ((m = re.exec(code))) {
    if (m.index === re.lastIndex) { re.lastIndex++; continue; }
    out += esc(code.slice(last, m.index));
    const tok = m[0];
    // Work out which group matched by position (string groups may contain inner groups).
    let cls = "";
    let g = 1;
    if (L.block) { if (m[g] !== undefined) cls = "hl-com"; g += 1 + (L.block.source.match(/\((?!\?)/g) || []).length; }
    if (!cls && L.line) { if (m[g] !== undefined) cls = "hl-com"; g += 1 + (L.line.source.match(/\((?!\?)/g) || []).length; }
    if (!cls && L.str) { if (m[g] !== undefined) cls = "hl-str"; g += 1 + (L.str.source.match(/\((?!\?)/g) || []).length; }
    if (!cls && m[g] !== undefined) cls = "hl-num";
    if (!cls && m[g + 1] !== undefined) {
      const w = L.ci ? tok.toLowerCase() : tok;
      if (L.kw.has(w)) cls = "hl-kw";
      else if (/^[A-Z][a-z0-9]/.test(tok)) cls = "hl-type";
      else if (code[re.lastIndex] === "(") cls = "hl-fn";
    }
    out += cls ? `<span class="${cls}">${esc(tok)}</span>` : esc(tok);
    last = re.lastIndex;
  }
  void nBlock; void nLine;
  return out + esc(code.slice(last));
}

function hlMarkup(code) {
  return esc(code)
    .replace(/&lt;!--[\s\S]*?--&gt;/g, (c) => `<span class="hl-com">${c}</span>`)
    .replace(/(&lt;\/?)([\w:-]+)([\s\S]*?)(\/?&gt;)/g, (_, a, tag, attrs, b) =>
      `${a}<span class="hl-kw">${tag}</span>${attrs.replace(/([\w:-]+)(=)(&quot;[\s\S]*?&quot;|&#39;[\s\S]*?&#39;)/g, '<span class="hl-type">$1</span>$2<span class="hl-str">$3</span>')}${b}`);
}

async function loadChats() { chat.list = (await act("chat-list")) || []; }

function chatModelOptions() {
  if (!S || !S.models.length) return "<option>No models yet</option>";
  if (!chat.model || !S.models.some((m) => m.name === chat.model)) chat.model = S.config.defaultModel || S.models[0].name;
  return S.models.map((m) => `<option value="${esc(m.name)}" ${m.name === chat.model ? "selected" : ""}>${esc(m.title)}${m.thinks ? " 🧠" : ""}</option>`).join("");
}
function updateChatModels() {
  const sel = $("#chatModel");
  if (sel && document.activeElement !== sel) {
    const html = chatModelOptions();
    if (sel.dataset.h !== html) { sel.innerHTML = html; sel.dataset.h = html; }
  }
}

async function renderChat(el) {
  if (!el.dataset.built) {
    el.dataset.built = "1";
    el.innerHTML = `<div class="chat">
      <div class="chat-list"><div class="chat-list-head"><button class="btn primary" id="newChat" style="width:100%">＋ New chat</button>
        <input type="search" id="chatSearch" placeholder="🔍 Search chats" style="width:100%;margin-top:8px"></div><div class="chat-items" id="chatItems"></div></div>
      <div class="chat-main">
        <div class="chat-top"><b id="chatTitle" title="Double-click to rename">New chat</b><button class="btn ghost sm" id="chatMenuBtn" title="Rename, export, characters, chat options">⋯</button><button class="btn ghost sm" id="chatOptsBtn" title="Chat options: reply length, actions, creativity, language, your own rules">⚙</button><button class="btn ghost sm" id="chatSfxBtn" title="Sound board: grunts, laughs, yells, moans… for your game, with effects">🎭</button><div class="menu" id="chatMenu" hidden></div><span class="spacer"></span>
          <select id="chatChar" title="Character: who answers, and the instructions it follows"></select>
          <button class="btn ghost sm" id="chatAddChar" title="Add another character to this chat (a group chat, each with their own voice)">👥＋</button><div class="menu" id="castMenu" hidden></div>
          <label class="row small muted" title="Think: let the model reason before answering, and show its thinking live. Works with models marked 🧠"><input type="checkbox" id="chatThink"> 🧠</label>
          <span class="small muted" id="voiceStarting" hidden><span class="spin"></span> Starting voice…</span>
          <label class="row small muted" title="Auto-read: read each new reply aloud as it's written"><input type="checkbox" id="chatAutoRead"> 🔊</label>
          <select id="chatVoice" title="Voice for reading replies aloud (this chat remembers it). 🐦 voices are your own, from Mynah"></select>
          <button class="btn sm" id="chatTalk" title="Voice chat: talk, hear the answer, talk again. Hands-free.">🗣 Talk</button>
          <select id="chatModel"></select></div>
        <div class="cast-bar" id="castBar" hidden></div>
        <div class="chat-scroll" id="chatScroll"><div class="chat-inner" id="chatMsgs"></div></div>
        <div class="chat-input"><div id="chatFiles" class="row wrap" style="max-width:820px;margin:0 auto 6px;gap:6px"></div>
          <div class="mem-warn" id="memWarn" hidden></div>
          <div class="talk-state" id="talkState" hidden><span class="talk-label"></span><span class="talk-bar"><i></i></span><button class="link small" id="talkCancel">Cancel</button></div>
          <div class="composer">
          <button class="btn ghost sm" id="chatAttach" title="Attach files or pictures (you can also paste or drop pictures)">📎</button><input type="file" id="chatFileIn" multiple hidden>
          <textarea id="chatIn" rows="1" placeholder="Ask anything, paste code or a picture…  (Enter to send, Shift+Enter for a new line, Esc to stop)"></textarea>
          <button class="btn ghost sm mic" id="chatMic" title="Hold to talk, let go to send. Or click once to talk, and it stops when you do.">🎤</button>
          <button class="btn primary" id="chatSend">Send</button></div>
          <div class="composer-foot"><span class="small faint" title="To let the AI edit your project files, use Start coding on the Home page.">Runs entirely on this computer.</span><span class="mem-meter" id="memMeter" hidden></span></div></div>
      </div></div>`;
    $("#newChat").onclick = () => {
      if (chat.streaming) return;
      SFX.toggle(false);
      stopReading(); localStorage.removeItem("chatOpen");
      const ch = charById(chat.char);
      chat.cur = ch && ch.greeting ? newChatObj() : null;
      drawCharPicker(); drawVoicePicker(); drawCast(); drawChatList(); drawChat(); $("#chatIn").focus();
    };
    $("#chatSearch").oninput = (e) => { clearTimeout(searchTimer); const q = e.target.value; searchTimer = setTimeout(() => runChatSearch(q), 250); };
    $("#chatTitle").ondblclick = () => chat.cur && chat.cur.id && renameChat(chat.cur.id, chat.cur.title);
    $("#chatMenuBtn").onclick = (e) => chatMenu(e.currentTarget);
    $("#chatChar").onchange = (e) => pickCharacter(e.target.value);
    $("#chatAddChar").onclick = (e) => castMenu(e.currentTarget);
    $("#chatOptsBtn").onclick = () => openChatOptions();
    $("#chatSfxBtn").onclick = () => SFX.toggle();
    $("#memMeter").onclick = () => {
      const c = chat.cur; if (!c) return;
      const pct = Math.round((memUse() / ctxSize()) * 100);
      modal(`<h2>🧠 The model's memory</h2><p>This chat fills about <b>${pct}%</b> of the model's working memory (${fmtK(ctxSize())} tokens). When it's full, the oldest messages are quietly forgotten.</p>
        <p>Summarizing keeps the important parts (names, facts, where a story or task stands) in a short note, and frees the room. Your messages stay on screen.</p>
        <p class="small">A bigger working memory (Settings → Working memory) also helps, but uses more of your graphics card.</p>
        <div class="actions">${c.summary ? '<button class="btn" id="mMemShow">Show the summary</button>' : ""}<button class="btn primary" id="mMemSum">📝 Summarize older messages</button><button class="btn" data-close>Close</button></div>`, (close) => {
        $("#mMemSum").onclick = () => { close(); summarizeOlder(); };
        const sh = $("#mMemShow"); if (sh) sh.onclick = () => { close(); showSummary(); };
      });
    };
    $("#memWarn").addEventListener("click", (e) => {
      if (e.target.closest("[data-summ]")) summarizeOlder();
      else if (e.target.closest("[data-memx]")) { chat.cur.memDismissed = chat.cur.messages.length; drawMemory(); }
    });
    $("#memWarn").addEventListener("change", (e) => {
      const cb = e.target.closest("[data-autosum]");
      if (cb) { localStorage.setItem("autoSum", cb.checked ? "1" : "0"); if (cb.checked) summarizeOlder(); }
    });
    $("#chatTalk").onclick = () => talkToggle();
    $("#talkCancel").onclick = () => { if (talk.on) talkStop(); else micStop(false); };
    // 🎤: hold to talk (let go to send), or click once and it stops when you do.
    const mic = $("#chatMic");
    let downAt = 0, holdTimer = null, holding = false;
    mic.onpointerdown = async (e) => {
      e.preventDefault();
      if (talk.on) return toast("Voice chat is on. It's listening already.");
      if (talk.mic) { micStop(true); return; }
      downAt = Date.now(); holding = false;
      holdTimer = setTimeout(() => { holding = true; }, 350);
      await micStart("hold");
    };
    const up = () => {
      clearTimeout(holdTimer);
      if (!talk.mic || !downAt) return;
      if (holding || Date.now() - downAt > 350) micStop(true);   // held: send now
      else talk.mic.autoStop = true;                            // clicked: stop when you stop talking
      downAt = 0;
    };
    mic.onpointerup = up; mic.onpointerleave = () => { if (downAt && holding) up(); };
    $("#chatIn").addEventListener("paste", (e) => {
      const files = [...(e.clipboardData && e.clipboardData.files || [])].filter(isImage);
      if (files.length) { e.preventDefault(); attachImages(files); }
    });
    const ta = $("#chatIn");
    ta.oninput = () => { ta.style.height = "auto"; ta.style.height = Math.min(ta.scrollHeight, 220) + "px"; };
    ta.onkeydown = (e) => {
      if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendChat(); }
      else if (e.key === "Escape" && chat.streaming) { e.preventDefault(); chat.streaming.abort(); }
    };
    $("#chatSend").onclick = () => (chat.streaming ? chat.streaming.abort() : sendChat());
    $("#chatModel").onchange = (e) => { chat.model = e.target.value; localStorage.setItem("chatModel", chat.model); };
    $("#chatAttach").onclick = () => $("#chatFileIn").click();
    $("#chatFileIn").onchange = async (e) => { await attachFiles([...e.target.files].map((f) => ({ file: f, path: f.name }))); e.target.value = ""; };
    $("#chatThink").checked = chat.think;
    $("#chatThink").onchange = (e) => { chat.think = e.target.checked; localStorage.setItem("chatThink", chat.think ? "1" : "0"); };
    $("#chatVoice").onchange = (e) => {
      stopReading();
      const v = e.target.value;
      voice.sel = v; if (!v) voice.auto = false; saveVoice();          // default for new chats
      if (chat.cur) { chat.cur.voice = v; if (chat.cur.id) act("chat-set", { id: chat.cur.id, voice: v }); }  // and this chat's voice
      drawVoicePicker();
      if (v.startsWith("mynah:")) voiceReady(v).then((ok) => ok && warmVoice(v));
    };
    $("#chatAutoRead").onchange = (e) => { voice.auto = e.target.checked; if (!voice.auto) stopReading(); saveVoice(); };
    $("#chatMsgs").addEventListener("click", (e) => {
      if (e.target.closest("[data-showsum]")) { showSummary(); return; }
      const snd = e.target.closest(".snd");
      if (snd) { playChip(snd); return; }
      const br = e.target.closest("[data-branch]");
      if (br) { branchChat(+br.dataset.branch); return; }
      const rg = e.target.closest("[data-regen]");
      if (rg) { regenerate(); return; }
      const ed = e.target.closest("[data-edit]");
      if (ed) { editMessage(+ed.dataset.edit); return; }
      // Click a sentence while it's being read (or Alt+click any time) to read from there.
      const bub = e.target.closest(".msg.assistant .bubble");
      if (bub && !e.target.closest("button, a, pre, .codeblock") && !String(window.getSelection() || "")) {
        const idx = +bub.closest("[data-msgidx]").dataset.msgidx;
        const key = `c-${chat.cur.id || "new"}-${idx}`;
        if (activeReader(key) || e.altKey) { if (jumpRead(key, e.clientX, e.clientY)) return; }
      }
      const sb = e.target.closest("[data-saveaudio]");
      if (sb) {
        const idx = +sb.dataset.saveaudio.split("-").pop();
        const m = chat.cur && chat.cur.messages[idx];
        if (m) saveReplyAudio(sb, m.content, sb.dataset.saveaudio);
        return;
      }
      const rb = e.target.closest("[data-read]");
      if (rb) {
        const idx = +rb.dataset.read.split("-").pop();
        const m = chat.cur && chat.cur.messages[idx];
        if (m) readMessage(rb.dataset.read, m.content);
        return;
      }
      const b = e.target.closest("[data-copy]");
      if (b) { navigator.clipboard.writeText(b.closest(".codeblock").querySelector("pre").textContent); b.textContent = "Copied"; setTimeout(() => (b.textContent = "Copy"), 1500); }
      const sg = e.target.closest("[data-suggest]");
      if (sg) { $("#chatIn").value = sg.dataset.suggest; sendChat(); }
    });
    watchChatScroll();
    await Promise.all([loadChats(), loadChars()]);
    // Reopen the chat you had open last time (or the newest one), scrolled to the end.
    if (!chat.cur && chat.list.length) {
      const saved = localStorage.getItem("chatOpen");
      const pick = chat.list.find((c) => c.id === saved) || chat.list[0];
      await openChat(pick.id);
    }
    refreshVoiceInfo();
    setInterval(() => { if ($("#chatVoice") && !document.hidden && document.querySelector(".chat")?.offsetParent) refreshVoiceInfo(); }, 20000);
  }
  updateChatModels();
  drawVoicePicker();
  drawCharPicker();
  drawCast();
  drawChatList();
  drawChat();
  scrollChatEnd();
  warmVoice();
}

// Open a saved chat and jump to its newest message.
async function openChat(id) {
  SFX.toggle(false);
  const c = await act("chat-get", { id });
  if (!c) { localStorage.removeItem("chatOpen"); return; }
  chat.cur = c;
  if (c.model) chat.model = c.model;
  try { localStorage.setItem("chatOpen", c.id); } catch {}
  updateChatModels(); drawCharPicker(); drawVoicePicker(); drawCast(); drawChatList(); drawChat(); scrollChatEnd();
  warmVoice();
}

// Scroll to the bottom once the page has laid out (and again after late layout like code highlighting).
function scrollChatEnd() {
  chat.stick = true;
  chatToBottom();
  requestAnimationFrame(() => { chatToBottom(); setTimeout(() => chat.stick && chatToBottom(), 150); });
}

function drawChatList() {
  const box = $("#chatItems");
  if (!box) return;
  const item = (c, snip) => `<div class="chat-item ${chat.cur && chat.cur.id === c.id ? "on" : ""}" data-id="${esc(c.id)}"><span class="t">${c.character && charById(c.character) ? esc(charById(c.character).emoji || "🎭") + " " : ""}${esc(c.title || "Untitled")}${snip ? `<span class="snip">${esc(snip)}</span>` : ""}</span><button class="x" data-ren="${esc(c.id)}" title="Rename">✎</button><button class="x" data-del="${esc(c.id)}" title="Delete">✕</button></div>`;
  if (chat.hits) {
    box.innerHTML = chat.hits.length ? `<div class="small faint" style="padding:4px 10px">${chat.hits.length} chat${chat.hits.length > 1 ? "s" : ""} found</div>` + chat.hits.map((h) => item(h, h.snippet)).join("")
      : `<div class="small faint" style="padding:8px 10px">No chats mention "${esc(chat.search)}".</div>`;
  } else box.innerHTML = chat.list.length ? chat.list.map((c) => item(c)).join("")
    : `<div class="small faint" style="padding:8px 10px">Your chats will appear here.</div>`;
  box.querySelectorAll("[data-ren]").forEach((b) => (b.onclick = (e) => { e.stopPropagation(); const c = chat.list.find((x) => x.id === b.dataset.ren); renameChat(b.dataset.ren, c ? c.title : ""); }));
  box.querySelectorAll(".chat-item").forEach((it) => (it.onclick = async (e) => {
    if (e.target.closest("[data-del], [data-ren]")) return;
    if (chat.streaming) return;
    stopReading();
    await openChat(it.dataset.id);
  }));
  box.querySelectorAll("[data-del]").forEach((b) => (b.onclick = async () => {
    if (!(await confirmBox("Delete this chat?", "This can't be undone.", "Delete", true))) return;
    await act("chat-delete", { id: b.dataset.del });
    if (chat.cur && chat.cur.id === b.dataset.del) { chat.cur = null; localStorage.removeItem("chatOpen"); }
    await loadChats(); drawChatList(); drawChat();
  }));
}

// ----- live thinking (like Claude: "Thinking… 7s" while it reasons, then "Thought for 12s") -----
const thinkOpen = {}; // block id -> true/false once the user has clicked it
function fmtSecs(ms) {
  const s = Math.max(1, Math.round(ms / 1000));
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
}
function thinkHTML(m, live, key) {
  const hasThink = !!(m.thinking && m.thinking.trim());
  const answering = !!(m.content && m.content.trim());
  if (live && !hasThink && !answering) {
    // Nothing streamed yet: the model is reading the conversation (or thinking silently).
    const since = m.started || Date.now();
    const hint = m.noThink ? `<span class="faint"> · this model doesn't share its reasoning</span>` : "";
    return `<div class="think-block waiting"><div class="think-head"><span class="think-dot"></span><span class="think-label"><span data-since="${since}" data-pre="Reading and planning… ">Reading and planning…</span>${hint}</span></div></div>`;
  }
  if (!hasThink) return "";
  const thinkingNow = live && !answering && !m.thinkMs;
  const open = key in thinkOpen ? thinkOpen[key] : thinkingNow;
  const label = thinkingNow
    ? `<span data-since="${m.thinkStart || m.started || Date.now()}" data-pre="Thinking… ">Thinking…</span>`
    : m.thinkMs ? `Thought for ${fmtSecs(m.thinkMs)}` : "Thought process";
  const text = m.thinking.trim();
  const preview = thinkingNow ? "" : `<span class="think-preview">${esc(lastLine(text))}</span>`;
  return `<div class="think-block ${thinkingNow ? "live" : "done"} ${open ? "open" : ""}" data-think="${esc(key)}">
    <button class="think-head" type="button"><span class="think-dot"></span><span class="think-label">${label}</span>${open ? "" : preview}<span class="think-chev">›</span></button>
    <div class="think-body"><div class="think-text">${esc(text)}${thinkingNow ? '<span class="think-caret"></span>' : ""}</div></div></div>`;
}
function lastLine(t) {
  const lines = t.split(/\n+/).map((x) => x.trim()).filter(Boolean);
  const l = lines.length ? lines[lines.length - 1] : "";
  return l.length > 90 ? l.slice(0, 90) + "…" : l;
}
// Keep live thinking scrolled to its newest line, and tick the timers.
function afterThinkRender(root) {
  root.querySelectorAll(".think-block.live .think-body").forEach((b) => { b.scrollTop = b.scrollHeight; b.classList.toggle("overflow", b.scrollHeight > b.clientHeight + 4); });
  tickTimers(root);
}
function tickTimers(root) {
  (root || document).querySelectorAll("[data-since]").forEach((el) => {
    const t = Math.max(0, Date.now() - +el.dataset.since);
    el.textContent = (el.dataset.pre || "") + (t >= 1000 ? fmtSecs(t) : "");
  });
}
setInterval(() => tickTimers(), 500);
document.addEventListener("click", async (e) => {
  const ln = e.target.closest("a[data-link]");
  if (ln) {
    e.preventDefault();
    const u = ln.dataset.link;
    if (/^https?:\/\/(localhost|127\.0\.0\.1)(:\d+)?(\/|$)/.test(u)) return act("open-local-url", { url: u });
    if (await confirmBox("Open this link in your browser?", u, "Open")) act("open-link", { url: u });
    return;
  }
  const h = e.target.closest(".think-head");
  if (!h || !h.closest("[data-think]")) return;
  const blk = h.closest("[data-think]");
  const key = blk.dataset.think;
  const open = !blk.classList.contains("open");
  thinkOpen[key] = open;
  blk.classList.toggle("open", open);
  const pv = blk.querySelector(".think-preview");
  if (pv) pv.hidden = open;
});

// ----- Read aloud: Windows voices, or your own cloned voices from Mynah -----
const voice = {
  sel: localStorage.getItem("voiceSel") || "",          // default for new chats: "" (off) | "win:<name>" | "mynah:<name>"
  auto: localStorage.getItem("voiceAuto") === "1",       // read new replies as they arrive
  style: localStorage.getItem("voiceStyle") || "Normal", // Mynah speaking style
  speed: +(localStorage.getItem("voiceSpeed") || 1),
  micSend: localStorage.getItem("micSend") !== "0",     // send what you say right away
  info: null, winVoices: [], reader: null, starting: false, hl: null,
};
function saveVoice() {
  try {
    localStorage.setItem("voiceSel", voice.sel); localStorage.setItem("voiceAuto", voice.auto ? "1" : "0");
    localStorage.setItem("voiceStyle", voice.style); localStorage.setItem("voiceSpeed", String(voice.speed));
    localStorage.setItem("micSend", voice.micSend ? "1" : "0");
  } catch {}
}
function loadWinVoices() {
  if (!window.speechSynthesis) return;
  voice.winVoices = speechSynthesis.getVoices().filter((v) => v.localService !== false || /microsoft/i.test(v.name));
}
if (window.speechSynthesis) { loadWinVoices(); speechSynthesis.onvoiceschanged = () => { loadWinVoices(); drawVoicePicker(); }; }
async function refreshVoiceInfo() { try { voice.info = await api("/api/action", { action: "voice-info" }); } catch { voice.info = null; } drawVoicePicker(); return voice.info; }
function mynahVoices() { const i = voice.info; return i ? (i.running && i.mynah ? i.mynah.voices : i.folderVoice) || [] : []; }

// The voice for the open chat: its own voice, else its character's, else the default.
function currentVoice() {
  if (chat.cur && chat.cur.voice) return chat.cur.voice;
  const ch = charById((chat.cur && chat.cur.character) || chat.char);
  if (ch && ch.voice) return ch.voice;
  return voice.sel;
}
function warmVoice(sel) {
  sel = sel || currentVoice();
  if (sel && sel.startsWith("mynah:") && voice.info && voice.info.running)
    api("/api/action", { action: "voice-warm", voice: sel.slice(6), style: voice.style }).catch(() => {});
}

// Plain words to say: no code, no markdown symbols.
function speakable(mdText) {
  let t = mdText || "";
  if (tagsActive()) t = actionsToTags(t);     // *laughs* -> [laugh], so Turbo (or the Sound board) really laughs
  if (muteActions()) t = stripActions(t);
  const fences = (t.match(/```/g) || []).length;
  if (fences % 2) t = t.slice(0, t.lastIndexOf("```"));         // a code block still streaming in
  t = t.replace(/```[\s\S]*?```/g, " (code shown on screen.) ")
    .replace(/^[ \t]*\|.*\|[ \t]*$/gm, " ")                              // tables
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " ")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/^[ \t]{0,3}#{1,6}[ \t]+(.*)$/gm, "$1.")
    .replace(/^[ \t]*(?:[-*+]|\d+[.)])[ \t]+/gm, "")
    .replace(/^[ \t]*>[ \t]?/gm, "")
    .replace(/(\*\*|__|\*|_|~~)(?=\S)([^*_~\n]+?)\1/g, "$2")
    .replace(/https?:\/\/\S+/g, "a link")
    .replace(/[#*_~>|]/g, " ")
    .replace(/[\p{Extended_Pictographic}\u200d\ufe0f]/gu, "");
  // Each line (list item, heading, short line) gets its own little stop instead of running into the next.
  t = t.split("\n").map((l) => l.replace(/[ \t]+/g, " ").trim()).map((l) => (l && !/[.!?…:;,"')\]]$/.test(l) ? l + "." : l)).join("\n");
  // Blank lines = new paragraph (a longer pause); single line breaks just join.
  return t.replace(/\n\s*\n/g, "\uE000").replace(/\s+/g, " ").replace(/\s*\uE000[\s\uE000]*/g, "\n\n").trim();
}
const SENT_RE = /[^.!?…]+(?:[.!?…]+["')\]]*|$)/g;
// Words whose full stop doesn't end the sentence ("Dr. Smith", "e.g. this").
const ABBR_END = /(?:^|[\s(])(?:mr|mrs|ms|dr|prof|st|jr|sr|vs|e\.g|i\.e|approx|no|fig|u\.s|u\.k|a\.m|p\.m|[a-z])\.$/i;
// Split into sentences, without cutting "3.5", "Dr. Smith", "e.g. this" or "wait... what".
function sentences(text) {
  const out = [];
  for (const s of String(text || "").match(SENT_RE) || []) {
    const prev = out[out.length - 1], next = s.trimStart();
    if (prev && ((/\d\.$/.test(prev) && /^\d/.test(s)) || ABBR_END.test(prev.trimEnd()) || /^[a-z0-9,;:)]/.test(next))) out[out.length - 1] = prev + s;
    else out.push(s);
  }
  return out.map((x) => x.trim()).filter(Boolean);
}
// Sentences grouped into pieces of up to ~220 characters. The first piece is a
// single sentence, so speaking starts as soon as possible (but very short ones like
// "Sure!" are joined to the next, which sounds much more natural).
// A piece ending a paragraph ends in "\n", for a longer pause after it.
function speechPieces(text, final) {
  const paras = String(text || "").split(/\n{2,}/);
  const out = [];
  paras.forEach((para, pi) => {
    let done = sentences(para);
    const lastPara = pi === paras.length - 1;
    if (!final && lastPara && done.length && !/[.!?…]["')\]]*$/.test(done[done.length - 1])) done = done.slice(0, -1);
    let first = true;
    for (const s of done) {
      const last = out[out.length - 1];
      const joinable = last !== undefined && !first && !last.endsWith("\n");
      if (joinable && (last.length < 28 || (out.length > 1 && last.length + s.length < 220))) out[out.length - 1] += " " + s;
      else out.push(s);
      first = false;
    }
    if (!lastPara && out.length && done.length) out[out.length - 1] += "\n";
  });
  return out;
}
// How long to wait after a piece before the next one, like a person reading aloud.
// (Mynah already leaves ~0.1 s around each clip.)
function pauseAfter(it, next) {
  const t = String(it.text || "");
  let p = /…["')\]]*\s*$/.test(t) ? 0.38 : /\?["')\]]*\s*$/.test(t) ? 0.26 : /[.!]["')\]]*\s*$/.test(t) ? 0.18 : /[:;]\s*$/.test(t) ? 0.16 : 0.08;
  if (/\n$/.test(t)) p += 0.25;                                  // end of a paragraph
  if (next && next.sel !== it.sel) p += 0.15;                     // someone else speaks next
  return Math.max(0, p / Math.max(0.5, voice.speed || 1));
}

// ----- following along: highlight the sentence being read -----
const canHighlight = !!(window.CSS && CSS.highlights && window.Highlight);
function bubbleFor(key) {
  const idx = +String(key).split("-").pop();
  return document.querySelector(`#chatMsgs [data-msgidx="${idx}"] .bubble`);
}
// Letters and digits of the visible text (not code), with where each one is.
function textMap(bubble) {
  const map = []; let norm = "";
  const w = document.createTreeWalker(bubble, NodeFilter.SHOW_TEXT, { acceptNode: (n) => n.parentElement.closest("pre, .codeblock-head, button, textarea, .who, .snd, .mood") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT });
  for (let n = w.nextNode(); n; n = w.nextNode()) {
    const t = n.data;
    for (let i = 0; i < t.length; i++) {
      const c = t[i];
      if (/[\p{L}\p{N}]/u.test(c)) { norm += c.toLowerCase(); map.push([n, i]); }
    }
  }
  return { norm, map };
}
const normText = (t) => (String(t).replace(SOUND_RE, " ").match(/[\p{L}\p{N}]/gu) || []).join("").toLowerCase();
function locate(bubble, text, from) {
  const { norm, map } = textMap(bubble);
  const want = normText(text);
  if (!want || !norm) return null;
  const head = want.slice(0, 24);
  let start = norm.indexOf(head, from || 0);
  if (start < 0) start = norm.indexOf(head);
  if (start < 0) return null;
  let end = start + want.length - 1;
  const tail = want.slice(-12);
  const t = norm.indexOf(tail, start + Math.max(0, want.length - 40));
  if (t >= 0 && t - start < want.length + 40) end = t + tail.length - 1;
  end = Math.min(end, map.length - 1);
  const r = document.createRange();
  r.setStart(map[start][0], map[start][1]);
  r.setEnd(map[end][0], map[end][1] + 1);
  return { range: r, pos: start };
}
function highlightPiece(key, text) {
  voice.hl = text ? { key, text, pos: voice.hl && voice.hl.key === key ? voice.hl.pos : 0 } : null;
  applyHighlight();
}
function applyHighlight() {
  if (!canHighlight) return;
  CSS.highlights.delete("reading");
  const h = voice.hl;
  if (!h) return;
  if (h.text === "(code shown on screen.)") return;
  const b = bubbleFor(h.key);
  if (!b) return;
  const f = locate(b, h.text, h.pos);
  if (!f) return;
  h.pos = f.pos;
  CSS.highlights.set("reading", new Highlight(f.range));
}
// Pieces to read, straight from what's on screen (so clicking can jump to them).
function domPieces(bubble) {
  const sel = "p, li, h1, h2, h3, h4, h5, h6, td, th, .codeblock";
  let blocks = [...bubble.querySelectorAll(sel)].filter((el) => el.classList.contains("codeblock") || (!el.querySelector(sel) && !el.closest(".codeblock")));
  if (!blocks.length) blocks = [bubble];
  const out = [];
  for (const el of blocks) {
    if (el.classList.contains("codeblock")) { out.push({ text: "(code shown on screen.)", el }); continue; }
    const text = elText(el).replace(/\s+/g, " ").trim();
    if (!text) continue;
    for (const s of sentences(text)) {
      const last = out[out.length - 1];
      if (last && last.el === el && (last.text.length < 28 || (out.length > 1 && last.text.length + s.length < 220))) last.text += " " + s;
      else out.push({ text: s, el });
    }
    const last = out[out.length - 1];
    if (last && last.el === el && /^(P|H\d)$/.test(el.tagName)) last.text += "\n";
  }
  return out;
}

// Which pieces need making ahead of time (anything not spoken by speechSynthesis).
function needsFetch(it) {
  if (it.sfx) return true;
  if (!it.sel) return false;
  return it.sel.startsWith("mynah:") || (it.sel.startsWith("win:") && !!it.fx && !voice.winWavBroken);
}
function fetchPiece(it) {
  const toAudio = (blob) => { const url = URL.createObjectURL(blob), a = new Audio(); a.preload = "auto"; a.src = url; return { url, audio: a }; };
  const fail = async (r, m) => { if (!r.ok) { try { m = (await r.json()).error || m; } catch {} throw new Error(m); } return r.blob(); };
  const hdr = { "X-AICM-Token": TOKEN, "Content-Type": "application/json" };
  // A voice effect is rendered ahead of time, so the line plays the instant the last one ends.
  const done = (p) => (it.fx ? p.then((b) => b.arrayBuffer()).then((ab) => SFX.renderVoice(ab, it.fx)).then((data) => ({ data })) : p.then(toAudio));
  if (it.sfx) it.p = SFX.chatClip(it.sfx, it.sel, it.fx).then((data) => ({ data }));
  else if (it.sel.startsWith("win:"))
    it.p = done(fetch("/api/voice/win-wav", { method: "POST", headers: hdr, body: JSON.stringify({ text: stripSoundTags(it.text), voice: it.sel.slice(4), speed: voice.speed }) })
      .then((r) => fail(r, "Windows couldn't speak.")));
  else
    it.p = done(fetch("/api/voice/speak", { method: "POST", headers: hdr, body: JSON.stringify({ text: it.text, voice: it.sel.slice(6), style: it.style || voice.style, speed: voice.speed }) })
      .then((r) => fail(r, "Mynah couldn't speak.")));
  it.p.catch(() => {});
}
// Split a piece into spoken text and sounds the Sound board plays: game sounds like
// [grunt], and every sound tag when the voice can't make it itself (not Turbo).
function boardPieces(it) {
  it.fx = it.sfx ? it.fx : SFX.fxForItem(it);
  if (!SFX.gameSoundsOn() || !new RegExp(SOUND_RE.source, "i").test(it.text)) return [it];
  const turbo = it.sel && it.sel.startsWith("mynah:") && soundsLive();
  const out = [];
  let text = "";
  const flush = () => { if (/[\p{L}\p{N}]/u.test(text)) out.push({ ...it, text: text.trim() + (/\n$/.test(text) ? "\n" : "") }); text = ""; };
  for (const part of it.text.split(/(\[[^\]\n]{1,30}\])/)) {
    const tag = (part.match(/^\[([^\]]+)\]$/) || [])[1];
    const t = tag && tag.toLowerCase();
    if (t && SFX.TAGS[t] && !(turbo && SOUND_TAGS_TURBO.includes(t))) { flush(); out.push({ text: "", sel: it.sel, who: it.who, sfx: t, fx: it.fx }); }
    else text += part;
  }
  flush();
  return out.length ? out : [it];
}

class Reader {
  // sel: the voice to use for anything without its own. In scenes (group chats) each piece carries its own voice.
  constructor(sel, onEnd) {
    this.sel = sel; this.onEnd = onEnd; this.items = []; this.taken = 0; this.final = false;
    this.stopped = false; this.playing = false; this.audio = null; this.text = ""; this.ends = [];
  }
  // Give it the reply so far; it speaks each finished sentence once.
  feed(mdText, final) {
    if (this.stopped) return;
    let pieces;
    if (this.scene) {
      // "[Name] line" scenes: every line in its speaker's voice.
      const segs = parseScene(mdText);
      pieces = [];
      segs.forEach((g, i) => {
        const lastSeg = i === segs.length - 1;
        for (const t of speechPieces(speakable(g.text), final || !lastSeg)) pieces.push({ text: t, sel: voiceForName(g.name) || this.sel, style: moodStyle(g.mood), who: g.name });
      });
    } else {
      this.text = speakable(mdText);
      pieces = speechPieces(this.text, final).map((t) => ({ text: t, sel: this.sel }));
    }
    // While streaming, only hand over pieces that can't grow any more.
    const ready = final ? pieces : pieces.slice(0, -1);
    for (let i = this.taken; i < ready.length; i++) this.items.push(...boardPieces(ready[i]));
    this.taken = Math.max(this.taken, ready.length);
    this.final = final;
    this.pump();
  }
  // Read a ready-made list of pieces (strings, or {text, sel}).
  feedPieces(list) { this.items.push(...list.flatMap((x) => boardPieces(typeof x === "string" ? { text: x, sel: this.sel } : x))); this.final = true; this.pump(); }
  stop() {
    this.stopped = true; this.items = []; clearTimeout(this.gapT);
    if (this.audio) { this.audio.pause(); this.audio = null; }
    if (window.speechSynthesis) speechSynthesis.cancel();
    this.finish();
  }
  finish() {
    if (this.ended) return;
    this.ended = true;
    if (voice.hl && voice.hl.key === this.key) highlightPiece(null);
    this.onEnd && this.onEnd(this);
    for (const f of this.ends.splice(0)) { try { f(); } catch (e) { console.error(e); } }
    if (!this.stopped && this.afterEnd) this.afterEnd();
  }
  pump() {
    if (this.gate && !this.gateOpen) { if (!this.gateWait) this.gateWait = this.gate.then((ok) => { this.gateOpen = ok; if (ok) this.pump(); }); return; }
    this.prefetch();   // get Mynah working on the next lines (even while someone else is still talking)
    if (this.blockedBy && !this.blockedBy.ended) return;
    if (!this.playing) this.playNext();
  }
  prefetch() {
    // Make the next two pieces (Mynah lines, Sound board sounds…) while the current one plays.
    let ahead = 0;
    for (const it of this.items) {
      if (ahead >= 2) break;
      if (!needsFetch(it)) continue;
      ahead++;
      if (!it.p) fetchPiece(it);
    }
  }
  async playNext() {
    if (this.stopped || (this.blockedBy && !this.blockedBy.ended) || (this.gate && !this.gateOpen)) return;
    if (!this.items.length) { if (this.final) this.finish(); return; }
    this.playing = true;
    const it = this.items.shift();
    const next = (gap) => {
      this.audio = null;
      const go = () => { this.playing = false; this.playNext(); };
      if (gap > 0.01 && !this.stopped) { clearTimeout(this.gapT); this.gapT = setTimeout(go, gap * 1000); } else go();
    };
    if (!it.sel && !it.sfx) return next();
    if (it.sfx) {
      // A sound from the Sound board ([grunt], [yell]…).
      if (!it.p) fetchPiece(it);
      let d;
      try { d = (await it.p).data; } catch (e) { console.error(e); return next(); }
      if (this.stopped) return;
      this.audio = SFX.playData(d, () => next(0.1), true);
      return;
    }
    if (it.sel.startsWith("win:") && it.fx && !voice.winWavBroken) {
      if (!it.p) fetchPiece(it);
      try { await it.p; }
      catch (e) {
        // Windows couldn't make a file of the voice: read it plainly instead.
        voice.winWavBroken = true; it.p = null;
        toast("Voice effects with this Windows voice didn't work, so it reads without them. " + (e.message || ""), true);
      }
    }
    if (it.sel.startsWith("win:") && !it.p) {
      if (!window.speechSynthesis) return next();
      const plain = stripSoundTags(it.text).trim();
      if (!plain) return next();
      const u = new SpeechSynthesisUtterance(plain);
      const v = voice.winVoices.find((x) => x.name === it.sel.slice(4));
      if (v) u.voice = v;
      // Windows voices can't act, but pitch and pace hint at the mood.
      const tweak = { Calm: [0.92, 0.95], Expressive: [1.05, 1.08], "Very dramatic": [1.1, 1.15] }[it.style] || [1, 1];
      u.rate = voice.speed * tweak[0]; u.pitch = tweak[1];
      u.onstart = () => highlightPiece(this.key, it.text);
      u.onend = u.onerror = () => next(0.05);
      speechSynthesis.speak(u);
      return;
    }
    this.prefetch();
    let got;
    try { got = await it.p; }
    catch (e) { toast(e.message, true); this.stop(); return; }
    if (this.stopped) { if (got.url) URL.revokeObjectURL(got.url); return; }
    if (got.data) {   // through a voice effect
      highlightPiece(this.key, it.text);
      this.audio = SFX.playData(got.data, () => next(pauseAfter(it, this.items[0])), true);
      this.prefetch();
      return;
    }
    const url = got.url;
    this.audio = got.audio;
    let fin = false;
    const done = () => { if (fin) return; fin = true; URL.revokeObjectURL(url); next(pauseAfter(it, this.items[0])); };
    this.audio.onended = done; this.audio.onerror = done;
    this.prefetch();
    highlightPiece(this.key, it.text);
    this.audio.play().catch(done);
  }
}

// ----- scenes: one reply with lines like "[Name] text" for several characters -----
const SCENE = "__scene__";
// Moods a scene line can carry ("[Jack, angry] …"), and how each one is spoken.
const MOODS = {
  Calm: ["calm", "soft", "softly", "quiet", "quietly", "whisper", "whispers", "whispering", "gentle", "gently", "sad", "sadly", "tired", "sleepy", "relaxed", "bored", "serious", "thoughtful", "sighing"],
  Expressive: ["happy", "cheerful", "excited", "surprised", "curious", "sarcastic", "nervous", "worried", "scared", "angry", "annoyed", "laughing", "playful", "proud", "confused", "teasing", "warm", "amused"],
  "Very dramatic": ["shouting", "shouts", "yelling", "screaming", "furious", "terrified", "crying", "sobbing", "panicked", "ecstatic", "dramatic", "desperate", "outraged", "triumphant", "hysterical"],
};
const MOOD_EMOJI = { angry: "😠", furious: "😡", sad: "😢", crying: "😭", sobbing: "😭", happy: "😊", excited: "🤩", surprised: "😮", scared: "😨", terrified: "😱", whispering: "🤫", whisper: "🤫", calm: "😌", tired: "😴", sarcastic: "😏", curious: "🤔", nervous: "😬", laughing: "😂", shouting: "📢", yelling: "📢" };
function moodStyle(mood) {
  const m = String(mood || "").toLowerCase().trim();
  if (!m) return "";
  for (const [style, list] of Object.entries(MOODS)) if (list.some((w) => m === w || m.startsWith(w + " ") || m.includes(w))) return style;
  return "";
}
// Split a scene reply into {name, mood, text} lines. Also understands "Name: text" for names in the chat.
function parseScene(text) {
  const names = castOf().map(nameOf);
  const known = (n) => names.find((x) => x.toLowerCase() === n.trim().toLowerCase());
  const out = [];
  let cur = null;
  for (const raw of String(text || "").split("\n")) {
    let m = raw.match(/^\s*(?:\*\*)?\[([^\]\n]{1,60})\](?:\*\*)?\s*:?\s*(.*)$/);
    if (!m) { const k = raw.match(/^\s*\**([^:*\n]{1,40}?)\**\s*:\s+(.*)$/); if (k && known(k[1])) m = k; }
    if (m && SOUND_TAGS.includes(m[1].trim().toLowerCase()) && !known(m[1])) m = null;   // "[laugh] …" is a sound, not a speaker
    if (m) {
      // "[Name, mood]" or "[Name (mood)]"
      const tag = m[1].trim();
      const mm = tag.match(/^(.+?)\s*(?:,|\(|—|-\s)\s*([^)]*)\)?$/);
      let name = tag, mood = "";
      if (mm && (known(mm[1]) || !known(tag))) { name = mm[1].trim(); mood = mm[2].trim().toLowerCase(); }
      cur = { name: known(name) || name, mood, text: m[2] }; out.push(cur); continue;
    }
    if (!cur) { if (!raw.trim()) continue; cur = { name: names[0] || "Assistant", text: "" }; out.push(cur); }
    cur.text += (cur.text ? "\n" : "") + raw;
  }
  for (const g of out) g.text = g.text.replace(/\s+$/, "");
  return out.filter((g) => g.text.trim() || out.length === 1);
}
function idForName(name) { return castOf().find((id) => nameOf(id).toLowerCase() === String(name).toLowerCase()); }
function voiceForName(name) { const id = idForName(name); return id !== undefined ? voiceForChar(id) : ""; }
function sceneHTML(m) {
  const segs = parseScene(m.content || "");
  return segs.map((g) => {
    const id = idForName(g.name);
    const mood = g.mood ? `<span class="mood" title="Said ${esc(g.mood)}${moodStyle(g.mood) ? " (" + moodStyle(g.mood).toLowerCase() + " voice)" : ""}">${MOOD_EMOJI[g.mood] ? MOOD_EMOJI[g.mood] + " " : ""}${esc(g.mood)}</span>` : "";
    return `<div class="scene-line" data-speaker="${esc(g.name)}" data-mood="${esc(g.mood || "")}"><div class="who">${esc(id !== undefined ? emojiOf(id) : "🎭")} ${esc(g.name)} ${mood}</div><div class="line-text">${soundChips(md(shownText(g.text)))}</div></div>`;
  }).join("");
}

function mynahFailed(why) {
  modal(`<h2>Mynah's voice didn't start</h2><p>${esc(why)}</p>
    <p class="small">Its log has the details. You can also switch the voice engine back to Chatterbox in Settings → Voice, or open Mynah itself to see what's wrong.</p>
    <div class="actions"><button class="btn" id="mMyLog">Open Mynah's log</button><button class="btn" id="mMySet">Settings → Voice</button><button class="btn primary" data-close>OK</button></div>`, (close) => {
    $("#mMyLog").onclick = () => act("mynah-log");
    $("#mMySet").onclick = () => { close(); go("settings"); };
  });
}
// Make sure Mynah is running (starts it in the background if needed).
let mynahWait = null, mynahFailedAt = 0;
function ensureMynah(why) {
  if (Date.now() - mynahFailedAt < 15000) return Promise.resolve(false);   // just failed: don't try (and complain) again at once
  if (!mynahWait) mynahWait = ensureMynahNow(why).then((ok) => { if (!ok) mynahFailedAt = Date.now(); return ok; }).finally(() => { mynahWait = null; });
  return mynahWait;
}
async function ensureMynahNow(why) {
  let i = await refreshVoiceInfo();
  if (i && i.running && i.mynah.ready) return true;
  if (!i || (!i.running && !i.canStart)) {
    toast(i && i.tooOld ? "Mynah needs an update: Settings → Voice → Update Mynah" : `Mynah isn't running${why ? " (" + why + ")" : ""}. Open Mynah, or set it up in Settings → Voice`, true);
    return false;
  }
  if (!i.running) { try { await api("/api/action", { action: "mynah-start" }); } catch (e) { toast(e.message || String(e), true); return false; } }
  voice.starting = true; drawVoicePicker();
  toast("Starting Mynah's voice engine… the first time can take a minute");
  let lastStage = "", gone = 0;
  // Up to 3 minutes, or 30 while it's downloading something.
  for (let t = 0; t < 1800; t++) {
    await new Promise((r) => setTimeout(r, 1000));
    i = await refreshVoiceInfo();
    const m = i && i.running ? i.mynah : null;
    if (m && m.ready) {
      voice.starting = false; drawVoicePicker();
      if (m.error) toast("Mynah: " + m.error, true);
      return true;
    }
    if (m && m.error && !m.stage) { voice.starting = false; drawVoicePicker(); mynahFailed(m.error); return false; }
    if (m && m.stage && m.stage !== lastStage) { lastStage = m.stage; toast("Mynah: " + m.stage); }
    if (!m) { if (++gone > 25) break; } else gone = 0;   // it stopped (crashed) while starting
    if (t >= 180 && !(m && /download/i.test(m.stage || ""))) break;
  }
  voice.starting = false; drawVoicePicker();
  mynahFailed(gone > 25 ? "Mynah closed while starting." : "Mynah didn't start in time.");
  return false;
}
const readyOnce = {};
function voiceReadyOnce(sel) {
  if (!readyOnce[sel]) readyOnce[sel] = voiceReady(sel).finally(() => setTimeout(() => delete readyOnce[sel], 2000));
  return readyOnce[sel];
}
// Make sure the chosen voice can speak.
async function voiceReady(sel) {
  sel = sel || currentVoice();
  if (!sel) { toast("Pick a voice first (the 🔈 menu at the top of the chat)", true); return false; }
  if (sel.startsWith("win:")) return !!window.speechSynthesis;
  return ensureMynah();
}
voice.chain = [];  // readers waiting their turn (group chats: one per character reply)
function activeReader(key) { return voice.chain.find((r) => r.key === key && !r.ended); }
function stopReading() {
  const all = voice.chain.splice(0);
  for (const r of all) r.stop();
  voice.reader = null; highlightPiece(null); markReading();
}
// queued: wait for whatever is reading now to finish, instead of stopping it.
function newReader(key, sel, queued) {
  const prev = voice.chain.filter((r) => !r.ended).pop();
  if (!queued) stopReading();
  const r = new Reader(sel || currentVoice(), (rd) => {
    voice.chain = voice.chain.filter((x) => x !== rd);
    if (voice.reader === rd) voice.reader = voice.chain[voice.chain.length - 1] || null;
    markReading();
  });
  r.key = key;
  if (queued && prev) { r.blockedBy = prev; prev.ends.push(() => { r.blockedBy = null; r.pump(); }); }
  voice.chain.push(r); voice.reader = r; markReading();
  return r;
}
// In a scene, the voice of whoever says this line.
function pieceVoice(el, fallback) {
  const line = el && el.closest && el.closest(".scene-line");
  return (line && voiceForName(line.dataset.speaker)) || fallback;
}
// Pieces to read straight from a message's text (actions removed when asked).
function mdPieces(m, sel) {
  if (m.scene) {
    const out = [];
    for (const g of parseScene(m.content)) for (const t of speechPieces(speakable(g.text), true)) out.push({ text: t, sel: voiceForName(g.name) || sel, style: moodStyle(g.mood), who: g.name });
    return out;
  }
  return speechPieces(speakable(m.content), true).map((t) => ({ text: t, sel }));
}
function voiceForKey(key) {
  const m = chat.cur && chat.cur.messages[+String(key).split("-").pop()];
  if (m && m.scene) return voiceForChar(castOf()[0]) || currentVoice();
  return m && isGroup() && m.char !== undefined ? voiceForChar(m.char || "") : currentVoice();
}
async function readMessage(key, text, startAt) {
  if (startAt === undefined && activeReader(key)) { stopReading(); return; }
  const sel = voiceForKey(key);
  if (!(await voiceReady(sel))) return;
  const b = bubbleFor(key);
  let pieces = b ? domPieces(b).map((p) => { const line = p.el.closest && p.el.closest(".scene-line"); return { text: p.text, sel: pieceVoice(p.el, sel), style: line ? moodStyle(line.dataset.mood) : "", who: line ? line.dataset.speaker : undefined }; }) : speechPieces(speakable(text), true);
  if (muteActions()) {
    // Read from the message itself (with the actions taken out), not from the screen.
    const m = chat.cur && chat.cur.messages[+String(key).split("-").pop()];
    const target = startAt && pieces[startAt] ? normText(pieces[startAt].text).slice(0, 20) : "";
    pieces = m ? mdPieces(m, sel) : pieces;
    startAt = target ? Math.max(0, pieces.findIndex((p) => normText(p.text).includes(target))) : 0;
  }
  voice.hl = null;
  const others = [...new Set(pieces.map((p) => p.sel).filter((v) => v && v !== sel))];
  if (others.length) await Promise.all(others.map(voiceReadyOnce));
  newReader(key, sel).feedPieces(pieces.slice(startAt || 0));
}
// Click a sentence while it's reading (or Alt+click any time) to read from there.
function jumpRead(key, x, y) {
  const b = bubbleFor(key);
  if (!b) return false;
  let node, off;
  if (document.caretPositionFromPoint) { const p = document.caretPositionFromPoint(x, y); if (!p) return false; node = p.offsetNode; off = p.offset; }
  else if (document.caretRangeFromPoint) { const r = document.caretRangeFromPoint(x, y); if (!r) return false; node = r.startContainer; off = r.startOffset; }
  else return false;
  if (!b.contains(node)) return false;
  const pieces = domPieces(b);
  // Find the piece whose text contains the clicked point.
  const el = (node.nodeType === 3 ? node.parentElement : node).closest("p, li, h1, h2, h3, h4, h5, h6, td, th, .codeblock") || b;
  const inEl = pieces.map((p, i) => [p, i]).filter(([p]) => p.el === el);
  if (!inEl.length) return false;
  // Characters before the click inside this block.
  const pre = document.createRange(); pre.setStart(el, 0); pre.setEnd(node, off);
  const before = pre.toString().replace(/\s+/g, " ").trimStart().length;
  let acc = 0, pick = inEl[0][1];
  for (const [p, i] of inEl) { if (before >= acc) pick = i; acc += p.text.length + 1; }
  const m = chat.cur && chat.cur.messages[+String(key).split("-").pop()];
  readMessage(key, m ? m.content : "", pick);
  return true;
}
async function saveReplyAudio(btn, text, key) {
  const sel = key ? voiceForKey(key) : currentVoice();
  if (!sel) return toast("Pick a voice first (the 🔈 menu at the top of the chat)", true);
  const m = key && chat.cur && chat.cur.messages[+String(key).split("-").pop()];
  let pieces, voicesList = null, stylesList = null;
  if (m && m.scene) {
    pieces = []; voicesList = []; stylesList = [];
    for (const g of parseScene(m.content)) for (const t of speechPieces(speakable(g.text), true)) { pieces.push(t); voicesList.push(voiceForName(g.name) || sel); stylesList.push(moodStyle(g.mood)); }
  } else pieces = speechPieces(speakable(text), true);
  if (!pieces.length) return toast("There's nothing to say in that reply", true);
  if (jobFor("voice-save")) return toast("Already saving one. Wait for it to finish.", true);
  const title = (chat.cur && chat.cur.title) || "Chat reply";
  const j = await act("voice-save", { pieces, voices: voicesList, styles: stylesList, voice: sel, style: voice.style, speed: voice.speed, title });
  if (!j) return;
  btn.disabled = true; btn.innerHTML = '<span class="spin"></span> Saving…';
  const t = setInterval(() => {
    const job = JOBS.find((x) => x.id === j.id);
    if (job && job.status === "running") {
      if (job.progress > 0) btn.innerHTML = `<span class="spin"></span> Saving… ${Math.round(job.progress * 100)}%`;
      return;
    }
    if (!job) return;
    clearInterval(t);
    btn.disabled = false; btn.textContent = "💾 Save audio";
    if (job.status === "done") {
      const name = (job.result && job.result.name) || "the file";
      modal(`<h2>Saved</h2><p>${esc(name)} is in your <b>Documents\\AI Chat Audio</b> folder.</p>
        <div class="actions"><button class="btn" id="mOpenAudio">Open folder</button><button class="btn primary" data-close>OK</button></div>`,
        () => { $("#mOpenAudio").onclick = () => act("open-folder", { which: "voice-audio" }); });
    } else if (job.error) toast(job.error, true);
  }, 700);
}
function markReading() {
  document.querySelectorAll("[data-read]").forEach((b) => {
    const on = !!activeReader(b.dataset.read);
    b.textContent = on ? "⏹ Stop" : "🔊 Read aloud"; b.classList.toggle("on", !!on);
  });
}

// ----- talking: 🎤 hold to talk, and hands-free voice chat -----
const talk = { on: false, mic: null, state: "", };
class Mic {
  // autoStop: end by itself after you stop talking. waitForSpeech: don't count silence before you start.
  async start({ autoStop, waitForSpeech, onLevel, onEnd }) {
    this.onEnd = onEnd; this.autoStop = autoStop; this.chunks = []; this.pre = []; this.heard = false;
    this.silence = 0; this.noise = Infinity; this.frames = 0; this.done = false;
    this.stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } });
    this.ctx = new AudioContext();
    const src = this.ctx.createMediaStreamSource(this.stream);
    this.proc = this.ctx.createScriptProcessor(4096, 1, 1);
    src.connect(this.proc); this.proc.connect(this.ctx.destination);
    const frameSec = 4096 / this.ctx.sampleRate;
    this.proc.onaudioprocess = (e) => {
      if (this.done) return;
      const d = new Float32Array(e.inputBuffer.getChannelData(0));
      let sum = 0; for (let i = 0; i < d.length; i++) sum += d[i] * d[i];
      const rms = Math.sqrt(sum / d.length);
      this.frames++;
      // Background noise = the quietest moment so far (so talking straight away doesn't raise the bar).
      this.noise = Math.min(this.noise, Math.max(rms, 0.002));
      const speaking = rms > Math.max(0.015, this.noise * 3);
      onLevel && onLevel(Math.min(1, rms * 12), speaking);
      if (waitForSpeech && !this.heard) {
        this.pre.push(d); if (this.pre.length > 4) this.pre.shift();   // keep ~0.4 s before you start
        if (speaking) { this.heard = true; this.chunks.push(...this.pre); this.pre = []; }
        return;
      }
      if (speaking) { this.heard = true; this.silence = 0; } else this.silence += frameSec;
      this.chunks.push(d);
      const total = this.chunks.length * frameSec;
      if ((this.autoStop && this.heard && this.silence > 1.4) || total > 120) this.finish();
    };
  }
  finish() { if (this.done) return; this.done = true; const r = this.result(); this.close(); this.onEnd && this.onEnd(r); }
  cancel() { this.done = true; this.close(); }
  close() {
    try { this.proc && this.proc.disconnect(); } catch {}
    try { this.stream && this.stream.getTracks().forEach((t) => t.stop()); } catch {}
    try { this.ctx && this.ctx.close(); } catch {}
  }
  // 16 kHz mono 16-bit WAV of what was recorded.
  result() {
    if (!this.heard || !this.chunks.length) return null;
    const rate = this.ctx.sampleRate, n = this.chunks.reduce((a, c) => a + c.length, 0);
    const all = new Float32Array(n); let o = 0; for (const c of this.chunks) { all.set(c, o); o += c.length; }
    const ratio = rate / 16000, outN = Math.floor(n / ratio), pcm = new Int16Array(outN);
    for (let i = 0; i < outN; i++) {
      const a = Math.floor(i * ratio), b = Math.min(n, Math.floor((i + 1) * ratio));
      let s = 0; for (let j = a; j < b; j++) s += all[j];
      const v = Math.max(-1, Math.min(1, s / Math.max(1, b - a)));
      pcm[i] = v < 0 ? v * 32768 : v * 32767;
    }
    const buf = new ArrayBuffer(44 + pcm.length * 2), dv = new DataView(buf);
    const w = (p, s) => { for (let i = 0; i < s.length; i++) dv.setUint8(p + i, s.charCodeAt(i)); };
    w(0, "RIFF"); dv.setUint32(4, 36 + pcm.length * 2, true); w(8, "WAVEfmt "); dv.setUint32(16, 16, true);
    dv.setUint16(20, 1, true); dv.setUint16(22, 1, true); dv.setUint32(24, 16000, true); dv.setUint32(28, 32000, true);
    dv.setUint16(32, 2, true); dv.setUint16(34, 16, true); w(36, "data"); dv.setUint32(40, pcm.length * 2, true);
    new Int16Array(buf, 44).set(pcm);
    return new Blob([buf], { type: "audio/wav" });
  }
}
function setTalkState(state, level) {
  talk.state = state;
  const box = $("#talkState");
  if (!box) return;
  box.hidden = !state;
  const label = { waiting: "🎙 Listening… start talking", recording: "🔴 Listening…", thinking: "✍ Writing down what you said…", hold: "🔴 Recording… let go to send" }[state] || "";
  box.querySelector(".talk-label").textContent = label;
  if (level !== undefined) box.querySelector(".talk-bar i").style.width = Math.round(level * 100) + "%";
  const mb = $("#chatMic"); if (mb) mb.classList.toggle("on", !!state && state !== "thinking");
  const tb = $("#chatTalk"); if (tb) tb.classList.toggle("on", talk.on);
}
async function transcribe(blob) {
  setTalkState("thinking");
  try {
    const r = await fetch("/api/voice/listen", { method: "POST", headers: { "X-AICM-Token": TOKEN, "Content-Type": "audio/wav" }, body: blob });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || "Couldn't understand the recording.");
    return (j.text || "").trim();
  } finally { setTalkState(""); }
}
async function useSpoken(text, auto) {
  if (!text) { toast("Didn't catch that. Try again a little closer to the microphone."); return false; }
  const ta = $("#chatIn");
  ta.value = (ta.value.trim() ? ta.value.trim() + " " : "") + text;
  ta.oninput && ta.oninput();
  if (auto || voice.micSend) { await sendChat(true); return true; }
  ta.focus();
  return false;
}
async function micStart(mode) {
  if (talk.mic) return;
  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) return toast("This window can't use the microphone.", true);
  if (!(await ensureMynah("it turns your speech into text"))) return;
  if (voice.info && !voice.info.canListen && !(voice.info.mynah && (voice.info.mynah.features || []).includes("listen"))) {
    toast("Mynah needs an update to understand speech: Settings → Voice → Update Mynah", true); return;
  }
  warmVoice();
  const mic = new Mic();
  talk.mic = mic;
  try {
    await mic.start({
      autoStop: mode !== "hold", waitForSpeech: mode === "handsfree",
      onLevel: (lv, speaking) => setTalkState(mode === "hold" ? "hold" : mode === "handsfree" && !mic.heard ? "waiting" : "recording", lv),
      onEnd: async (blob) => {
        talk.mic = null; setTalkState("");
        if (!blob) { if (mode === "handsfree" && talk.on) return talkListen(); toast("Didn't hear anything."); return; }
        let text = "";
        try { text = await transcribe(blob); } catch (e) { toast(e.message, true); if (mode === "handsfree") talkStop(); return; }
        const sent = await useSpoken(text, mode === "handsfree");
        if (mode === "handsfree" && talk.on && !sent) talkListen();
      },
    });
    setTalkState(mode === "hold" ? "hold" : mode === "handsfree" ? "waiting" : "recording", 0);
  } catch (e) {
    talk.mic = null; setTalkState("");
    toast(e && e.name === "NotAllowedError" ? "The microphone is blocked. Allow it for this app (the camera/mic icon in the address area, or Windows Settings → Privacy → Microphone)." : "Couldn't use the microphone: " + (e.message || e), true);
    if (mode === "handsfree") talkStop();
  }
}
function micStop(send) { const m = talk.mic; if (!m) return; if (send) m.finish(); else { m.cancel(); talk.mic = null; setTalkState(""); } }
function talkListen() { if (talk.on && !chat.streaming && !talk.mic) micStart("handsfree"); }
function talkStop() { talk.on = false; micStop(false); setTalkState(""); }
async function talkToggle() {
  if (talk.on) { talkStop(); stopReading(); return; }
  if (!currentVoice()) toast("Tip: pick a voice (🔈) to hear the answers out loud.");
  talk.on = true; setTalkState("");
  talkListen();
}

const ENGINE_ABOUT = {
  "Chatterbox": "The original. Styles like Expressive and Very dramatic work best here. No laughs or sighs.",
  "Chatterbox Turbo": "Faster, and your voices can really laugh, sigh and gasp. (Speaking styles have less effect.)",
  "Qwen3-TTS": "Newest and most natural. Needs a one-time extra install in Mynah (install-qwen.bat, about 3 GB).",
};
// Mynah's voice engine: shown whether or not Mynah is running right now.
function engineSetting(i) {
  if (!i.dir) return "";
  if (!i.hasEngines) return `<div class="setting"><div class="setting-body"><div class="setting-title">Laughs and sighs (Chatterbox Turbo)</div>
    <div class="setting-text">Your Mynah (${esc(i.version || "?")}) doesn't have the Turbo engine yet. Press <b>⬇ Update Mynah</b> above, then pick Turbo here.</div></div></div>`;
  const cur = i.engine || "Chatterbox";
  const oldWindow = i.running && !((i.mynah.features || []).includes("engine"));
  return `<div class="setting"><div class="setting-body"><div class="setting-title">Mynah's voice engine${i.running && i.mynah.switching ? ' <span class="spin"></span>' : ""}</div>
    <div class="setting-text">${esc(ENGINE_ABOUT[cur] || "")}${i.running ? "" : " Mynah starts with this the next time it's needed."}</div>
    ${oldWindow ? `<div class="setting-text" style="color:var(--warn)">The Mynah that's open now is older than 1.5.1, so pick the engine in Mynah's own window (or close Mynah and pick it here).</div>` : ""}</div>
    <div class="seg">${["Chatterbox", "Chatterbox Turbo", "Qwen3-TTS"].map((e) => `<button data-veng="${e}" class="${e === cur ? "on" : ""}" ${e === "Qwen3-TTS" && !i.qwenReady ? 'disabled title="Install it first: install-qwen.bat in Mynah\'s folder"' : ""}>${e === "Chatterbox Turbo" ? "Turbo 😄 laughs" : e}</button>`).join("")}</div></div>`;
}
function drawVoiceCard() {
  const box = $("#voiceCard");
  if (!box) return;
  const i = voice.info;
  if (!i) return;
  const upd = jobFor("mynah-update");
  const feats = (i.running && i.mynah.features) || [];
  let state;
  if (i.running) state = `<span class="badge ok">● Running${i.mynah.background ? " in the background" : ""}</span> <span class="small muted">Mynah ${esc(i.mynah.version)}${!i.mynah.ready ? " · loading the voice engine…" : !i.mynah.loaded ? " · resting (memory freed; loads again when needed)" : i.mynah.device === "cuda" ? " · on your graphics card" : " · on the processor"}</span>`;
  else if (!i.dir) state = `<span class="badge warn">Not found</span>`;
  else if (i.tooOld) state = `<span class="badge warn">Needs an update</span> <span class="small muted">Version ${esc(i.version)} can't share its voices yet. Update to 1.4 or newer.</span>`;
  else if (!i.installed) state = `<span class="badge warn">Setup not finished</span> <span class="small muted">Start Mynah once with Start Mynah.bat.</span>`;
  else state = `<span class="badge">Not running</span> <span class="small muted">Version ${esc(i.version)}. It starts in the background when needed.</span>`;
  const old = (i.running ? !feats.includes("listen") : i.dir && !i.canListen);
  const mErr = i.running && i.mynah.error ? `<div class="banner warn"><div class="banner-icon">⚠</div><div class="spacer"><b>Mynah had a problem</b><div class="small">${esc(i.mynah.error)}</div></div><button class="btn sm" data-mylog>Open log</button></div>` : "";
  const mStage = i.running && i.mynah.stage ? `<div class="setting-text"><span class="spin"></span> ${esc(i.mynah.stage)}</div>` : "";
  const voices = mynahVoices();
  const styles = (i.running && i.mynah.styles) || ["Normal", "Calm", "Expressive", "Very dramatic"];
  const seg = (attr, cur, opts) => `<div class="seg">${opts.map(([v, l]) => `<button data-${attr}="${v}" class="${String(cur) === String(v) ? "on" : ""}">${l}</button>`).join("")}</div>`;
  box.innerHTML = `<h2>Voice</h2>
    <p class="small muted" style="margin-top:-6px">Pick a voice at the top of the Chat page (each chat remembers its own). Press 🔊 Read aloud under a reply, or turn on Auto-read. Hold 🎤 to talk, or turn on 🗣 Voice chat to talk back and forth. 🐦 voices are your own, from <button class="link" data-url="https://github.com/kefirman9000/mynah">Mynah</button>, which also turns your speech into text, all on this PC.</p>
    ${mErr}
    ${old ? `<div class="banner warn"><div class="banner-icon">⬆</div><div class="spacer"><b>Update Mynah to 1.4</b><div class="small muted">It's needed for talking (🎤), MP3 saving, faster first words and the memory options below.</div></div></div>` : ""}
    <div class="setting"><div class="setting-body"><div class="setting-title">Mynah</div><div class="setting-text">${state}</div>${mStage}
      <div class="setting-text mono" style="word-break:break-all">${i.dir ? esc(i.dir) : "Not found in Documents, Downloads or Desktop."}</div>
      ${voices.length ? `<div class="setting-text">Your voices: ${voices.map((v) => `<span class="badge">🐦 ${esc(v)}</span>`).join(" ")}</div>` : i.dir ? `<div class="setting-text">No saved voices yet. Make one in Mynah first.</div>` : ""}</div>
      <div class="row wrap" style="flex:none;justify-content:flex-end;max-width:300px">
        ${i.dir ? `<button class="btn ${i.tooOld || old ? "primary" : ""} sm" id="mynahUpdate" ${upd || S.offline ? "disabled" : ""}>${upd ? '<span class="spin"></span> Updating…' : "⬇ Update Mynah"}</button>` : ""}
        ${i.canStart && !i.running ? `<button class="btn sm" id="mynahStart">Start now</button>` : ""}
        ${i.running && i.mynah.loaded && feats.includes("unload") ? `<button class="btn sm" id="mynahUnload" title="Free Mynah's memory now. It loads again the next time it speaks or listens.">Free memory</button>` : ""}
        <button class="btn sm" id="mynahFind">Find it</button><button class="btn sm" id="mynahPick">Choose…</button>
      </div></div>
    ${engineSetting(i)}
    <div class="setting"><div class="setting-body"><div class="setting-title">Where Mynah runs</div><div class="setting-text">${i.place === "cpu" ? "On the processor: slower to speak, but leaves all the graphics memory for your AI model." : i.place === "gpu" ? "Always on the graphics card: fastest, but uses about 3 to 5 GB next to your AI model." : "On the graphics card, but it steps aside (frees its memory) when a big AI model wouldn't fit next to it, then loads again when it next speaks."}</div></div>
      ${seg("vplace", i.place, [["auto", "Auto"], ["gpu", "Graphics card"], ["cpu", "Processor"]])}</div>
    <div class="setting"><div class="setting-body"><div class="setting-title">Speaking style</div><div class="setting-text">For 🐦 Mynah voices.</div></div>
      ${seg("vstyle", voice.style, styles.map((s) => [esc(s), esc(s)]))}</div>
    <div class="setting"><div class="setting-body"><div class="setting-title">Speed</div><div class="setting-text">How fast replies are read.</div></div>
      ${seg("vspeed", [0.85, 1, 1.15, 1.3].find((v) => Math.abs(voice.speed - v) < 0.01) || 1, [[0.85, "Slower"], [1, "Normal"], [1.15, "Faster"], [1.3, "Fast"]])}</div>
    <div class="setting"><div class="setting-body"><div class="setting-title">Save audio as</div><div class="setting-text">MP3 files are about 10 times smaller (needs Mynah 1.4 running; otherwise WAV).</div></div>
      ${seg("vfmt", i.saveWav ? "wav" : "mp3", [["mp3", "MP3"], ["wav", "WAV"]])}</div>
    <label class="setting"><div class="setting-body"><div class="setting-title">Send what I say right away</div><div class="setting-text">After you talk with 🎤, send it straight away. Turn off to check the words first. (Voice chat always sends.)</div></div>
      <input type="checkbox" class="switch" id="vMicSend" ${voice.micSend ? "checked" : ""}></label>
    <p class="small faint" style="margin-bottom:0">When this app starts Mynah, it closes again after 30 minutes without use. The speech-to-text model downloads once, the first time you talk (about 1.6 GB).</p>`;
  box.querySelectorAll("[data-url]").forEach((b) => (b.onclick = () => act("open-url", { url: b.dataset.url })));
  box.querySelectorAll("[data-vstyle]").forEach((b) => (b.onclick = () => { voice.style = b.dataset.vstyle; saveVoice(); drawVoiceCard(); }));
  box.querySelectorAll("[data-vspeed]").forEach((b) => (b.onclick = () => { voice.speed = +b.dataset.vspeed; saveVoice(); drawVoiceCard(); }));
  box.querySelectorAll("[data-mylog]").forEach((b) => (b.onclick = () => act("mynah-log")));
  box.querySelectorAll("[data-veng]").forEach((b) => (b.onclick = async () => {
    const r = await act("mynah-engine", { engine: b.dataset.veng }, voice.info && voice.info.running ? "Switching Mynah to " + b.dataset.veng + "…" : "Mynah will use " + b.dataset.veng);
    if (r) voice.info = r;
    drawVoiceCard();
    refreshVoiceInfo().then(drawVoiceCard);
    setTimeout(() => refreshVoiceInfo().then(drawVoiceCard), 4000);
  }));
  box.querySelectorAll("[data-vplace]").forEach((b) => (b.onclick = async () => { await act("mynah-device", { place: b.dataset.vplace }); refreshVoiceInfo().then(drawVoiceCard); }));
  box.querySelectorAll("[data-vfmt]").forEach((b) => (b.onclick = async () => { await act("voice-save-format", { wav: b.dataset.vfmt === "wav" }); refreshVoiceInfo().then(drawVoiceCard); }));
  const ms = $("#vMicSend", box); if (ms) ms.onchange = () => { voice.micSend = ms.checked; saveVoice(); };
  const on = (id, fn) => { const b = $(id, box); if (b) b.onclick = fn; };
  on("#mynahFind", async () => { const r = await act("mynah-find"); if (r) { voice.info = r; toast("Found Mynah"); } drawVoiceCard(); });
  on("#mynahPick", async () => { const r = await act("mynah-pick"); if (r) voice.info = r; drawVoiceCard(); });
  on("#mynahStart", async () => { await act("mynah-start", {}, "Starting Mynah in the background…"); setTimeout(() => refreshVoiceInfo().then(drawVoiceCard), 3000); });
  on("#mynahUnload", async () => { await act("mynah-unload", {}, "Freed Mynah's memory"); refreshVoiceInfo().then(drawVoiceCard); });
  on("#mynahUpdate", async () => {
    const j = await act("mynah-update");
    drawVoiceCard();
    const id = j && j.id;
    const t = setInterval(async () => {
      const job = JOBS.find((x) => x.id === id);
      if (job && job.status === "running") return;
      clearInterval(t);
      if (job && job.status === "done") toast((job.result && job.result.message) || "Mynah updated");
      refreshVoiceInfo().then(drawVoiceCard);
    }, 1000);
  });
}

function voiceOptions(cur, emptyLabel) {
  const my = mynahVoices();
  const winOpts = voice.winVoices.map((v) => `<option value="win:${esc(v.name)}">${esc(v.name.replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, ""))}</option>`).join("");
  const mOpts = my.map((n) => `<option value="mynah:${esc(n)}">🐦 ${esc(n)}</option>`).join("");
  let html = `<option value="">${emptyLabel}</option>`;
  if (mOpts) html += `<optgroup label="Your voices (Mynah)${voice.info && voice.info.running ? "" : " · starts when needed"}">${mOpts}</optgroup>`;
  if (winOpts) html += `<optgroup label="Windows voices">${winOpts}</optgroup>`;
  if (cur && !html.includes(`value="${esc(cur)}"`)) html += `<option value="${esc(cur)}">${esc(cur.replace(/^\w+:/, ""))} (not available)</option>`;
  return html;
}
function drawVoicePicker() {
  const sel = $("#chatVoice");
  if (!sel || document.activeElement === sel) return;
  const cur = currentVoice();
  const html = voiceOptions(cur, "🔇 No voice");
  if (sel.dataset.h !== html) { sel.innerHTML = html; sel.dataset.h = html; }
  sel.value = cur;
  const group = chat.cur && isGroup();
  sel.hidden = !!group;   // in group chats each character's voice is set in the bar below
  const auto = $("#chatAutoRead");
  if (auto) { auto.checked = voice.auto; auto.disabled = !(group ? castOf().some(voiceForChar) : cur); }
  const st = $("#voiceStarting");
  if (st) {
    st.hidden = !voice.starting;
    const stage = voice.info && voice.info.running && voice.info.mynah.stage;
    st.innerHTML = `<span class="spin"></span> ${esc(stage ? stage.replace(/…$/, "") + "…" : "Starting voice…")}`;
  }
}

// ----- characters -----
chat.chars = [];
chat.char = localStorage.getItem("chatChar") || "";
async function loadChars() { chat.chars = (await act("char-list")) || []; drawCharPicker(); }
function charById(id) { return id ? chat.chars.find((c) => c.id === id) : null; }
function drawCharPicker() {
  const sel = $("#chatChar");
  if (!sel || document.activeElement === sel) return;
  const cur = (chat.cur ? chat.cur.character : chat.char) || "";
  sel.innerHTML = `<option value="">🙂 No character</option>` + chat.chars.map((c) => `<option value="${esc(c.id)}">${esc(c.emoji || "🎭")} ${esc(c.name)}</option>`).join("") +
    `<option value="__new">＋ New character…</option><option value="__edit">✎ Edit characters…</option>`;
  sel.value = charById(cur) ? cur : "";
}
async function pickCharacter(id) {
  if (id === "__new" || id === "__edit") { drawCharPicker(); return openCharEditor(id === "__new" ? null : (chat.cur && chat.cur.character) || chat.char || (chat.chars[0] && chat.chars[0].id)); }
  chat.char = id; try { localStorage.setItem("chatChar", id); } catch {}
  const ch = charById(id);
  const fresh = !chat.cur || !chat.cur.messages.some((m) => m.role === "user");
  if (fresh) { chat.cur = null; }
  if (ch && ch.model && S.models.some((m) => m.name === ch.model)) { chat.model = ch.model; updateChatModels(); }
  if (fresh) {
    if (ch && ch.greeting) chat.cur = newChatObj();
  } else {
    chat.cur.character = id;
    if (ch && ch.voice) chat.cur.voice = ch.voice;
    if (chat.cur.id) act("chat-set", { id: chat.cur.id, character: id, voice: chat.cur.voice || "" });
    toast(ch ? `${ch.name} will answer from now on` : "Back to the normal assistant");
  }
  drawCharPicker(); drawVoicePicker(); drawCast(); drawChat();
}
const CHAR_TEMPLATE = `Who you are:
- (e.g. a cheerful pirate captain who loves bad jokes)

How you talk:
- (e.g. short sentences, lots of "arr", never more than 3 paragraphs)

Rules you always follow:
- (e.g. always answer the actual question first)
- (e.g. ask one follow-up question at the end)

Never:
- (e.g. never break character, never use bullet points)`;
function openCharEditor(id) {
  let cur = id ? JSON.parse(JSON.stringify(charById(id) || {})) : { id: "", name: "", emoji: "🎭", instructions: "", examples: "", reminder: "", greeting: "", model: "", voice: "", stayInRole: false };
  const draw = () => {
    const list = chat.chars.map((c) => `<button class="char-li ${c.id === cur.id ? "on" : ""}" data-cid="${esc(c.id)}">${esc(c.emoji || "🎭")} ${esc(c.name)}</button>`).join("");
    const models = `<option value="">Whatever's picked in the chat</option>` + (S.models || []).map((m) => `<option value="${esc(m.name)}" ${m.name === cur.model ? "selected" : ""}>${esc(m.title)}${m.thinks ? " 🧠" : ""}</option>`).join("");
    modal(`<h2>Characters</h2>
      <div class="char-ed">
        <div class="char-list">${list}<button class="char-li new" data-cid="">＋ New character</button></div>
        <div class="char-form">
          <div class="row" style="gap:8px"><input id="cEmoji" class="char-emoji" maxlength="4" value="${esc(cur.emoji || "🎭")}" title="An emoji for the list"><input id="cName" placeholder="Name, e.g. Captain Jack" value="${esc(cur.name || "")}" style="flex:1"></div>
          <div class="row" style="margin-top:12px"><b>Instructions it follows</b><span class="spacer"></span><button class="link small" id="cTemplate">Insert a template</button></div>
          <textarea id="cInstr" rows="11" placeholder="Describe who it is, how it talks, and the rules it must always follow.">${esc(cur.instructions || "")}</textarea>
          <details class="small muted char-tips"><summary>Tips for instructions that work</summary>
            <ul><li>Write to the character directly: "You are…", "Always…", "Never…".</li>
            <li>Be specific: "answer in 3 sentences or less" works better than "be brief".</li>
            <li>Put the most important rules under "Rules you always follow".</li>
            <li>Give an example line of how it talks.</li>
            <li>Smaller models follow fewer rules well. Keep it to the ones that matter most.</li>
            <li>Uncensored models (🔓 on the Models page) follow role-play instructions most willingly.</li>
            <li>Example lines work better than descriptions: show how it talks instead of describing it.</li>
            <li>Give it a goal and an attitude towards you ("thinks you're a rookie and wants to toughen you up").</li>
            <li>Rules that contradict each other ("be brief" + "explain everything") make it pick one at random.</li></ul></details>
          <label class="small muted" style="display:block;margin-top:10px">Example lines (one per line): how it really talks. This helps the most with keeping a character consistent.</label>
          <textarea id="cEx" rows="3" placeholder='"Arr, ye&apos;ll not find better rum this side o&apos; Tortuga!"&#10;"Ye call that a sword? I&apos;ve seen sharper spoons."'>${esc(cur.examples || "")}</textarea>
          <label class="small muted" style="display:block;margin-top:10px">Quick reminder (optional): a few words repeated before every reply, so it doesn't drift in long chats. Empty = taken from the instructions.</label>
          <input id="cRem" placeholder="e.g. gruff, short sentences, always a joke, never polite" value="${esc(cur.reminder || "")}">
          <label class="small muted" style="display:block;margin-top:10px">Opening message (optional: what it says when a new chat starts)</label>
          <textarea id="cGreet" rows="2" placeholder="e.g. Ahoy! What brings ye aboard?">${esc(cur.greeting || "")}</textarea>
          <div class="row wrap" style="gap:10px;margin-top:10px">
            <label class="small muted">Model<br><select id="cModel">${models}</select></label>
            <label class="small muted">Voice<br><select id="cVoice">${voiceOptions(cur.voice || "", "Chat's own voice")}</select></label>
            <label class="small muted" title="Make the voice sound like an orc, a robot, a ghost… Make your own on the 🎭 Sound board.">Voice effect<br><span class="row" style="gap:4px"><select id="cFx">${SFX.fxOptions(cur.fx)}</select><button class="btn ghost sm" id="cFxTry" title="Hear the effect (a laugh from the built-in synth)">▶</button></span></label>
          </div>
          <label class="row small" style="margin-top:10px;gap:8px"><input type="checkbox" id="cStay" ${cur.stayInRole ? "checked" : ""}> Stay in character no matter what (say "out of character" to talk to it normally)</label>
        </div>
      </div>
      <div class="actions">
        ${cur.id ? `<button class="btn danger" id="cDelete">Delete</button>` : ""}<button class="link small" id="cReset">Restore starter characters</button><span class="spacer"></span>
        <button class="btn" data-close>Close</button>
        <button class="btn" id="cSave">Save</button>
        <button class="btn primary" id="cChat">Save and chat</button>
      </div>`, (close) => {
      $("#modalBox").classList.add("wide");
      $("#cVoice").value = cur.voice || "";
      SFX.fxSelectValue($("#cFx"), cur.fx);
      $("#cFxTry").onclick = () => SFX.preview($("#cFx").value, $("#cVoice").value).catch((e) => toast(e.message, true));
      const read = () => ({ ...cur, fx: $("#cFx").value, emoji: $("#cEmoji").value.trim() || "🎭", name: $("#cName").value, instructions: $("#cInstr").value, examples: $("#cEx").value, reminder: $("#cRem").value.trim(), greeting: $("#cGreet").value, model: $("#cModel").value, voice: $("#cVoice").value, stayInRole: $("#cStay").checked });
      const save = async () => {
        const saved = await act("char-save", { character: read() });
        if (!saved) return null;
        await loadChars(); cur = saved; return saved;
      };
      $("#cTemplate").onclick = () => { const t = $("#cInstr"); t.value = (t.value.trim() ? t.value.trim() + "\n\n" : "") + CHAR_TEMPLATE; t.focus(); };
      $("#cSave").onclick = async () => { if (await save()) { toast("Saved"); draw(); } };
      $("#cChat").onclick = async () => {
        const c = await save(); if (!c) return;
        close(); $("#modalBox").classList.remove("wide");
        stopReading(); chat.cur = null; localStorage.removeItem("chatOpen");
        await pickCharacter(c.id);
        if (page !== "chat") go("chat");
        $("#chatIn") && $("#chatIn").focus();
      };
      const del = $("#cDelete");
      if (del) del.onclick = async () => {
        if (!(await confirmBox(`Delete ${cur.name}?`, "Chats with this character keep their messages.", "Delete", true))) return draw();
        await act("char-delete", { id: cur.id }); await loadChars();
        if (chat.char === cur.id) { chat.char = ""; localStorage.removeItem("chatChar"); }
        cur = chat.chars[0] ? JSON.parse(JSON.stringify(chat.chars[0])) : { id: "", name: "", emoji: "🎭" }; draw(); drawCharPicker();
      };
      $("#cReset").onclick = async () => { await act("char-reset"); await loadChars(); draw(); };
      $("#modalBox").querySelectorAll("[data-cid]").forEach((b) => (b.onclick = () => {
        cur = b.dataset.cid ? JSON.parse(JSON.stringify(charById(b.dataset.cid))) : { id: "", name: "", emoji: "🎭", instructions: "", greeting: "", model: "", voice: "", stayInRole: false };
        draw();
      }));
      $("#modalBox").querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => $("#modalBox").classList.remove("wide")));
      if (!cur.id) $("#cName").focus();
    });
  };
  draw();
}

// ----- group chats: more than one character, each with its own voice -----
function castOf(c) {
  c = c || chat.cur;
  if (!c) return [chat.char || ""];
  return [c.character || ""].concat((c.cast || []).filter((id) => id !== (c.character || "")));
}
function isGroup(c) { return castOf(c).length > 1; }
function nameOf(id) { const ch = charById(id); return ch ? ch.name : "Assistant"; }
function emojiOf(id) { const ch = charById(id); return ch ? ch.emoji || "🎭" : "🤖"; }
// The voice a character speaks with in this chat.
function voiceForChar(id) {
  const c = chat.cur;
  if (c && c.castVoices && c.castVoices[id] !== undefined && c.castVoices[id] !== "") return c.castVoices[id];
  const ch = charById(id);
  if (ch && ch.voice) return ch.voice;
  if (!c || id === (c.character || "")) return currentVoice();
  return voice.sel;
}
function allVoiceIds() {
  return mynahVoices().map((n) => "mynah:" + n).concat(voice.winVoices.map((v) => "win:" + v.name));
}
// A voice nobody else in the chat is using yet.
function freeVoice(exceptId) {
  const others = castOf().filter((id) => id !== exceptId).map(voiceForChar).filter(Boolean);
  const used = new Set(others);
  // Same kind as the voices already in the chat, so adding someone doesn't suddenly need Mynah.
  const kind = others.length ? others[0].split(":")[0] : (currentVoice() || "").split(":")[0];
  const all = allVoiceIds();
  const pool = kind ? all.filter((v) => v.startsWith(kind + ":")) : all;
  return pool.find((v) => !used.has(v)) || all.find((v) => !used.has(v)) || "";
}
function saveCast() {
  if (chat.cur && chat.cur.id) act("chat-set", { id: chat.cur.id, cast: chat.cur.cast || [], castVoices: chat.cur.castVoices || {} });
}
function addToCast(id) {
  if (!chat.cur) chat.cur = newChatObj();
  const cast = castOf();
  if (cast.includes(id)) return;
  chat.cur.cast = (chat.cur.cast || []).concat(id);
  chat.cur.castVoices = chat.cur.castVoices || {};
  // Give them their own voice if theirs is already taken (or they have none).
  const mine = charById(id) && charById(id).voice;
  const taken = new Set(cast.map(voiceForChar));
  if (!mine || taken.has(mine)) { const v = freeVoice(id); if (v) chat.cur.castVoices[id] = v; }
  // Make sure whoever was here first keeps a voice too.
  const first = cast[0];
  if (!voiceForChar(first)) { const v = freeVoice(first); if (v) chat.cur.castVoices[first] = v; }
  const ch = charById(id);
  if (ch && ch.greeting) chat.cur.messages.push({ role: "assistant", content: ch.greeting, greeting: true, char: id });
  saveCast();
  drawCast(); drawChat(); scrollChat(true);
  toast(`${nameOf(id)} joined the chat${chat.cur.castVoices[id] ? " with the voice " + chat.cur.castVoices[id].replace(/^\w+:/, "") : ""}`);
}
function removeFromCast(id) {
  if (!chat.cur) return;
  chat.cur.cast = (chat.cur.cast || []).filter((x) => x !== id);
  if (chat.cur.castVoices) delete chat.cur.castVoices[id];
  saveCast(); drawCast(); drawChat();
}
function castMenu(btn) {
  const m = $("#castMenu");
  if (!m.hidden) { m.hidden = true; return; }
  const cast = castOf();
  const opts = [["", "🤖 Assistant (no character)"]].concat(chat.chars.map((c) => [c.id, `${c.emoji || "🎭"} ${c.name}`])).filter(([id]) => !cast.includes(id));
  m.innerHTML = `<div class="small muted" style="padding:6px 10px">Add someone to this chat. Each one answers in turn, with their own voice.</div>` +
    (opts.length ? opts.map(([id, l]) => `<button data-addc="${esc(id)}">${esc(l)}</button>`).join("") : `<div class="small faint" style="padding:6px 10px">Everyone's already here.</div>`) +
    `<button data-addc="__new">＋ New character…</button>`;
  m.hidden = false;
  m.querySelectorAll("[data-addc]").forEach((b) => (b.onclick = () => {
    m.hidden = true;
    if (b.dataset.addc === "__new") return openCharEditor(null);
    addToCast(b.dataset.addc);
  }));
  setTimeout(() => document.addEventListener("click", function off(e) { if (!m.contains(e.target) && e.target !== btn) { m.hidden = true; document.removeEventListener("click", off); } }), 0);
}
function drawCast() {
  const bar = $("#castBar");
  if (!bar) return;
  drawVoicePicker();
  const cast = castOf();
  if (cast.length < 2) { bar.hidden = true; bar.innerHTML = ""; return; }
  bar.hidden = SFX.isOpen();
  bar.innerHTML = `<span class="small muted">In this chat:</span>` + cast.map((id, i) => `<span class="cast-chip">${esc(emojiOf(id))} ${esc(nameOf(id))}
      <select data-castvoice="${esc(id)}" title="${esc(nameOf(id))}'s voice">${voiceOptions(voiceForChar(id), "🔇 No voice")}</select>
      ${i > 0 ? `<button data-uncast="${esc(id)}" title="Remove from this chat">✕</button>` : ""}</span>`).join("") +
    `<span class="spacer"></span><button class="btn sm" id="castNext" title="Let them keep talking, without you saying anything">⏭ Keep talking</button>`;
  bar.querySelectorAll("[data-castvoice]").forEach((s) => {
    s.value = voiceForChar(s.dataset.castvoice);
    s.onchange = () => {
      chat.cur.castVoices = chat.cur.castVoices || {};
      chat.cur.castVoices[s.dataset.castvoice] = s.value;
      saveCast();
      if (s.value.startsWith("mynah:")) voiceReady(s.value).then((ok) => ok && warmVoice(s.value));
    };
  });
  bar.querySelectorAll("[data-uncast]").forEach((b) => (b.onclick = () => removeFromCast(b.dataset.uncast)));
  const nx = $("#castNext"); if (nx) { nx.disabled = !!chat.streaming; nx.onclick = () => nextTurn(); }
}
async function nextTurn() {
  if (chat.streaming || !chat.cur) return;
  if (!S || !S.ollama.running) return toast("Start the AI engine first (Health page)", true);
  await streamReply(undefined, { last: true, cont: true });
}
// After you speak: everyone answers, one after another.
// (In a group chat one reply holds everyone's lines, as "[Name] …".)
async function runTurns() { return streamReply(undefined, { last: true }); }

// ----- branching: a new chat from a message, with the same characters, voices and model -----
async function branchChat(idx) {
  const c = chat.cur;
  if (!c || chat.streaming) return;
  const upto = idx === undefined ? -1 : idx;
  const msgs = upto < 0 ? [] : JSON.parse(JSON.stringify(c.messages.slice(0, upto + 1)));
  const n = {
    id: "", title: upto < 0 ? "" : (c.title || "Chat").replace(/ \(branch( \d+)?\)$/, "") + " (branch)",
    model: chat.model, character: c.character || "", voice: c.voice || "",
    cast: [...(c.cast || [])], castVoices: { ...(c.castVoices || {}) }, messages: msgs,
  };
  // Keep the summary if it only covers messages that came along.
  if (c.summary && (c.summaryUpTo || 0) <= msgs.length) { n.summary = c.summary; n.summaryUpTo = c.summaryUpTo; }
  if (upto < 0) {
    // Fresh start: everyone says hello again.
    for (const id of castOf(n)) { const ch = charById(id); if (ch && ch.greeting) n.messages.push({ role: "assistant", content: ch.greeting, greeting: true, char: id }); }
  }
  stopReading();
  if (!n.messages.some((m) => m.role === "user")) {
    // Nothing to save yet: open it as a new, unsaved chat.
    chat.cur = n; chat.char = n.character;
    localStorage.removeItem("chatOpen");
    drawCharPicker(); drawVoicePicker(); drawCast(); drawChatList(); drawChat(); scrollChatEnd();
    toast(upto < 0 ? "New chat with the same characters" : "New chat from here");
    $("#chatIn") && $("#chatIn").focus();
    return;
  }
  const saved = await act("chat-save", { chat: n });
  if (!saved) return;
  await loadChats();
  await openChat(saved.id);
  toast("New chat from here. The original is unchanged.");
  $("#chatIn") && $("#chatIn").focus();
}

// ----- search, rename, export -----
let searchTimer = null;
async function runChatSearch(q) {
  chat.search = q;
  if (!q.trim()) { chat.hits = null; drawChatList(); return; }
  const hits = await act("chat-search", { q });
  if (chat.search !== q) return;
  chat.hits = hits || [];
  drawChatList();
}
async function renameChat(id, title) {
  const name = await promptBox("Rename chat", "", "Name", "Rename", title || "");
  if (!name) return;
  const r = await act("chat-rename", { id, title: name });
  if (!r) return;
  if (chat.cur && chat.cur.id === id) { chat.cur.title = r.title; $("#chatTitle").textContent = r.title; }
  await loadChats(); drawChatList();
}
async function exportChat(kind) {
  if (!chat.cur || !chat.cur.id) return toast("Send a message first, so there's something to export.", true);
  if (kind === "md") {
    const r = await act("chat-export", { id: chat.cur.id });
    if (r) modal(`<h2>Exported</h2><p>${esc(r.name)} is in your <b>Documents\\AI Chat Exports</b> folder.</p>
      <div class="actions"><button class="btn" id="mOpenExp">Open folder</button><button class="btn primary" data-close>OK</button></div>`,
      () => { $("#mOpenExp").onclick = () => act("open-folder", { which: "chat-exports" }); });
    return;
  }
  // PDF: the print dialog, showing only the conversation. Choose "Save as PDF" as the printer.
  const old = document.title;
  document.title = chat.cur.title || "Chat";
  document.body.classList.add("print-chat");
  toast('Choose "Save as PDF" as the printer');
  setTimeout(() => { window.print(); document.body.classList.remove("print-chat"); document.title = old; }, 300);
}
function chatMenu(btn) {
  const m = $("#chatMenu");
  if (!m.hidden) { m.hidden = true; return; }
  const has = chat.cur && chat.cur.id;
  m.innerHTML = `<button data-cm="rename" ${has ? "" : "disabled"}>✎ Rename</button>
    <button data-cm="md" ${has ? "" : "disabled"}>⬇ Export as Markdown</button>
    <button data-cm="pdf" ${has ? "" : "disabled"}>🖨 Print or save as PDF</button>
    <button data-cm="same" ${chat.cur ? "" : "disabled"}>＋ New chat with the same characters</button>
    <button data-cm="branchend" ${has ? "" : "disabled"}>⑂ New chat from here (copy of this chat)</button>
    <button data-cm="chars">🎭 Edit characters…</button>
    <button data-cm="opts">⚙ Chat options…</button>`;
  m.hidden = false;
  m.querySelectorAll("[data-cm]").forEach((b) => (b.onclick = () => {
    m.hidden = true;
    const k = b.dataset.cm;
    if (k === "rename") renameChat(chat.cur.id, chat.cur.title);
    else if (k === "md" || k === "pdf") exportChat(k);
    else if (k === "opts") openChatOptions();
    else if (k === "same") branchChat();
    else if (k === "branchend") branchChat(chat.cur.messages.length - 1);
    else if (k === "chars") openCharEditor((chat.cur && chat.cur.character) || chat.char || (chat.chars[0] && chat.chars[0].id));
  }));
  setTimeout(() => document.addEventListener("click", function off(e) { if (!m.contains(e.target) && e.target !== btn) { m.hidden = true; document.removeEventListener("click", off); } }), 0);
}

// ----- pictures for models that can see -----
chat.images = [];
const IMG_RE = /\.(png|jpe?g|webp|gif|bmp)$/i;
function isImage(f) { return (f.type && f.type.startsWith("image/")) || IMG_RE.test(f.name || ""); }
// Shrink big pictures (max 1280 px, JPEG) so they're quick for the model and small to save.
function loadImage(file) {
  return new Promise((res, rej) => {
    const fr = new FileReader();
    fr.onerror = () => rej(new Error("couldn't read the picture"));
    fr.onload = () => {
    const img = new Image();
    img.onload = () => {
      const s = Math.min(1, 1280 / Math.max(img.width, img.height));
      const c = document.createElement("canvas");
      c.width = Math.round(img.width * s); c.height = Math.round(img.height * s);
      const g = c.getContext("2d"); g.fillStyle = "#fff"; g.fillRect(0, 0, c.width, c.height); g.drawImage(img, 0, 0, c.width, c.height);
      res(c.toDataURL("image/jpeg", 0.86));
    };
    img.onerror = () => rej(new Error("not a picture"));
    img.src = fr.result;   // a data: URL (blob: URLs aren't allowed in this window)
    };
    fr.readAsDataURL(file);
  });
}
async function attachImages(files) {
  let n = 0;
  for (const f of files) {
    if (chat.images.length >= 8) { toast("Up to 8 pictures per message", true); break; }
    try { chat.images.push({ name: f.name || "pasted picture", data: await loadImage(f) }); n++; } catch {}
  }
  drawAttached();
  if (n) {
    const m = S && S.models.find((x) => x.name === chat.model);
    if (m && !m.vision) toast("Heads up: this model may not see pictures. Models marked 👁 Pictures on the Models page can.");
  }
}

function msgHTML(m, live, key, idx, isLast) {
  if (m.role === "user") {
    const chips = (m.files || []).map((f) => `<span class="badge info">📎 ${esc(f)}</span>`).join(" ");
    const pics = (m.images || []).map((d) => `<img class="msg-img" src="${esc(d)}" alt="picture">`).join("");
    let shown = m.shown;
    if (shown === undefined) shown = m.files && m.files.length ? m.content.replace(/^(File: [^\n]*\n```[\s\S]*?```\n\n)+/, "") : m.content;
    const tools = chat.streaming ? "" : `<div class="msg-tools user-tools"><button class="msg-tool" data-edit="${idx}" title="Change this message and get a new answer">✎ Edit</button><button class="msg-tool" data-branch="${idx}" title="New chat from here: a copy of the chat up to this message, with the same characters and voices">⑂ Branch</button></div>`;
    return `<div class="msg user" data-msgidx="${idx}"><div class="bubble">${chips ? `<div style="margin-bottom:6px">${chips}</div>` : ""}${pics ? `<div class="msg-imgs">${pics}</div>` : ""}${m.spoken ? '<span class="spoken" title="You said this">🎙</span> ' : ""}${esc(shown)}</div>${tools}</div>`;
  }
  const think = thinkHTML(m, live, key || "");
  const body = m.error ? `<div class="banner warn" style="margin:0">${esc(m.error)}</div>` : m.scene ? sceneHTML(m) : soundChips(md(shownText(m.content)));
  if (!body && !m.error && live) return `<div class="msg assistant">${think}</div>`;
  if (!body && !think) return "";
  const reading = !!activeReader(key);
  const regen = (isLast && !m.greeting && !chat.streaming ? `<button class="msg-tool" data-regen title="Get a different answer">↻ Regenerate</button>` : "") +
    (!live && !chat.streaming && chat.cur && chat.cur.messages.some((x) => x.role === "user") ? `<button class="msg-tool" data-branch="${idx}" title="New chat from here: a copy of the chat up to this message, with the same characters and voices">⑂ Branch</button>` : "");
  const tools = !live && (m.content || "").trim() ? `<div class="msg-tools">${m.error ? "" : `<button class="msg-tool ${reading ? "on" : ""}" data-read="${esc(key)}" title="Read aloud. While it reads, click any sentence to jump there (or Alt+click any time).">${reading ? "⏹ Stop" : "🔊 Read aloud"}</button><button class="msg-tool" data-saveaudio="${esc(key)}" title="Save this reply as audio in Documents\\AI Chat Audio">💾 Save audio</button>`}${regen}</div>`
    : !live && m.error && isLast ? `<div class="msg-tools">${regen}</div>` : "";
  const who = chat.cur && isGroup() && !m.scene && m.char !== undefined ? `<div class="who">${esc(emojiOf(m.char || ""))} ${esc(nameOf(m.char || ""))}</div>` : "";
  return `<div class="msg assistant" data-msgidx="${idx}">${who}${think}${body ? `<div class="bubble ${m.scene ? "scene" : ""} ${live ? "cursor" : ""}">${body}</div>` : ""}${tools}</div>`;
}

function drawChat() {
  const box = $("#chatMsgs");
  if (!box) return;
  $("#chatTitle").textContent = chat.cur && chat.cur.title ? chat.cur.title : "New chat";
  const msgs = chat.cur ? chat.cur.messages || [] : [];
  if (!msgs.length) {
    drawMemory();
    const ready = S && S.ollama.running && S.models.length;
    const ch = charById(chat.char);
    box.innerHTML = `<div class="chat-empty">${ch ? `<div class="char-big">${esc(ch.emoji || "🎭")}</div><h2>${esc(ch.name)}</h2>` : `<h2>What can I help with?</h2>`}<div>${ready ? "Chatting with your local model. Nothing leaves this computer." : S && !S.ollama.running ? "The AI engine isn't running. Start it from the Health page." : "Download a model on the Models page first."}</div>
      ${ready ? `<div class="suggest">${["Explain what a REST API is, simply", "Write a Python script that renames all photos in a folder by date", "Why is my JavaScript fetch returning a Promise?", "Help me plan a small to-do list web app"].map((t) => `<button data-suggest="${esc(t)}">${esc(t)}</button>`).join("")}</div>` : ""}</div>`;
    return;
  }
  const cid = chat.cur.id || "new";
  const upTo = chat.cur.summary ? chat.cur.summaryUpTo || 0 : 0;
  box.innerHTML = msgs.map((m, i) => (i === upTo && upTo ? `<div class="sum-divider">📝 The AI now sees a <button class="link" data-showsum>summary</button> of everything above, instead of the messages themselves.</div>` : "") +
    msgHTML(m, chat.streaming && i === msgs.length - 1, `c-${cid}-${i}`, i, i === msgs.length - 1)).join("");
  drawMemory();
  afterThinkRender(box);
  applyHighlight();
  if (chat.stick) chatToBottom();
}

// The chat stays pinned to the bottom (so you always see the end of the newest
// message) until you scroll up yourself; scrolling back down pins it again.
chat.stick = true;
function chatToBottom() { const sc = $("#chatScroll"); if (sc) sc.scrollTop = sc.scrollHeight; }
function scrollChat(force) { if (force) chat.stick = true; if (chat.stick) chatToBottom(); }
function watchChatScroll() {
  const sc = $("#chatScroll"), inner = $("#chatMsgs");
  if (!sc || sc.dataset.watch) return;
  sc.dataset.watch = "1";
  const away = () => sc.scrollHeight - sc.scrollTop - sc.clientHeight;
  // Only things *you* do can unpin it (the app's own scrolling never does).
  // Scrolling up unpins straight away (if there's anywhere to scroll to); coming back near the end pins again.
  const userScrolledUp = () => { if (sc.scrollHeight > sc.clientHeight + 4) chat.stick = false; };
  sc.addEventListener("wheel", (e) => { if (e.deltaY < 0) userScrolledUp(); }, { passive: true });
  sc.addEventListener("touchmove", userScrolledUp, { passive: true });
  sc.addEventListener("mousedown", (e) => { if (e.target === sc) { const up = () => { userScrolledUp(); window.removeEventListener("mouseup", up); }; window.addEventListener("mouseup", up); } });
  sc.addEventListener("keydown", (e) => { if (["ArrowUp", "PageUp", "Home"].includes(e.key)) userScrolledUp(); });
  sc.addEventListener("scroll", () => { if (away() < 60) chat.stick = true; }, { passive: true });
  // Whenever the messages change size (new text, code colouring, pictures loading), follow the end.
  if (window.ResizeObserver) new ResizeObserver(() => { if (chat.stick) chatToBottom(); }).observe(inner);
}

// ----- sounds: [laugh] [sigh] … become real sounds with Mynah's Chatterbox Turbo -----
// Turbo makes the first ones itself; the rest ("game sounds") are made by the Sound board.
const SOUND_TAGS_TURBO = ["laugh", "chuckle", "sigh", "gasp", "cough", "groan", "sniff", "shush", "clear throat"];
const SOUND_TAGS = SOUND_TAGS_TURBO.concat(["grunt", "effort", "hurt", "yell", "battle cry", "scream", "growl", "roar", "moan", "pant", "sob", "whimper", "giggle", "evil laugh", "hmph", "sneeze"]);
const SOUND_RE = new RegExp("\\[(" + SOUND_TAGS.join("|") + ")\\]", "gi");
const SOUND_ICON = { laugh: "😄", chuckle: "🙂", sigh: "😮‍💨", gasp: "😮", cough: "😷", groan: "😩", sniff: "🤧", shush: "🤫", "clear throat": "🗣",
  grunt: "😤", effort: "🏋️", hurt: "🤕", yell: "📢", "battle cry": "⚔️", scream: "😱", growl: "🐺", roar: "🦁", moan: "😫", pant: "🥵", sob: "😭", whimper: "🥺", giggle: "🤭", "evil laugh": "😈", hmph: "😒", sneeze: "🤧" };
// Written actions Turbo can perform: *laughs*, (sighs), *clears throat* …
const ACTION_SOUNDS = [
  ["laugh(?:s|ing|ed)?(?: softly| quietly| loudly| nervously)?", "laugh"], ["chuckl(?:e|es|ing|ed)|giggl(?:e|es|ing|ed)", "chuckle"],
  ["sigh(?:s|ing|ed)?", "sigh"], ["gasp(?:s|ing|ed)?", "gasp"], ["cough(?:s|ing|ed)?", "cough"], ["groan(?:s|ing|ed)?", "groan"],
  ["sniff(?:s|les|ling|ed)?", "sniff"], ["shush(?:es|ing|ed)?|shh+", "shush"],
  ["clears? (?:his |her |their |my )?throat|clearing (?:his |her |their |my )?throat", "clear throat"],
].map(([p, t]) => [new RegExp("[*(]\\s*(?:" + p + ")\\s*[.!]?\\s*[*)]", "gi"), t]);
// … and ones only the Sound board makes (with Game sounds on).
const ACTION_GAME_SOUNDS = [
  ["laughs? (?:evilly|maniacally|wickedly)|cackl(?:e|es|ing|ed)", "evil laugh"], ["grunt(?:s|ing|ed)?", "grunt"], ["strain(?:s|ing|ed)?", "effort"],
  ["yell(?:s|ing|ed)?|shout(?:s|ing|ed)?", "yell"], ["scream(?:s|ing|ed)?|shriek(?:s|ing|ed)?", "scream"], ["growl(?:s|ing|ed)?|snarl(?:s|ing|ed)?", "growl"],
  ["roar(?:s|ing|ed)?", "roar"], ["moan(?:s|ing|ed)?", "moan"], ["pant(?:s|ing|ed)?", "pant"], ["sob(?:s|bing|bed)?|cr(?:y|ies|ying)", "sob"],
  ["whimper(?:s|ing|ed)?", "whimper"], ["giggl(?:e|es|ing|ed)", "giggle"], ["hmph", "hmph"], ["sneez(?:e|es|ing|ed)", "sneeze"],
].map(([p, t]) => [new RegExp("[*(]\\s*(?:" + p + ")\\s*[.!]?\\s*[*)]", "gi"), t]);
// Is Mynah on an engine that makes real sounds, and are sounds wanted?
function soundsLive() {
  const i = voice.info;
  if (!i || chatOpts().noSounds) return false;
  return i.running && i.mynah ? !!i.mynah.tagsWork : !!(i.hasEngines && i.engine === "Chatterbox Turbo");
}
function actionsToTags(t) {
  if (SFX.gameSoundsOn()) for (const [re, tag] of ACTION_GAME_SOUNDS) t = t.replace(re, "[" + tag + "]");   // before *laughs*, so *laughs evilly* stays evil
  for (const [re, tag] of ACTION_SOUNDS) t = t.replace(re, "[" + tag + "]");
  return t;
}
// Are sound tags turned into sounds at all (Turbo, or the Sound board)?
const tagsActive = () => soundsLive() || SFX.gameSoundsOn();
function stripSoundTags(t) { return String(t || "").replace(SOUND_RE, " ").replace(/[ \t]{2,}/g, " ").replace(/\s+([.,!?;:])/g, "$1"); }
// Show tags as little chips (outside code blocks).
function soundChips(html) {
  return html.split(/(<pre[\s\S]*?<\/pre>)/).map((part, i) => i % 2 ? part :
    part.replace(SOUND_RE, (m, t) => `<span class="snd" data-snd="${t.toLowerCase()}" title="A sound (click to hear it). Made by Mynah's Chatterbox Turbo, or the 🎭 Sound board with Game sounds on">${SOUND_ICON[t.toLowerCase()] || "🔈"} ${t.toLowerCase()}</span>`)).join("");
}
// Click a sound chip to hear it, in that speaker's voice (or the synth).
async function playChip(chip) {
  const line = chip.closest(".scene-line");
  const it = { text: "", sel: (line && voiceForName(line.dataset.speaker)) || currentVoice(), who: line ? line.dataset.speaker : undefined };
  chip.classList.add("busy");
  try { SFX.playData(await SFX.chatClip(chip.dataset.snd, it.sel, SFX.fxForItem(it))); }
  catch (e) { toast(e.message || String(e), true); }
  finally { chip.classList.remove("busy"); }
}
// What a reply looks like on screen, given the options (actions hidden, sounds as chips).
function shownText(t) {
  t = String(t || "");
  if (tagsActive()) t = actionsToTags(t);
  return hideActions() ? stripActions(t) : t;
}
// Text of an element with sound chips turned back into [tags] (for reading aloud).
function elText(el) {
  if (!el.querySelector || !el.querySelector(".snd")) return el.textContent;
  const c = el.cloneNode(true);
  c.querySelectorAll(".snd").forEach((x) => x.replaceWith(document.createTextNode(" [" + x.dataset.snd + "] ")));
  return c.textContent;
}

// ----- chat options: how replies are written and read -----
function chatOpts() { return (S && S.config && S.config.chatOptions) || {}; }
// *nods*, *smiles warmly*, (laughs) … : actions and stage directions, not spoken words.
const ACTION_RE = /(^|[\s(])\*(?!\*)(?!\s)([^*\n]{1,160}?)(?<!\s)\*(?!\*)/g;
const PAREN_ACTION_RE = /\((?:laughs?|laughing|sighs?|sighing|smiles?|smiling|grins?|chuckles?|chuckling|pauses?|nods?|whispers?|shrugs?|giggles?|winks?|clears? (?:his|her|their|my) throat|gasps?|coughs?|beat)[^)\n]{0,40}\)/gi;
function stripActions(t) {
  return String(t || "").replace(ACTION_RE, "$1").replace(PAREN_ACTION_RE, "").replace(/[ \t]{2,}/g, " ").replace(/^[ \t]+/gm, "");
}
const hideActions = () => chatOpts().actions === "remove";
const muteActions = () => chatOpts().actions === "noread" || chatOpts().actions === "remove";
function openChatOptions() {
  const o = { length: "", actions: "", plain: false, noEmoji: false, creativity: "", language: "", custom: "", ...chatOpts() };
  const seg = (k, opts) => `<div class="seg">${opts.map(([v, l]) => `<button data-o="${k}" data-v="${v}" class="${String(o[k] || "") === v ? "on" : ""}">${l}</button>`).join("")}</div>`;
  modal(`<h2>Chat options</h2>
    <p>How the AI writes its replies in every chat (and how they're read aloud).</p>
    <div class="opt-grid">
      <div><b>Reply length</b><div class="small muted">Short works well for voice chat.</div></div>
      ${seg("length", [["", "Any"], ["short", "Short"], ["medium", "Medium"], ["long", "Long"]])}
      <div><b>Actions and narration</b><div class="small muted">Things like *smiles* or (laughs).</div></div>
      ${seg("actions", [["", "Allow"], ["noread", "Don't read aloud"], ["remove", "Spoken words only"]])}
      <div><b>Creativity</b><div class="small muted">Focused sticks to the point; Creative surprises more.</div></div>
      ${seg("creativity", [["focused", "Focused"], ["", "Normal"], ["creative", "Creative"]])}
      <div><b>Plain text</b><div class="small muted">No headings, lists or bold. Nicer to listen to.</div></div>
      <input type="checkbox" class="switch" id="oPlain" ${o.plain ? "checked" : ""}>
      <div><b>Sounds</b><div class="small muted">Let replies laugh, sigh, gasp… out loud. Needs Mynah's <b>Chatterbox Turbo</b> engine (Settings → Voice)${soundsLive() || chatOpts().noSounds ? "" : ": not on right now"}.</div></div>
      <input type="checkbox" class="switch" id="oSounds" ${o.noSounds ? "" : "checked"}>
      <div><b>Game sounds</b><div class="small muted">Grunts, yells, screams, growls, moans, sobs… in replies, made by the 🎭 Sound board. Works with any voice (and plays Turbo's sounds for voices that can't).</div></div>
      <input type="checkbox" class="switch" id="oGame" ${o.gameSounds ? "checked" : ""}>
      <div><b>No emoji</b></div>
      <input type="checkbox" class="switch" id="oEmoji" ${o.noEmoji ? "checked" : ""}>
      <div><b>Always reply in</b><div class="small muted">Leave empty to match your language.</div></div>
      <input id="oLang" placeholder="e.g. English, Spanish" value="${esc(o.language || "")}">
    </div>
    <label class="small muted" style="display:block;margin-top:14px">Your own rules for every reply (optional)</label>
    <textarea id="oCustom" rows="4" style="width:100%;font:inherit;border-radius:8px;border:1px solid var(--line);padding:8px;background:var(--panel);color:var(--text)" placeholder="e.g. Call me Sam. Use British spelling. Never end with a question.">${esc(o.custom || "")}</textarea>
    <p class="small" style="margin-top:8px">Characters' own instructions still apply. Coding (the Code page) isn't affected.</p>
    <div class="actions"><button class="link small" id="oReset">Reset all</button><span class="spacer"></span><button class="btn" data-close>Cancel</button><button class="btn primary" id="oSave">Save</button></div>`, (close) => {
    $("#modalBox").classList.add("wide-ish");
    $("#modalBox").querySelectorAll("[data-o]").forEach((b) => (b.onclick = () => {
      o[b.dataset.o] = b.dataset.v;
      b.parentElement.querySelectorAll("button").forEach((x) => x.classList.toggle("on", x === b));
    }));
    $("#oReset").onclick = () => { Object.assign(o, { length: "", actions: "", plain: false, noEmoji: false, creativity: "", language: "", custom: "", noSounds: false, gameSounds: false }); close(); saveOpts(o); };
    const saveOpts = async (v) => {
      const r = await act("chat-options", { options: v });
      if (r) { S.config.chatOptions = r; toast("Chat options saved"); drawChat(); }
    };
    $("#oSave").onclick = async () => {
      Object.assign(o, { noSounds: !$("#oSounds").checked, gameSounds: $("#oGame").checked, plain: $("#oPlain").checked, noEmoji: $("#oEmoji").checked, language: $("#oLang").value.trim(), custom: $("#oCustom").value });
      close(); saveOpts(o);
    };
  });
}

// ----- how full the model's memory is, and summaries of older messages -----
function ctxSize() { return (S && (S.config.contextLength || +S.ollama.contextEnv)) || 4096; }   // Ollama's default is small
function estTokens(t) { return Math.ceil(String(t || "").length / 3.6); }
function memUse(c) {
  c = c || chat.cur;
  if (!c) return 0;
  let n = 300;   // the AI's own instructions
  for (const id of castOf(c)) { const ch = charById(id); if (ch) n += estTokens(ch.instructions); }
  n += estTokens(c.summary);
  for (const m of (c.messages || []).slice(c.summaryUpTo || 0)) n += estTokens(m.content) + 8 + (m.images ? m.images.length * 300 : 0);
  return n;
}
const fmtK = (n) => (n >= 1024 ? Math.round(n / 1024) + "K" : String(n));
function drawMemory() {
  const box = $("#memMeter"), warn = $("#memWarn");
  if (!box) return;
  const c = chat.cur;
  if (!c || !c.messages.length) { box.hidden = true; if (warn) warn.hidden = true; return; }
  const used = memUse(), size = ctxSize(), pct = Math.min(100, Math.round((used / size) * 100));
  box.hidden = false;
  box.className = "mem-meter " + (pct >= 95 ? "bad" : pct >= 75 ? "warn" : "");
  box.innerHTML = `<span title="Roughly how much of the model's working memory this chat fills. Past 100%, the oldest messages are quietly forgotten.">🧠 Memory: about ${pct}% of ${fmtK(size)}${c.summary ? " · 📝 summarized" : ""}</span><span class="mem-bar"><i style="width:${pct}%"></i></span>`;
  const dismissed = c.memDismissed && c.memDismissed >= c.messages.length - 4;
  if (warn) {
    const show = pct >= 75 && !dismissed && !chat.streaming && c.messages.length - (c.summaryUpTo || 0) > 6;
    warn.hidden = !show;
    if (show) warn.innerHTML = `<span>🧠 This chat fills about ${pct}% of the model's memory. Soon it will start forgetting the oldest messages.</span>
      <button class="btn primary sm" data-summ>📝 Summarize older messages</button><label class="small muted row" style="gap:4px"><input type="checkbox" data-autosum ${localStorage.getItem("autoSum") === "1" ? "checked" : ""}> Do this automatically</label><button class="link small" data-memx>Not now</button>`;
  }
}
async function summarizeOlder(quiet) {
  const c = chat.cur;
  if (!c || chat.summarizing) return false;
  const keep = 6;                                   // the newest messages stay word for word
  const upTo = c.messages.length - keep;
  if (upTo <= (c.summaryUpTo || 0)) { if (!quiet) toast("Nothing older to summarize yet."); return false; }
  chat.summarizing = true;
  if (!quiet) toast("Summarizing the older messages…");
  const w = $("#memWarn"); if (w) w.innerHTML = '<span><span class="spin"></span> Summarizing the older messages…</span>';
  try {
    const r = await api("/api/action", { action: "chat-summarize", chat: { ...c, model: chat.model }, upTo });
    c.summary = r.summary; c.summaryUpTo = r.upTo;
    await act("chat-save", { chat: c });
    if (!quiet) toast("Done. The AI now keeps a summary of the older messages.");
    return true;
  } catch (e) { toast("Couldn't summarize: " + (e.message || e), true); return false; }
  finally { chat.summarizing = false; drawChat(); drawMemory(); }
}
function showSummary() {
  const c = chat.cur;
  if (!c || !c.summary) return;
  modal(`<h2>📝 Summary of the older messages</h2><p style="white-space:pre-wrap;color:var(--text)">${esc(c.summary)}</p>
    <p class="small">The AI sees this summary instead of the ${c.summaryUpTo} messages above the line. They're still here for you to read.</p>
    <div class="actions"><button class="btn" id="mSumRedo">Summarize again (up to now)</button><button class="btn danger" id="mSumClear">Forget the summary</button><button class="btn primary" data-close>OK</button></div>`, (close) => {
    $("#mSumRedo").onclick = async () => { close(); await summarizeOlder(); };
    $("#mSumClear").onclick = async () => { c.summary = ""; c.summaryUpTo = 0; await act("chat-save", { chat: c }); close(); drawChat(); drawMemory(); toast("The AI sees all the messages again (as many as fit)."); };
  });
}

async function sendChat(spoken) {
  const ta = $("#chatIn");
  const text = ta.value.trim();
  if ((!text && !chat.images.length) || chat.streaming) return;
  if (!S || !S.ollama.running) return toast("Start the AI engine first (Health page)", true);
  if (!S.models.length) return toast("Download a model first (Models page)", true);
  if (chat.images.length) {
    const m = S.models.find((x) => x.name === chat.model);
    if (m && !m.vision) toast("This model may not be able to see pictures. Pick one marked 👁 on the Models page.", true);
  }
  ta.value = ""; ta.style.height = "auto";
  if (!chat.cur) chat.cur = newChatObj();
  if (localStorage.getItem("autoSum") === "1" && memUse() / ctxSize() >= 0.85) await summarizeOlder(true);
  const files = chat.attached.splice(0);
  const images = chat.images.splice(0).map((i) => i.data);
  drawAttached();
  const content = files.length ? files.map((f) => `File: ${f.path}\n\`\`\`\n${f.text}\n\`\`\``).join("\n\n") + "\n\n" + text : text;
  const um = { role: "user", content, files: files.map((f) => f.path), shown: text };
  if (images.length) um.images = images;
  if (spoken) um.spoken = true;
  chat.cur.messages.push(um);
  await runTurns();
}

function newChatObj() {
  const c = { id: "", title: "", model: chat.model, messages: [], character: chat.char || "", voice: "", cast: [], castVoices: {} };
  const ch = charById(c.character);
  if (ch && ch.greeting) c.messages.push({ role: "assistant", content: ch.greeting, greeting: true, char: c.character });
  return c;
}

// Ask the model for a reply to the chat as it stands. In a group chat, speaker
// says which character answers. Returns false if it was stopped or failed.
async function streamReply(speaker, opts) {
  opts = opts || {};
  const group = isGroup();
  if (speaker === undefined) speaker = chat.cur.character || "";
  chat.cur.model = chat.model;
  const curModel = S.models.find((m) => m.name === chat.model);
  const reply = { role: "assistant", content: "", thinking: "", started: Date.now(), noThink: !(curModel && curModel.thinks) };
  if (group) { speaker = SCENE; reply.scene = true; }
  chat.cur.messages.push(reply);
  const ctrl = new AbortController();
  chat.streaming = ctrl;
  $("#chatSend").textContent = "Stop";
  drawChat(); scrollChat(true);
  let last = 0;
  const replyKey = `c-${chat.cur.id || "new"}-${chat.cur.messages.length - 1}`;
  let reader = null;
  const voices = group ? [...new Set(castOf().map(voiceForChar).filter(Boolean))] : [currentVoice()].filter(Boolean);
  if ((voice.auto || talk.on) && voices.length) {
    stopReading();
    // Don't hold up the answer while a voice gets ready (Mynah can take a while to start):
    // the text streams in straight away, and reading starts once the voices are ready.
    reader = newReader(replyKey, voices[0]);
    reader.scene = group;
    reader.gate = Promise.all(voices.map(voiceReadyOnce)).then((oks) => { const ok = oks.some(Boolean); if (!ok) reader.stop(); return ok; });
  }
  drawCast();
  try {
    const r = await fetch("/api/chat/stream", { method: "POST", signal: ctrl.signal, headers: { "X-AICM-Token": TOKEN, "Content-Type": "application/json" },
      body: JSON.stringify(Object.assign({ model: chat.model, messages: chat.cur.messages.slice(chat.cur.summaryUpTo || 0, -1), summary: chat.cur.summary || "", think: chat.think, character: chat.cur.character || "" },
        group ? { speaker: SCENE, cast: castOf(), continue: !!opts.cont } : {}, opts.redo ? { strict: true } : {})) });
    const rd = r.body.getReader(); const dec = new TextDecoder(); let buf = "";
    for (;;) {
      const { value, done } = await rd.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let i;
      while ((i = buf.indexOf("\n")) >= 0) {
        const line = buf.slice(0, i); buf = buf.slice(i + 1);
        if (!line.trim()) continue;
        let j; try { j = JSON.parse(line); } catch (e) { continue; }
        if (j.error) reply.error = j.error;
        if (j.message) {
          const t = j.message.thinking || "", c = j.message.content || "";
          if (t && !reply.thinkStart) reply.thinkStart = Date.now();
          if (c && reply.thinkStart && !reply.thinkMs) reply.thinkMs = Date.now() - reply.thinkStart;
          reply.content += c; reply.thinking += t;
        }
      }
      if (Date.now() - last > 60) { last = Date.now(); drawChat(); scrollChat(); if (reader) reader.feed(reply.content, false); }
    }
  } catch (e) {
    if (e.name !== "AbortError") reply.error = "Lost connection to the AI engine.";
  }
  if (!reply.content && !reply.error && ctrl.signal.aborted) reply.content = "_(stopped)_";
  // Broke character (or a scene lost its [Name] tags)? Quietly redo it once, with a firmer reminder.
  const broke = !ctrl.signal.aborted && !reply.error && !opts.redo && brokeCharacter(reply, group);
  if (broke) {
    if (reader) reader.stop();
    chat.cur.messages.splice(chat.cur.messages.indexOf(reply), 1);
    chat.streaming = null;
    $("#chatSend").textContent = "Send";
    toast(broke === "format" ? "↻ The reply lost the character names, so it was redone" : "↻ The reply broke character, so it was redone");
    return streamReply(group ? undefined : speaker, { ...opts, redo: true });
  }
  chat.streaming = null;
  $("#chatSend").textContent = "Send";
  if (reply.thinkStart && !reply.thinkMs) reply.thinkMs = Date.now() - reply.thinkStart;
  if (!reply.thinking) delete reply.thinking;
  delete reply.started; delete reply.thinkStart; delete reply.noThink;
  if (reader) { if (ctrl.signal.aborted || reply.error) reader.stop(); else reader.feed(reply.content, true); }
  drawChat(); scrollChat();
  if (!chat.cur.title) {
    const first = chat.cur.messages.find((m) => m.role === "user");
    const t = ((first && (first.shown || first.content)) || "").replace(/\s+/g, " ").trim();
    chat.cur.title = t.length > 60 ? t.slice(0, 60) + "…" : t || (first && first.files && first.files.length ? first.files.join(", ") : first && first.images ? "Picture" : "Chat");
  }
  const saved = await act("chat-save", { chat: chat.cur });
  if (saved) {
    chat.cur.id = saved.id; chat.cur.title = saved.title; $("#chatTitle").textContent = saved.title;
    try { localStorage.setItem("chatOpen", saved.id); } catch {}
    if (reader && !reader.ended) reader.key = `c-${saved.id}-${chat.cur.messages.indexOf(reply)}`;
    await loadChats(); drawChatList(); drawChat();
  }
  drawCast();
  const ok = !ctrl.signal.aborted && !reply.error;
  // Voice chat: listen again once the (last) reply has been read (or straight away if nothing reads it).
  if (talk.on && !ctrl.signal.aborted && opts.last !== false) {
    if (reader && !reader.ended) reader.afterEnd = () => talkListen();
    else talkListen();
  }
  return ok;
}

// Did a reply drop its character? "format" = a scene without [Name] lines; "role" = "as an AI…".
const OUT_OF_ROLE = /\b(as an ai\b|as an artificial intelligence|as a (large )?language model|i('| a)m (just )?an ai\b|i('| a)m a (large )?language model|i can(not|'t) (role-?play|pretend to be))/i;
function brokeCharacter(reply, group) {
  const t = String(reply.content || "");
  if (!t.trim()) return "";
  if (group) {
    const names = castOf().map((id) => nameOf(id).toLowerCase());
    const tagged = t.split("\n").some((l) => {
      const m = l.match(/^\s*(?:\*\*)?\[([^\]\n]{1,60})\]/) || l.match(/^\s*\**([^:*\n]{1,40}?)\**\s*:\s/);
      return m && names.includes(m[1].split(/[,(]/)[0].trim().toLowerCase());
    });
    if (!tagged) return "format";
  }
  const hasChar = group ? castOf().some((id) => charById(id)) : !!charById(chat.cur.character);
  if (hasChar && OUT_OF_ROLE.test(t)) return "role";
  return "";
}

// ↻ Regenerate: replace the last reply with a new one.
async function regenerate() {
  if (chat.streaming || !chat.cur) return;
  const msgs = chat.cur.messages;
  stopReading();
  if (isGroup()) {
    // Just the last reply, by the same character.
    const last = msgs[msgs.length - 1];
    if (!last || last.role !== "assistant" || last.greeting) return;
    msgs.pop();
    const before = msgs[msgs.length - 1];
    await streamReply(undefined, { last: true, cont: !before || before.role !== "user" });
    return;
  }
  while (msgs.length && msgs[msgs.length - 1].role === "assistant" && !msgs[msgs.length - 1].greeting) msgs.pop();
  if (!msgs.length || msgs[msgs.length - 1].role !== "user") return;
  await streamReply();
}

// ✎ Edit: change one of your messages; everything after it is replaced by a new reply.
function editMessage(idx) {
  if (chat.streaming || !chat.cur) return;
  const m = chat.cur.messages[idx];
  if (!m || m.role !== "user") return;
  const el = document.querySelector(`[data-msgidx="${idx}"] .bubble`);
  if (!el) return;
  let shown = m.shown;
  if (shown === undefined) shown = m.files && m.files.length ? m.content.replace(/^(File: [^\n]*\n```[\s\S]*?```\n\n)+/, "") : m.content;
  el.innerHTML = `<textarea class="edit-msg" rows="3"></textarea><div class="row" style="justify-content:flex-end;margin-top:6px;gap:6px"><button class="btn sm" data-editcancel>Cancel</button><button class="btn primary sm" data-editsave>Send</button></div>`;
  const ta = el.querySelector("textarea");
  ta.value = shown; ta.style.height = Math.min(ta.scrollHeight + 4, 320) + "px"; ta.focus();
  const save = async () => {
    const t = ta.value.trim();
    if (!t) return;
    const filesPart = m.files && m.files.length ? m.content.slice(0, m.content.length - (shown || "").length) : "";
    chat.cur.messages = chat.cur.messages.slice(0, idx);
    if (chat.cur.summary && idx < (chat.cur.summaryUpTo || 0)) { chat.cur.summary = ""; chat.cur.summaryUpTo = 0; toast("The summary covered that message, so it was cleared."); }
    chat.cur.messages.push({ ...m, content: filesPart + t, shown: t });
    stopReading();
    await runTurns();
  };
  el.querySelector("[data-editsave]").onclick = save;
  el.querySelector("[data-editcancel]").onclick = () => drawChat();
  ta.onkeydown = (e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); save(); } else if (e.key === "Escape") drawChat(); };
}

// ----- Code (built-in assistant) -----
const code = { project: localStorage.getItem("codeProj") || "", model: "", state: null, version: -1, timer: null, approval: "ask" };

function updateCodeTop() {
  const ps = $("#codeProj"), ms = $("#codeModel");
  if (!ps || !S) return;
  const pr = S.config.projects.find((x) => x.id === code.project);
  const nb = $("#codeNotes");
  if (nb) nb.textContent = pr && pr.notes ? "📝 Notes ●" : "📝 Notes";
  const cc = $("#codeCheck");
  if (cc && document.activeElement !== cc) cc.checked = !(pr && pr.noAutoCheck);
  if (document.activeElement !== ps) {
    const h = S.config.projects.map((p) => `<option value="${esc(p.id)}" ${p.id === code.project ? "selected" : ""}>${esc(p.name)}</option>`).join("") + `<option value="__add">＋ Add a folder…</option><option value="__new">＋ New project…</option>`;
    if (ps.dataset.h !== h) { ps.innerHTML = h; ps.dataset.h = h; }
  }
  if (document.activeElement !== ms) {
    if (!code.model || !S.models.some((m) => m.name === code.model)) code.model = S.config.defaultModel || (S.models[0] && S.models[0].name) || "";
    const h = S.models.length ? S.models.map((m) => `<option value="${esc(m.name)}" ${m.name === code.model ? "selected" : ""}>${esc(m.title)}${m.thinks ? " 🧠" : ""}${m.tools === false ? " (can't edit files)" : ""}</option>`).join("") : "<option>No models yet</option>";
    if (ms.dataset.h !== h) { ms.innerHTML = h; ms.dataset.h = h; }
  }
}

async function renderCode(el) {
  if (!S) return;
  if (!code.project || !S.config.projects.some((p) => p.id === code.project)) code.project = (S.config.projects[0] || {}).id || "";
  if (!el.dataset.built) {
    el.dataset.built = "1";
    el.innerHTML = `<div class="code-wrap">
      <aside class="files-pane" id="filesPane">
        <div class="pane-head">Files<span class="spacer"></span><button class="btn ghost sm" id="treeRefresh" title="Refresh">⟳</button><button class="btn ghost sm" id="treeHide" title="Hide">⟨</button></div>
        <div class="tree" id="tree"></div>
      </aside>
      <div class="code-main">
      <div class="code-top">
        <button class="btn ghost sm" id="treeShow" title="Show files" hidden>☰ Files</button>
        <select id="codeProj" title="Project"></select>
        <select id="codeModel" title="Model"></select>
        <select id="codeApproval" title="When the assistant needs your OK">
          <option value="ask" title="Ask before every change">Ask first</option>
          <option value="auto-edit" title="Edit files freely, ask before commands">Auto-edit</option>
          <option value="auto" title="Do everything without asking">Full auto</option></select>
        <label class="row small" title="The assistant writes a plan for you to approve before changing anything" style="gap:5px;cursor:pointer"><input type="checkbox" id="codePlan"> Plan first</label>
        <label class="row small" title="After the assistant changes files, check them for mistakes (syntax errors, broken JSON) and have it fix what it finds. Set a custom check command in 📝 Notes" style="gap:5px;cursor:pointer"><input type="checkbox" id="codeCheck"> Auto-check</label>
        <button class="btn sm" id="codeNotes" title="Notes the assistant reads every session">📝 Notes</button>
        <button class="btn sm" id="codeProtect" title="Safety: containment and protected files">🔒</button>
        <button class="btn sm" id="codeActivity" title="Everything that happened in this project">📜</button>
        <span class="spacer"></span>
        <span class="ctx-meter" id="ctxMeter" hidden><span class="ctx-bar"><i></i></span><span class="ctx-txt"></span></span>
        <span class="grp"><button class="btn primary sm" id="runBtn" title="Run this project">▶ Run</button><button class="btn sm" id="runEdit" title="Change how it runs">✎</button></span>
        <button class="btn sm" id="codeUndo" title="Put back every file the assistant changed in this session">↶ Undo</button>
        <button class="btn sm" id="codeHistory" title="Past sessions">🕘</button>
        <button class="btn sm" id="codeReset" title="Start a new session">＋ New</button>
      </div>
      <div class="chat-scroll" id="codeScroll"><div class="chat-inner" id="codeMsgs"></div></div>
      <div class="chat-input"><div class="composer">
        <textarea id="codeIn" rows="1" placeholder="Describe what you want to build or change…  (Enter to send, Shift+Enter for a new line, Esc to stop)"></textarea>
        <button class="btn primary" id="codeSend">Send</button></div>
        <div class="small faint" style="text-align:center;margin-top:6px">Works only inside the project folder. Every change can be undone. Drag files here to add them to the project.</div></div>
      </div>
      <aside class="viewer-pane" id="viewer" hidden>
        <div class="viewer-tabs" id="vTabs"></div>
        <div class="viewer-tool" id="vTool"></div>
        <div class="viewer-body" id="vBody"></div>
      </aside>
    </div>`;
    wireWorkspace();
    $("#codeProj").onchange = async (e) => {
      if (e.target.value === "__add") { await addProjectFlow(); go("code"); return; }
      if (e.target.value === "__new") { await newProjectFlow(); go("code"); return; }
      code.project = e.target.value; localStorage.setItem("codeProj", code.project); code.version = -1; resetWorkspace(); pollCode(true);
    };
    $("#codeModel").onchange = (e) => (code.model = e.target.value);
    $("#codeApproval").onchange = (e) => { code.approval = e.target.value; if (code.project) act("agent-settings", { projectId: code.project, approval: code.approval }); };
    $("#codeReset").onclick = async () => { if (code.project && (await act("agent-reset", { projectId: code.project }))) { code.version = -1; pollCode(true); toast("Started a new session. The old one is in History."); } };
    const ta = $("#codeIn");
    ta.oninput = () => { ta.style.height = "auto"; ta.style.height = Math.min(ta.scrollHeight, 220) + "px"; };
    ta.onkeydown = (e) => {
      if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendCode(); }
      else if (e.key === "Escape" && code.state && code.state.running) { e.preventDefault(); act("agent-stop", { projectId: code.project }); }
    };
    $("#codeSend").onclick = () => (code.state && code.state.running ? act("agent-stop", { projectId: code.project }) : sendCode());
    $("#codeMsgs").addEventListener("click", (e) => {
      const b = e.target.closest("[data-copy]");
      if (b) { navigator.clipboard.writeText(b.closest(".codeblock").querySelector("pre").textContent); b.textContent = "Copied"; setTimeout(() => (b.textContent = "Copy"), 1500); return; }
      const ap = e.target.closest("[data-approve]");
      if (ap) { act("agent-approve", { projectId: code.project, id: ap.dataset.approve, allow: ap.dataset.allow === "1", always: ap.dataset.always === "1" }); setTimeout(() => pollCode(true), 150); return; }
      const sg = e.target.closest("[data-suggest]");
      if (sg) { $("#codeIn").value = sg.dataset.suggest; sendCode(); return; }
      const un = e.target.closest("[data-undo]");
      if (un) { undoFrom(+un.dataset.undo); return; }
      const pl = e.target.closest("[data-plan]");
      if (pl) {
        if (pl.dataset.plan === "go") sendCode({ text: "Looks good. Go ahead with the plan.", plan: false });
        else { const ta = $("#codeIn"); ta.value = "Change the plan: "; ta.focus(); }
        return;
      }
      const of = e.target.closest("[data-openfile]");
      if (of) openFile(of.dataset.openfile);
    });
  }
  updateCodeTop();
  if (code.project && !code.treeLoaded) loadTree("");
  code.version = -1;
  pollCode(true);
}

async function pollCode(once) {
  clearTimeout(code.timer);
  if (page !== "code") return;
  if (code.project) {
    try {
      const st = await api("/api/action", { action: "agent-state", projectId: code.project });
      if (st.version !== code.version || st.projectId !== (code.state && code.state.projectId)) { code.state = st; code.version = st.version; drawCode(); }
    } catch (e) {}
  } else drawCode();
  code.timer = setTimeout(pollCode, code.state && code.state.running ? 350 : 2500);
}

const toolIcon = { check: "🔍", code_map: "🗺", delete_file: "🗑", move_file: "↪", preview_errors: "🐞", list_files: "📁", read_file: "📄", search: "🔎", write_file: "✏️", edit_file: "✏️", run_command: "▶" };
const statusBadge = (s) => ({ blocked: '<span class="badge bad">Blocked</span>', pending: '<span class="badge warn">Waiting for you</span>', running: '<span class="spin"></span>', done: '<span class="badge ok">Done</span>', rejected: '<span class="badge">Skipped</span>', error: '<span class="badge bad">Problem</span>' }[s] || "");

function diffHTML(d) {
  return `<div class="diff">${d.split("\n").filter((l, i, a) => !(i === a.length - 1 && l === "")).map((l) => {
    const c = l[0] === "+" ? "add" : l[0] === "-" ? "del" : l.startsWith("@@") ? "hunk" : "";
    return `<div class="${c}">${esc(l.startsWith("@@") ? "⋯" : l)}</div>`;
  }).join("")}</div>`;
}

// How full the model's working memory is. Near the top, answers get worse
// and older parts of the session get shortened, so suggest a fresh session.
function drawCtxMeter(st) {
  const el = $("#ctxMeter");
  if (!el) return;
  if (!st || !st.ctxUsed || !st.ctxMax) { el.hidden = true; return; }
  const pct = Math.min(100, Math.round((st.ctxUsed / st.ctxMax) * 100));
  el.hidden = false;
  el.className = "ctx-meter " + (pct >= 85 ? "bad" : pct >= 65 ? "warn" : "");
  el.querySelector("i").style.width = pct + "%";
  el.querySelector(".ctx-txt").textContent = `${pct}% memory`;
  el.title = `This session uses about ${st.ctxUsed.toLocaleString()} of the model's ${st.ctxMax.toLocaleString()} tokens of working memory.` +
    (pct >= 65 ? " It's getting full: older results are shortened automatically. Press ＋ New for a fresh start (the project notes carry over)." : "");
}

function drawCode() {
  const box = $("#codeMsgs");
  if (!box) return;
  const st = code.state;
  const send = $("#codeSend");
  if (send) send.textContent = st && st.running ? "Stop" : "Send";
  const ub = $("#codeUndo");
  if (ub) ub.disabled = !st || st.running || !(st.turns || []).some((t) => !t.undone && t.files && t.files.length);
  if (st && $("#codeApproval") && document.activeElement !== $("#codeApproval")) { $("#codeApproval").value = st.approval || "ask"; code.approval = st.approval || "ask"; }
  if (!code.project) {
    box.innerHTML = `<div class="chat-empty"><h2>Pick a project</h2><div>The assistant works inside one folder at a time.</div><div class="suggest"><button id="cNew">New project</button><button id="cAdd">Add an existing folder</button></div></div>`;
    $("#cNew").onclick = async () => { await newProjectFlow(); go("code"); };
    $("#cAdd").onclick = async () => { await addProjectFlow(); go("code"); };
    return;
  }
  const items = (st && st.items) || [];
  const riskBanner = S.projectRisk && S.projectRisk[code.project] ? `<div class="banner warn" style="margin-bottom:14px"><div class="banner-icon">⚠</div><div class="spacer"><b>This project is a very broad folder</b><div class="small muted">${esc(S.projectRisk[code.project])}</div></div></div>` : "";
  if (!items.length) {
    const p = S.config.projects.find((x) => x.id === code.project);
    const ready = S.ollama.running && S.models.length;
    box.innerHTML = riskBanner + `<div class="chat-empty"><h2>What should we build?</h2><div>Working in <b>${esc(p ? p.path : "")}</b>. ${ready ? "The assistant shows every change before saving it." : S.ollama.running ? "Download a model first (Models page)." : "Start the AI engine first (Health page)."}</div>
      ${ready ? `<div class="suggest">${["Explain how this project is organized", "Create a simple web page with a to-do list", "Find bugs and suggest fixes", "Add a README that explains how to run this"].map((t) => `<button data-suggest="${esc(t)}">${esc(t)}</button>`).join("")}</div>` : ""}</div>`;
    return;
  }
  const sc = $("#codeScroll");
  const atBottom = sc.scrollHeight - sc.scrollTop - sc.clientHeight < 160;
  const turnByItem = {};
  for (const t of st.turns || []) turnByItem[t.itemId] = t;
  box.innerHTML = riskBanner + items.map((it) => {
    if (it.kind === "user") {
      const t = turnByItem[it.id];
      const undo = t && t.files && t.files.length && !t.undone && !st.running ? `<button class="link undo-link" data-undo="${t.n}" title="${esc(t.files.join(", "))}">↶ Undo changes from here (${uniqCount(st.turns, t.n)} file${uniqCount(st.turns, t.n) === 1 ? "" : "s"})</button>` : t && t.undone ? `<div class="undo-link faint">Changes undone</div>` : "";
      return msgHTML({ role: "user", content: it.text, files: it.files }) + undo;
    }
    if (it.kind === "assistant") {
      const isLastPlan = it.plan && !st.running && it.id === lastAssistantId(items);
      return msgHTML({ role: "assistant", content: it.text, thinking: it.thinking, started: it.started, thinkStart: it.thinkStart, thinkMs: it.thinkMs, noThink: !st.canThink }, it.status === "running", `a-${st.sessionId}-${it.id}`) + (isLastPlan ? `<div class="banner" style="margin:-8px 0 18px"><div class="banner-icon">📋</div><div class="spacer"><b>Plan ready</b><div class="small muted">Nothing has been changed yet.</div></div><button class="btn" data-plan="change">✏ Change the plan</button><button class="btn primary" data-plan="go">✅ Go ahead</button></div>` : "");
    }
    if (it.kind === "error") return `<div class="banner warn" style="margin-bottom:12px"><div class="banner-icon">⚠</div><div class="spacer">${esc(it.text)}</div><button class="btn sm" data-copydiag2>Copy details</button></div>`;
    if (it.kind === "info") return `<div class="small muted" style="text-align:center;margin:8px 0 16px">${esc(it.text)}</div>`;
    const isEdit = it.tool === "write_file" || it.tool === "edit_file";
    const fileOp = it.tool === "delete_file" ? ["Delete this?", "Delete"] : it.tool === "move_file" ? ["Move this?", "Move"] : null;
    let body = "";
    if (isEdit && it.detail) body += diffHTML(it.detail);
    if (it.tool === "run_command" && it.detail) body += `<div class="cmd">&gt; ${esc(it.detail)}</div>`;
    if (it.risk) body += `<div class="risk ${esc(it.riskLevel || "danger")}"><span>${it.riskLevel === "network" ? "🌐" : "⚠"}</span><span>${esc(it.risk)}${it.riskLevel === "block" ? " It was not run, and can't be." : it.status === "pending" && it.riskLevel === "danger" ? " Check it carefully: this always asks, even in Full auto." : ""}</span></div>`;
    if (it.tool === "delete_file" && it.detail) body += it.detail.startsWith("- ") ? `<pre class="small" style="margin:8px 12px;max-height:160px;overflow:auto">${esc(it.detail)}</pre>` : diffHTML(it.detail);
    if (it.status === "pending") body += `<div class="approve-bar"><b class="small">${fileOp ? fileOp[0] : isEdit ? "Save this change?" : "Run this command?"}</b><span class="spacer"></span>
        <button class="btn sm" data-approve="${esc(it.id)}" data-allow="0">Skip</button>
        ${isEdit ? `<button class="btn sm" data-approve="${esc(it.id)}" data-allow="1" data-always="1" title="Stop asking about file changes in this session">Allow all edits</button>` : ""}
        <button class="btn ${it.riskLevel === "danger" ? "danger" : "primary"} sm" data-approve="${esc(it.id)}" data-allow="1">${fileOp ? fileOp[1] : isEdit ? "Save" : it.riskLevel === "danger" ? "Run anyway" : "Run"}</button></div>`;
    if (it.output && !isEdit) body += `<details ${it.tool === "run_command" ? "open" : ""}><summary>${it.status === "error" ? "Details" : "Output"}</summary><pre>${esc(it.output)}</pre></details>`;
    else if (it.output && it.status === "error") body += `<details open><summary>Details</summary><pre>${esc(it.output)}</pre></details>`;
    const open = it.path && it.status === "done" ? `<button class="btn ghost sm" data-openfile="${esc(it.path)}">View</button>` : "";
    return `<div class="toolrow ${it.status} ${it.status === "pending" && it.riskLevel === "danger" ? "danger" : ""}"><div class="toolrow-head"><span class="ic">${toolIcon[it.tool] || "•"}</span><span class="sum" title="${esc(it.summary)}">${esc(it.summary)}</span>${open}${statusBadge(it.status)}</div>${body}</div>`;
  }).join("") + (st.running && !items.some((i) => i.status === "pending" || i.status === "running") ? `<div class="think-block waiting"><div class="think-head"><span class="think-dot"></span><span class="think-label">Working…</span></div></div>` : "");
  afterThinkRender(box);
  drawCtxMeter(st);
  box.querySelectorAll("[data-copydiag2]").forEach((b) => (b.onclick = copyDiagnostics));
  onWorkspaceChange(st);
  if (atBottom || items.some((i) => i.status === "pending")) sc.scrollTop = sc.scrollHeight;
}

async function editProtection(projectId, addPath) {
  const pr = S.config.projects.find((x) => x.id === projectId);
  if (!pr) return toast("Pick a project first", true);
  const rules = (pr.protected || []).map((r) => ({ ...r }));
  if (addPath && !rules.some((r) => r.pattern === addPath)) rules.push({ pattern: addPath, hide: false });
  let allow = !!pr.allowSecrets;
  let iso = pr.isolation || "contained";
  const isoOpts = [
    ["contained", "Contained (recommended)", "Temp files, download caches and “global” installs stay in a hidden .sandbox folder inside the project. Python packages go into the project’s own .venv. Commands that mention other folders always ask first."],
    ["locked", "Locked to this folder", "Everything in Contained, plus commands that mention other folders are refused" + (S.app.os === "windows" ? ", and Windows itself stops commands from writing anywhere outside the project." : ".") + " Some tools that insist on writing to your user folder may not work."],
    ["off", "Off", "Commands use your normal settings and can install things for your whole computer (they still ask first)."],
  ];
  const draw = () => {
    modal(`<h2>Safety for ${esc(pr.name)}</h2>
      <h3 style="margin:4px 0 6px">Keep this project contained</h3>
      <div class="iso-opts">${isoOpts.map(([v, t, d]) => `<label class="iso-opt ${iso === v ? "on" : ""}"><input type="radio" name="iso" value="${v}" ${iso === v ? "checked" : ""}><span><b>${t}</b><br><span class="small muted">${d}</span></span></label>`).join("")}</div>
      <h3 style="margin:18px 0 6px">Protected files</h3>
      <p style="margin-top:0">The assistant can't change these. Tick "Hide" to stop it reading them too. Use a folder name ending in / for a whole folder (e.g. <code>assets/</code>), or wildcards (e.g. <code>*.db</code>).</p>
      <div id="rulesBox">${rules.length ? rules.map((r, i) => `<div class="rules-row"><input type="text" data-pat="${i}" value="${esc(r.pattern)}" style="flex:1">
        <label class="small row" style="gap:4px"><input type="checkbox" data-hide="${i}" ${r.hide ? "checked" : ""}>Hide</label><button class="btn ghost sm" data-rm="${i}">✕</button></div>`).join("") : `<div class="small muted" style="padding:6px 0">No protected files yet.</div>`}</div>
      <div class="row" style="margin-top:10px"><input type="text" id="newPat" placeholder="Add a file or folder, e.g. assets/ or config.json" style="flex:1"><button class="btn" id="addPat">Add</button></div>
      <label class="row small" style="margin-top:16px;gap:8px;align-items:flex-start"><input type="checkbox" id="allowSec" ${allow ? "checked" : ""} style="margin-top:3px">
        <span>Let the assistant see password and key files<br><span class="muted">By default, files like .env, *.key, *.pem and id_rsa are hidden from the assistant and can't be changed by it.</span></span></label>
      <p class="small faint" style="margin:12px 0 0">Note: protected files cover the assistant's own file tools. Commands it runs could still touch them, which is why commands ask for your OK.</p>
      <div class="actions"><button class="btn" data-close>Cancel</button><button class="btn primary" id="saveRules">Save</button></div>`, (close) => {
      const sync = () => {
        $("#modalBox").querySelectorAll("[data-pat]").forEach((i) => (rules[+i.dataset.pat].pattern = i.value));
        $("#modalBox").querySelectorAll("[data-hide]").forEach((i) => (rules[+i.dataset.hide].hide = i.checked));
        allow = $("#allowSec").checked;
        const r = $("#modalBox").querySelector("[name=iso]:checked"); if (r) iso = r.value;
      };
      $("#modalBox").querySelectorAll("[name=iso]").forEach((r) => (r.onchange = () => { sync(); draw(); }));
      $("#modalBox").querySelectorAll("[data-rm]").forEach((b) => (b.onclick = () => { sync(); rules.splice(+b.dataset.rm, 1); draw(); }));
      const add = () => { sync(); const v = $("#newPat").value.trim(); if (v) { rules.push({ pattern: v, hide: false }); draw(); } };
      $("#addPat").onclick = add;
      $("#newPat").onkeydown = (e) => { if (e.key === "Enter") add(); };
      $("#saveRules").onclick = async () => {
        sync();
        if ((pr.isolation || "contained") !== iso && !(await act("project-isolation", { projectId, level: iso }))) return;
        if (await act("protect-set", { projectId, rules: rules.filter((r) => r.pattern.trim()), allowSecrets: allow }, "Safety settings saved")) { close(); await refresh(); if (page === "code") refreshTree(); }
      };
    });
  };
  draw();
}

const actIcon = { create: "✨", edit: "✏️", command: "▶", blocked: "⛔", run: "🏃", undo: "↶", save: "💾", session: "💬", protect: "🔒" };
const actGroups = { all: null, changes: ["create", "edit", "save", "undo"], commands: ["command", "run"], blocked: ["blocked"], conversation: ["session"] };
async function openActivity() {
  if (!code.project) return toast("Pick a project first", true);
  code.actFilter = code.actFilter || "all";
  code.activity = (await act("activity", { projectId: code.project })) || [];
  code.showActivity = true;
  openViewer("activity");
}
function drawActivityTab() {
  const list = (code.activity || []).filter((e) => !actGroups[code.actFilter] || actGroups[code.actFilter].includes(e.kind));
  $("#vTool").innerHTML = `<div class="chips">${Object.keys(actGroups).map((k) => `<button class="chip ${code.actFilter === k ? "on" : ""}" data-af="${k}">${k[0].toUpperCase() + k.slice(1)}</button>`).join("")}</div>
    <span class="spacer"></span><button class="btn ghost sm" id="actRefresh">⟳</button><button class="btn sm" id="actExport">Export</button>`;
  let html = "", day = "";
  for (const e of list) {
    const d = new Date(e.time);
    const ds = d.toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" });
    if (ds !== day) { day = ds; html += `<div class="act-day">${esc(ds)}</div>`; }
    const body = e.detail ? `<details><summary>${esc(e.text)}</summary><pre>${esc(e.detail)}</pre></details>` : esc(e.text);
    html += `<div class="act-row"><span class="t">${d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" })}</span><span class="i">${actIcon[e.kind] || "•"}</span><div style="flex:1;min-width:0">${body}</div>${e.path ? `<button class="btn ghost sm" data-openfile="${esc(e.path)}">View</button>` : ""}</div>`;
  }
  $("#vBody").innerHTML = html || `<div class="empty">Nothing here yet. Changes, commands and runs in this project will be listed here.</div>`;
  $("#vTool").querySelectorAll("[data-af]").forEach((b) => (b.onclick = () => { code.actFilter = b.dataset.af; drawActivityTab(); }));
  $("#actRefresh").onclick = openActivity;
  $("#actExport").onclick = () => {
    const pr = S.config.projects.find((x) => x.id === code.project) || { name: "project" };
    const text = (code.activity || []).slice().reverse().map((e) => `${new Date(e.time).toLocaleString()}  [${e.kind}]  ${e.text}${e.detail ? "\n" + e.detail.split("\n").map((l) => "    " + l).join("\n") : ""}`).join("\n");
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([`Activity for ${pr.name}\n\n` + text], { type: "text/plain" }));
    a.download = `${pr.name.replace(/[^\w\- ]+/g, "")} activity.txt`;
    document.body.appendChild(a); a.click(); a.remove();
  };
  $("#vBody").querySelectorAll("[data-openfile]").forEach((b) => (b.onclick = () => openFile(b.dataset.openfile)));
}

// ----- Test bench -----
const bench = { tasks: null, run: null, history: [], timer: null, pick: null, minutes: 10, viewing: null };

async function renderBench(el) {
  if (!bench.tasks) bench.tasks = (await act("bench-tasks")) || [];
  const [st, hist] = await Promise.all([act("bench-state"), act("bench-history")]);
  bench.history = Array.isArray(hist) ? hist : [];
  if (st && st.id) bench.run = st;
  else if (!bench.run && bench.history.length) bench.run = bench.history[0];
  drawBench(el);
  pollBench();
}

function pollBench() {
  clearTimeout(bench.timer);
  if (page !== "bench") return;
  if (bench.run && bench.run.running) {
    bench.timer = setTimeout(async () => {
      const st = await act("bench-state");
      if (st && st.id) {
        const was = bench.run.running;
        bench.run = st;
        if (was && !st.running) { const h = await act("bench-history"); if (Array.isArray(h)) bench.history = h; }
        if (!bench.viewing || bench.viewing === st.id) drawBench($("#page-bench"), true);
      }
      pollBench();
    }, 1000);
  }
}

const benchModels = () => (S.models || []).filter((m) => m.tools !== false);
function benchScoreCls(r) { return !r.total ? "" : r.score === r.total ? "ok" : r.score * 2 >= r.total ? "warn" : "bad"; }
const fmtDur = (s) => (s >= 60 ? `${Math.floor(s / 60)}m ${String(Math.round(s % 60)).padStart(2, "0")}s` : `${Math.round(s)}s`);

function drawBench(el, liveOnly) {
  if (!el) return;
  const run = bench.run;
  const ms = benchModels();
  if (!bench.pick) bench.pick = { models: new Set(ms.filter((m) => m.default).map((m) => m.name).concat(ms.length ? [] : [])), tasks: new Set(bench.tasks.map((t) => t.ID)) };
  if (!bench.pick.models.size && ms.length) bench.pick.models.add(ms[0].name);
  const running = run && run.running;
  if (liveOnly && $("#benchMatrix")) { $("#benchMatrix").innerHTML = benchMatrix(run); wireBenchCells(); $("#benchHead").innerHTML = benchHead(run); wireBenchHead(); return; }
  const n = bench.pick.models.size * bench.pick.tasks.size;
  el.innerHTML = `<h1>Test bench</h1>
    <p class="lead">Give your models the same small coding jobs and see which one does best on this computer. The assistant works on each job on its own, in Full auto with Auto-check on, and anything risky is declined. Then the app checks the result: does the page run without errors, do the tests pass, is the output right.</p>
    ${running ? "" : `<div class="card"><h2>New test</h2>
      <div class="bench-cols">
        <div><div class="setting-title" style="margin-bottom:6px">Models</div>
          ${ms.length ? ms.map((m) => `<label class="bench-pick"><input type="checkbox" data-bm="${esc(m.name)}" ${bench.pick.models.has(m.name) ? "checked" : ""}> ${esc(m.title)}${m.thinks ? " 🧠" : ""} <span class="faint small">${esc(m.params || "")}</span></label>`).join("") : `<div class="small muted">No models that can work on files yet. Download one on the Models page.</div>`}</div>
        <div><div class="setting-title" style="margin-bottom:6px">Jobs</div>
          ${bench.tasks.map((t) => `<label class="bench-pick" title="${esc(t.Prompt)}"><input type="checkbox" data-bt="${esc(t.ID)}" ${bench.pick.tasks.has(t.ID) ? "checked" : ""}> <span><b>${esc(t.Title)}</b><br><span class="small muted">${esc(t.About)}</span></span></label>`).join("")}</div>
      </div>
      <div class="row" style="margin-top:14px;gap:10px;flex-wrap:wrap">
        <span class="small muted">Time limit per job</span>
        <div class="seg">${[5, 10, 20, 30].map((m) => `<button data-bmin="${m}" class="${bench.minutes === m ? "on" : ""}">${m} min</button>`).join("")}</div>
        <span class="spacer"></span>
        <span class="small muted">${n} job${n === 1 ? "" : "s"}, up to ${fmtDur(n * bench.minutes * 60)}</span>
        <button class="btn primary" id="benchGo" ${n && S.ollama.running ? "" : "disabled"}>▶ Start test</button>
      </div>
      <p class="small faint" style="margin:10px 0 0">Each job gets its own folder in <span class="mono">${esc(S.config.projectsRoot)}${S.app.os === "windows" ? "\\" : "/"}Test bench</span>, so you can open and try what each model made. For fair speed numbers, close games and other heavy programs while it runs.</p>
    </div>`}
    ${run ? `<div class="card"><div class="row" id="benchHead">${benchHead(run)}</div><div id="benchMatrix">${benchMatrix(run)}</div></div>` : ""}
    ${bench.history.length > 1 || (bench.history.length && (!run || run.id !== bench.history[0].id)) ? `<div class="card"><h2>Earlier tests</h2>${bench.history.map((h) => {
      const tot = h.results.reduce((t, r) => t + r.score, 0), all = h.results.reduce((t, r) => t + r.total, 0);
      return `<button class="bench-hist ${run && run.id === h.id ? "on" : ""}" data-bh="${esc(h.id)}"><span>${new Date(h.started).toLocaleString()}</span><span class="muted small">${h.models.map(esc).join(", ")}</span><span class="spacer"></span><span class="badge ${all ? (tot === all ? "ok" : tot * 2 >= all ? "warn" : "bad") : ""}">${all ? Math.round((tot / all) * 100) + "%" : "–"}</span></button>`;
    }).join("")}</div>` : ""}`;
  el.querySelectorAll("[data-bm]").forEach((c) => (c.onchange = () => { c.checked ? bench.pick.models.add(c.dataset.bm) : bench.pick.models.delete(c.dataset.bm); drawBench(el); }));
  el.querySelectorAll("[data-bt]").forEach((c) => (c.onchange = () => { c.checked ? bench.pick.tasks.add(c.dataset.bt) : bench.pick.tasks.delete(c.dataset.bt); drawBench(el); }));
  el.querySelectorAll("[data-bmin]").forEach((b) => (b.onclick = () => { bench.minutes = +b.dataset.bmin; drawBench(el); }));
  el.querySelectorAll("[data-bh]").forEach((b) => (b.onclick = () => { bench.run = bench.history.find((h) => h.id === b.dataset.bh); bench.viewing = bench.run.id; drawBench(el); }));
  const go = $("#benchGo");
  if (go) go.onclick = async () => {
    const r = await act("bench-start", { models: [...bench.pick.models], tasks: bench.tasks.filter((t) => bench.pick.tasks.has(t.ID)).map((t) => t.ID), minutes: bench.minutes });
    if (r) { bench.run = r; bench.viewing = null; drawBench(el); pollBench(); }
  };
  wireBenchCells(); wireBenchHead();
}

function benchHead(run) {
  const done = run.results.filter((r) => r.status === "done").length;
  return `<h2 style="margin:0">${run.running ? `<span class="spin"></span>&nbsp; Testing… ${done}/${run.results.length}` : `Results`} <span class="faint small" style="font-weight:normal">${new Date(run.started).toLocaleString()}</span></h2><span class="spacer"></span>
    ${run.running ? `<button class="btn" id="benchStop">Stop</button>` : `<button class="btn" id="benchCopy">Copy report</button>`}`;
}
function wireBenchHead() {
  const s = $("#benchStop"); if (s) s.onclick = () => act("bench-stop");
  const c = $("#benchCopy"); if (c) c.onclick = () => { navigator.clipboard.writeText(benchReport(bench.run)); toast("Report copied. Paste it anywhere to share it."); };
}

function benchMatrix(run) {
  const title = (id) => ((bench.tasks || []).find((t) => t.ID === id) || { Title: id }).Title;
  const cell = (r) => {
    if (!r) return "<td></td>";
    const i = run.results.indexOf(r);
    if (r.status === "waiting") return `<td class="bcell faint">waiting</td>`;
    if (r.status === "running") return `<td class="bcell live"><span class="spin"></span> ${fmtDur(r.seconds || 0)}<div class="small muted">${esc(r.live || "")}</div></td>`;
    if (r.status === "stopped" && !r.total) return `<td class="bcell faint" data-bi="${i}">stopped</td>`;
    if (r.status === "error") return `<td class="bcell" data-bi="${i}"><span class="badge bad">error</span></td>`;
    return `<td class="bcell" data-bi="${i}"><span class="badge ${benchScoreCls(r)}">${r.score}/${r.total}</span><div class="small muted">${fmtDur(r.seconds)} · ${r.steps} steps${r.note ? " · ⚠" : ""}</div></td>`;
  };
  const head = `<tr><th></th>${run.models.map((m) => `<th>${esc(((S.models || []).find((x) => x.name === m) || { title: m }).title)}</th>`).join("")}</tr>`;
  const rows = run.tasks.map((t) => `<tr><th class="bt">${esc(title(t))}</th>${run.models.map((m) => cell(run.results.find((r) => r.model === m && r.task === t))).join("")}</tr>`).join("");
  const sum = run.models.map((m) => {
    const rs = run.results.filter((r) => r.model === m && r.status === "done");
    const sc = rs.reduce((t, r) => t + r.score, 0), tot = rs.reduce((t, r) => t + r.total, 0);
    const time = rs.reduce((t, r) => t + r.seconds, 0);
    const tps = rs.filter((r) => r.tokPerSec).map((r) => r.tokPerSec);
    return `<td class="bcell"><b>${tot ? Math.round((sc / tot) * 100) + "%" : "–"}</b><div class="small muted">${rs.length ? fmtDur(time) + " total" : ""}${tps.length ? ` · ${Math.round(tps.reduce((a, b) => a + b, 0) / tps.length)} tok/s` : ""}</div></td>`;
  }).join("");
  return `<div class="table-wrap" style="margin-top:12px"><table class="bench-table">${head}${rows}<tr class="bsum"><th class="bt">Overall</th>${sum}</tr></table></div>
    <p class="small faint" style="margin:8px 0 0">Click a result to see what was checked, the files it made, and everything the assistant did.</p>`;
}

function wireBenchCells() {
  document.querySelectorAll("#benchMatrix [data-bi]").forEach((c) => (c.onclick = () => benchDetail(bench.run.results[+c.dataset.bi])));
}

async function benchDetail(r) {
  const t = (bench.tasks || []).find((x) => x.ID === r.task) || { Title: r.task, Prompt: "" };
  const st = r.projectId ? await api("/api/action", { action: "run-state", projectId: r.projectId }).catch(() => null) : null;
  modal(`<h2>${esc(t.Title)} <span class="faint" style="font-weight:normal">· ${esc(r.model)}</span></h2>
    <p class="small muted" style="margin-top:0">${esc(t.Prompt)}</p>
    <div class="bench-checks">${(r.checks || []).map((c) => `<div class="bench-check"><span class="${c.skipped ? "faint" : c.ok ? "ok-t" : "bad-t"}">${c.skipped ? "–" : c.ok ? "✓" : "✗"}</span><div style="flex:1;min-width:0">${esc(c.name)}${c.skipped ? ` <span class="faint small">(skipped: ${esc(c.detail)})</span>` : ""}${!c.ok && !c.skipped && c.detail ? `<pre class="small">${esc(c.detail)}</pre>` : ""}</div></div>`).join("") || `<div class="small muted">Not checked${r.status === "stopped" ? " (the test was stopped)" : ""}.</div>`}</div>
    <div class="small muted" style="margin-top:12px">${fmtDur(r.seconds || 0)} · ${r.steps} steps · ${r.tokens} tokens written${r.tokPerSec ? ` · ${Math.round(r.tokPerSec)} tokens/s` : ""}${r.problems ? ` · ${r.problems} problem${r.problems === 1 ? "" : "s"}` : ""}</div>
    ${r.note ? `<div class="banner warn" style="margin:10px 0 0"><div class="spacer small">${esc(r.note)}</div></div>` : ""}
    <div class="actions"><button class="btn" data-close>Close</button>
      ${r.projectId ? `<button class="btn" id="bdFolder">Open folder</button><button class="btn" id="bdLog">What it did</button>` : ""}
      ${st && st.preview ? `<button class="btn primary" id="bdPrev">Try it</button>` : ""}</div>`, () => {
    const f = $("#bdFolder"); if (f) f.onclick = () => act("open-folder", { id: r.projectId });
    const p = $("#bdPrev"); if (p) p.onclick = () => act("open-preview", { url: st.preview });
    const l = $("#bdLog"); if (l) l.onclick = () => benchTranscript(r);
  });
}

async function benchTranscript(r) {
  const s = await act("bench-transcript", { projectId: r.projectId, sessionId: r.sessionId });
  if (!s) return;
  const rows = (s.items || []).map((it) => {
    if (it.kind === "user") return `<div class="bt-row user">${esc(it.text.length > 600 ? it.text.slice(0, 600) + "…" : it.text)}</div>`;
    if (it.kind === "assistant") return (it.thinking ? `<details class="bt-row think"><summary>Thought${it.thinkMs ? " for " + fmtSecs(it.thinkMs) : ""}</summary><pre>${esc(it.thinking)}</pre></details>` : "") + (it.text ? `<div class="bt-row bubble">${md(it.text)}</div>` : "");
    if (it.kind === "tool") return `<details class="bt-row tool"><summary>${toolIcon[it.tool] || "•"} ${esc(it.summary || it.tool)} <span class="badge ${it.status === "done" ? "ok" : it.status === "error" || it.status === "blocked" ? "bad" : ""}">${esc(it.status || "")}</span></summary>${it.detail ? `<pre>${esc(it.detail.slice(0, 4000))}</pre>` : ""}${it.output ? `<pre>${esc(it.output.slice(0, 4000))}</pre>` : ""}</details>`;
    return `<div class="bt-row ${it.kind}">${esc(it.text || "")}</div>`;
  }).join("");
  modal(`<h2>What the assistant did</h2><div class="bench-log">${rows}</div><div class="actions"><button class="btn" id="btBack">Back</button><button class="btn primary" data-close>Close</button></div>`, () => {
    $("#btBack").onclick = () => benchDetail(r);
  });
}

function benchReport(run) {
  const title = (id) => ((bench.tasks || []).find((t) => t.ID === id) || { Title: id }).Title;
  let s = `# Test bench results (${new Date(run.started).toLocaleString()})\n\n${run.hardware}\nTime limit: ${run.minutes} min per job\n\n| Job | ${run.models.join(" | ")} |\n|---|${run.models.map(() => "---").join("|")}|\n`;
  for (const t of run.tasks) {
    s += `| ${title(t)} | ${run.models.map((m) => { const r = run.results.find((x) => x.model === m && x.task === t); return !r || r.status !== "done" ? (r ? r.status : "") : `${r.score}/${r.total} (${fmtDur(r.seconds)}, ${r.steps} steps)`; }).join(" | ")} |\n`;
  }
  s += `| **Overall** | ${run.models.map((m) => { const rs = run.results.filter((r) => r.model === m && r.status === "done"); const sc = rs.reduce((a, r) => a + r.score, 0), tot = rs.reduce((a, r) => a + r.total, 0); return tot ? `**${Math.round((sc / tot) * 100)}%**` : "–"; }).join(" | ")} |\n\n## Failed checks\n`;
  let any = false;
  for (const r of run.results) for (const c of r.checks || []) if (!c.ok && !c.skipped) { any = true; s += `- **${r.model} / ${title(r.task)}**: ${c.name}${c.detail ? "\n  ```\n  " + c.detail.slice(0, 800).replace(/\n/g, "\n  ") + "\n  ```" : ""}\n`; }
  if (!any) s += "None.\n";
  const notes = run.results.filter((r) => r.note);
  if (notes.length) s += `\n## Notes\n${notes.map((r) => `- ${r.model} / ${title(r.task)}: ${r.note}`).join("\n")}\n`;
  return s;
}

// ----- Storage page -----
async function renderStorage(el) {
  if (!el.dataset.loaded) el.innerHTML = `<h1>Storage</h1><p class="lead">Loading…</p>`;
  let r;
  try { r = await api("/api/action", { action: "storage" }); } catch (e) { return; }
  el.dataset.loaded = "1";
  if (page !== "storage") return;
  const appTotal = r.items.reduce((a, i) => a + i.size, 0);
  const maxModel = Math.max(1, ...r.models.map((m) => m.size));
  const gbs = (n) => humanSize(n).replace(" MB", " MB").replace(/ B$/, " B");
  el.innerHTML = `<h1>Storage</h1><p class="lead">What's using space on your computer, and ways to free some up.</p>
    <div class="card"><div class="row"><h2 style="margin:0">AI models</h2><span class="spacer"></span><b>${gbs(r.modelsTotal)}</b></div>
      <p class="small muted" style="margin:4px 0 8px">Stored in <span class="mono">${esc(r.modelsDir)}</span> · ${r.diskFree ? gbs(r.diskFree) + " free on that drive" : ""}</p>
      ${r.models.length ? r.models.map((m) => `<div class="bar-row"><div style="width:220px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" class="mono">${esc(m.name)}</div>
        <div style="flex:1"><div class="size-bar" style="width:${Math.max(2, (m.size / maxModel) * 100)}%"></div></div><div style="width:80px;text-align:right">${gbs(m.size)}</div>
        <button class="btn ghost sm danger" data-delmodel="${esc(m.name)}">Delete</button></div>`).join("") : `<div class="small muted">${S.ollama.running ? "No models downloaded." : "Start the AI engine to see your models."}</div>`}
    </div>
    <div class="section card"><div class="row"><h2 style="margin:0">This app's data</h2><span class="spacer"></span><b>${gbs(appTotal)}</b></div>
      <p class="small muted" style="margin:4px 0 8px">Stored in <span class="mono">${esc(r.dataDir)}</span></p>
      ${r.items.map((i) => `<div class="bar-row"><div style="flex:1"><div style="font-weight:600">${esc(i.label)}</div><div class="small muted">${esc(i.desc)}</div></div>
        <div style="width:80px;text-align:right">${gbs(i.size)}</div><div style="width:240px;text-align:right">${cleanButtons(i.key, i.size)}</div></div>`).join("")}
    </div>
    <div class="section card"><h2>Undo backups</h2>
      <div class="setting"><div class="setting-body"><div class="setting-title">Keep undo backups for</div><div class="setting-text">Older backups are removed automatically every day. After that, those older changes can't be undone.</div></div>
        <div class="seg">${[[7, "7 days"], [30, "30 days"], [90, "90 days"], [-1, "Forever"]].map(([v, l]) => `<button data-undodays="${v}" class="${r.undoDays === v ? "on" : ""}">${l}</button>`).join("")}</div></div>
      ${r.projects.length ? `<div style="margin-top:6px">${r.projects.map((p) => `<div class="bar-row"><div style="flex:1;font-weight:600">${esc(p.name)}</div>
        <div class="small muted" style="width:260px">Backups ${gbs(p.checkpoints)} · Sessions ${gbs(p.sessions)} · Log ${gbs(p.activity)}</div>
        <button class="btn ghost sm" data-clean="checkpoints-all" data-pid="${esc(p.id)}" ${p.checkpoints ? "" : "disabled"}>Clear backups</button></div>`).join("")}</div>` : ""}
      ${r.projects.some((p) => p.name === "(removed project)") ? `<div class="row" style="margin-top:12px"><span class="small muted spacer">Some data belongs to projects you've removed from the list.</span><button class="btn sm" data-clean="removed-projects">Clean up removed projects</button></div>` : ""}
    </div>`;
  el.querySelectorAll("[data-delmodel]").forEach((b) => (b.onclick = async () => {
    if (await confirmBox(`Delete ${b.dataset.delmodel}?`, "You can download it again later (unless offline mode is on).", "Delete", true)) { await act("delete-model", { model: b.dataset.delmodel }, "Deleted"); renderStorage(el); }
  }));
  el.querySelectorAll("[data-clean]").forEach((b) => (b.onclick = async () => {
    const what = b.dataset.clean;
    const warn = { "checkpoints-all": "Changes made before now can no longer be undone.", "checkpoints-old": "Changes older than a week can no longer be undone.", "sessions-old": "Assistant sessions not used for 90 days are deleted.", activity: "The activity history is deleted.", "manual-backups": "\"Undo my save\" won't be available for earlier saves.", "opencode-window": "OpenCode's window will start fresh next time.", "removed-projects": "Backups, sessions and logs of projects no longer in your list are deleted. The project folders themselves aren't touched." }[what] || "";
    if (!(await confirmBox("Free up space?", warn, "Clean up", true))) return;
    const res = await act("storage-clean", { what, projectId: b.dataset.pid || "" });
    if (res) { toast(`Freed ${res.freedText}`); renderStorage(el); }
  }));
  el.querySelectorAll("[data-undodays]").forEach((b) => (b.onclick = async () => { await act("settings", { undoDays: +b.dataset.undodays }, "Saved"); renderStorage(el); }));
}
function cleanButtons(key, size) {
  const b = (what, label) => `<button class="btn ghost sm" data-clean="${what}" ${size ? "" : "disabled"}>${label}</button>`;
  return { checkpoints: b("checkpoints-old", "Older than a week") + b("checkpoints-all", "Clear all"), sessions: b("sessions-old", "Unused 90+ days"), "manual-backups": b("manual-backups", "Clear"), activity: b("activity", "Clear"), "opencode-window": b("opencode-window", "Clear") }[key] || "";
}

function lastAssistantId(items) {
  for (let i = items.length - 1; i >= 0; i--) { if (items[i].kind === "user") return null; if (items[i].kind === "assistant") return items[i].id; }
  return null;
}

async function editNotes(projectId) {
  const pr = S.config.projects.find((x) => x.id === projectId);
  if (!pr) return toast("Pick a project first", true);
  modal(`<h2>Notes for ${esc(pr.name)}</h2>
    <p>The assistant reads these at the start of every message in this project. Good things to put here: what the project is, how to run it, the language or tools to use, and anything it should never touch.</p>
    <textarea id="mNotes" style="width:100%;height:220px;padding:10px;border-radius:9px;border:1px solid var(--line);background:var(--panel);font:inherit" placeholder="e.g.\nThis is a Pygame game. Run it with: python main.py\nUse Python 3.12 and keep everything in the src folder.\nNever change the files in assets/.">${esc(pr.notes || "")}</textarea>
    <p class="small faint" style="margin:8px 0 0">Tip: an AGENTS.md file in the project folder is read too, if you have one.</p>
    <h3 style="margin:16px 0 4px">How to check changes <span class="small faint" style="font-weight:normal">(optional)</span></h3>
    <p class="small muted" style="margin:0 0 6px">With Auto-check on, the app checks the files the assistant changed. By default it does quick offline syntax checks (Python, JavaScript, TypeScript, Go, JSON). Put a command here to use instead, e.g. <code>npm test</code> or <code>pytest -q</code>. Keep it quick: it runs after every request.</p>
    <input type="text" id="mCheck" style="width:100%" placeholder="Leave empty for the automatic checks" value="${esc(pr.checkCommand || "")}">
    <div class="actions"><button class="btn" data-close>Cancel</button><button class="btn primary" id="mSaveNotes">Save</button></div>`, (close) => {
    $("#mSaveNotes").onclick = async () => {
      if ((pr.checkCommand || "") !== $("#mCheck").value.trim() && !(await act("project-check", { projectId, on: !pr.noAutoCheck, command: $("#mCheck").value.trim() }))) return;
      const ok = await act("project-notes", { projectId, notes: $("#mNotes").value }, "Notes saved"); if (ok) { close(); refresh(); }
    };
  });
}

function uniqCount(turns, from) {
  const set = new Set();
  for (const t of turns || []) if (t.n >= from && !t.undone) for (const f of t.files || []) set.add(f);
  return set.size;
}

async function undoFrom(n) {
  const files = new Set();
  for (const t of code.state.turns || []) if (t.n >= n && !t.undone) for (const f of t.files || []) files.add(f);
  if (!files.size) return;
  const ok = await confirmBox(n === 1 ? "Undo all changes from this session?" : "Undo changes from here on?",
    `The project goes back to how it was before ${n === 1 ? "this session" : "that message"}, including changes made by commands the assistant ran. Files: ${[...files].join(", ")}. Edits you made yourself since then are undone too. Installed packages (node_modules, .venv) stay.`, "Undo");
  if (!ok) return;
  const r = await act("agent-undo", { projectId: code.project, fromTurn: n });
  if (r) { toast(`Restored ${r.restored.length} file${r.restored.length === 1 ? "" : "s"}`); code.version = -1; pollCode(true); }
}

// --- workspace: files, viewer, preview, run ---
Object.assign(code, { tree: {}, open: new Set([""]), treeLoaded: false, viewer: null, tab: "file", file: null, previewUrl: "", run: null, runTimer: null, lastChange: "" });

function resetWorkspace() {
  code.tree = {}; code.open = new Set([""]); code.treeLoaded = false; code.file = null; code.previewUrl = ""; code.run = null; code.showActivity = false; code.activity = [];
  closeViewer();
  if (code.project) loadTree("");
}

function wireWorkspace() {
  $("#treeRefresh").onclick = () => refreshTree();
  $("#treeHide").onclick = () => showFiles(false);
  $("#treeShow").onclick = () => showFiles(true);
  $("#runBtn").onclick = () => runProject();
  $("#runEdit").onclick = () => editRunCommand();
  $("#codeUndo").onclick = () => undoFrom(1);
  $("#codeHistory").onclick = () => showHistory();
  $("#codeNotes").onclick = () => editNotes(code.project);
  $("#codeProtect").onclick = () => editProtection(code.project);
  $("#codeActivity").onclick = () => openActivity();
  $("#codePlan").checked = localStorage.getItem("planFirst") === "1";
  $("#codePlan").onchange = (e) => localStorage.setItem("planFirst", e.target.checked ? "1" : "0");
  $("#codeCheck").onchange = async (e) => { if (code.project) { await act("project-check", { projectId: code.project, on: e.target.checked }); refresh(); } };
  $("#tree").addEventListener("click", (e) => {
    const r = e.target.closest(".tree-row");
    if (!r) return;
    if (r.dataset.dir) {
      const p = r.dataset.path;
      if (code.open.has(p)) code.open.delete(p); else { code.open.add(p); if (!code.tree[p]) loadTree(p); }
      drawTree();
    } else openFile(r.dataset.path);
  });
  if (window.innerWidth < 1000) showFiles(false);
}

function showFiles(on) {
  $("#filesPane").hidden = !on;
  $("#treeShow").hidden = on;
}

async function loadTree(path) {
  if (!code.project) return;
  try {
    code.tree[path] = await api("/api/action", { action: "files-list", projectId: code.project, path });
    if (path === "") code.treeLoaded = true;
  } catch (e) { code.tree[path] = []; }
  drawTree();
}

async function refreshTree() {
  const dirs = [...code.open];
  for (const d of dirs) await loadTree(d);
}

function changedFiles() {
  const set = new Set();
  for (const t of (code.state && code.state.turns) || []) if (!t.undone) for (const f of t.files || []) set.add(f);
  return set;
}

function drawTree() {
  const box = $("#tree");
  if (!box) return;
  const changed = changedFiles();
  const rows = [];
  const walk = (path, depth) => {
    for (const e of code.tree[path] || []) {
      const pad = 6 + depth * 14;
      if (e.dir) {
        const open = code.open.has(e.path);
        rows.push(`<div class="tree-row ${e.skipped ? "skipped" : ""}" data-dir="1" data-path="${esc(e.path)}" style="padding-left:${pad}px"><span class="tw">${open ? "▾" : "▸"}</span><span class="nm">📁 ${esc(e.name)}</span>${e.hidden ? "🙈" : e.locked ? "🔒" : ""}</div>`);
        if (open) walk(e.path, depth + 1);
      } else {
        rows.push(`<div class="tree-row ${code.file === e.path ? "on" : ""}" data-path="${esc(e.path)}" style="padding-left:${pad}px" title="${esc(e.path)} · ${esc(humanSize(e.size))}"><span class="tw"></span><span class="nm">${fileIcon(e.name)} ${esc(e.name)}</span>${e.hidden ? '<span title="Hidden from the assistant">🙈</span>' : e.locked ? '<span title="The assistant can\'t change this">🔒</span>' : ""}${changed.has(e.path) ? '<span class="chg" title="Changed by the assistant"></span>' : ""}</div>`);
      }
    }
  };
  walk("", 0);
  box.innerHTML = rows.length ? rows.join("") : `<div class="small faint" style="padding:8px">${code.treeLoaded ? "This folder is empty. Ask the assistant to create something!" : "Loading…"}</div>`;
}

const humanSize = (n) => (n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(1) + " KB" : n < 1073741824 ? (n / 1048576).toFixed(1) + " MB" : (n / 1073741824).toFixed(1) + " GB");
function fileIcon(name) {
  const e = (name.split(".").pop() || "").toLowerCase();
  if (["png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "bmp"].includes(e)) return "🖼";
  if (["html", "htm"].includes(e)) return "🌐";
  if (["md", "txt"].includes(e)) return "📝";
  if (["json", "yml", "yaml", "toml", "ini", "cfg"].includes(e)) return "⚙";
  return "📄";
}

// called after each transcript update
function onWorkspaceChange(st) {
  const sig = JSON.stringify((st.turns || []).map((t) => [t.n, t.files, t.undone])) + "|" + (st.items || []).filter((i) => i.tool === "run_command" && i.status === "done").length;
  if (sig === code.lastChange) return;
  const first = code.lastChange === "";
  code.lastChange = sig;
  if (first) { drawTree(); return; }
  clearTimeout(code.changeTimer);
  code.changeTimer = setTimeout(async () => {
    await refreshTree();
    if (code.viewer && code.tab === "file" && code.file && code.editing !== code.file) openFile(code.file, true);
    else if (code.editing && changedFiles().has(code.editing)) toast("The assistant changed the file you're editing. Saving now would be refused; copy your edits first.", true);
    if (code.viewer && code.tab === "preview") reloadPreview();
  }, 500);
}

function openViewer(tab) {
  const v = $("#viewer");
  if (!v) return;
  v.hidden = false;
  code.viewer = true;
  code.tab = tab;
  if (window.innerWidth < 1650) showFiles(false);
  drawViewer();
}
function closeViewer() {
  const v = $("#viewer");
  if (v) v.hidden = true;
  code.viewer = false;
  clearTimeout(code.runTimer);
}

function drawViewer() {
  const tabs = [];
  if (code.file) tabs.push(["file", "📄 " + code.file.split("/").pop()]);
  if (code.previewUrl) tabs.push(["preview", "🌐 Preview"]);
  if (code.run) tabs.push(["run", (code.run.running ? "● " : "") + "▶ Run"]);
  if (code.showActivity) tabs.push(["activity", "📜 Activity"]);
  $("#vTabs").innerHTML = tabs.map(([k, l]) => `<button class="tab ${code.tab === k ? "on" : ""}" data-tab="${k}">${esc(l)}</button>`).join("") + `<span class="spacer"></span><button class="btn ghost sm" id="vClose" title="Close">✕</button>`;
  $("#vTabs").querySelectorAll("[data-tab]").forEach((b) => (b.onclick = () => { code.tab = b.dataset.tab; drawViewer(); }));
  $("#vClose").onclick = closeViewer;
  if (code.tab === "file") drawFileTab();
  else if (code.tab === "preview") drawPreviewTab();
  else if (code.tab === "activity") drawActivityTab();
  else drawRunTab();
}

async function openFile(path, quiet) {
  if (code.editing && code.editing !== path && !quiet) {
    const ed = $("#editor");
    if (ed && ed.value !== code.fileView.text.replace(/\r\n/g, "\n") && !(await confirmBox("Discard your edits?", `You have unsaved changes in ${code.editing}.`, "Discard", true))) return;
    code.editing = null;
  }
  code.file = path;
  let v;
  try { v = await api("/api/action", { action: "file-read", projectId: code.project, path }); }
  catch (e) { if (!quiet) toast(e.message, true); return; }
  code.fileView = v;
  if (!quiet || code.tab !== "file") openViewer("file"); else drawViewer();
  drawTree();
}

function drawFileTab() {
  const v = code.fileView;
  if (!v) return;
  if (code.editing === v.path) return drawEditor(v);
  const canEdit = !v.image && !v.binary && !v.truncated;
  $("#vTool").innerHTML = `<span class="mono" style="flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(v.path)}">${esc(v.path)}</span>
    <span class="faint">${humanSize(v.size)}</span>
    ${code.savedPath === v.path ? `<button class="btn ghost sm" id="vUndoSave" title="Go back to the version before your last save">↶ Undo my save</button>` : ""}
    ${canEdit ? `<button class="btn sm" id="vEdit">✎ Edit</button>` : ""}
    ${v.html ? `<button class="btn sm" id="vPrev">Preview</button>` : ""}
    <button class="btn sm" id="vAsk" title="Mention this file in your next message">Ask about this</button>
    <button class="btn sm" id="vLock" title="Stop the assistant changing this file">🔒</button>`;
  $("#vLock").onclick = () => editProtection(code.project, v.path);
  const ve = $("#vEdit"); if (ve) ve.onclick = () => { code.editing = v.path; drawViewer(); };
  const vu = $("#vUndoSave"); if (vu) vu.onclick = async () => {
    const r = await act("file-restore", { projectId: code.project, path: v.path }, "Went back to the earlier version");
    if (r) { code.savedPath = null; code.fileView = r; drawViewer(); }
  };
  const body = $("#vBody");
  if (v.image) body.innerHTML = `<div style="padding:16px;text-align:center;background:repeating-conic-gradient(#8881 0 25%, transparent 0 50%) 0 0/16px 16px"><img src="${esc(v.preview)}" style="max-width:100%"></div>`;
  else if (v.binary) body.innerHTML = `<div class="empty">This file isn't text, so it can't be shown here.</div>`;
  else body.innerHTML = `<div class="codeview">${v.text.replace(/\r\n/g, "\n").split("\n").map((l) => `<div>${esc(l) || " "}</div>`).join("")}</div>${v.truncated ? `<div class="small muted" style="padding:8px 12px">Only the first 1 MB is shown.</div>` : ""}`;
  const vp = $("#vPrev"); if (vp) vp.onclick = () => openPreview(v.preview);
  $("#vAsk").onclick = () => { const ta = $("#codeIn"); ta.value = (ta.value ? ta.value + " " : "") + `In ${v.path}, `; ta.focus(); };
}

function drawEditor(v) {
  $("#vTool").innerHTML = `<span class="mono" style="flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">Editing ${esc(v.path)}</span>
    <span class="faint small">Ctrl+S to save</span>
    <button class="btn sm" id="eCancel">Cancel</button><button class="btn primary sm" id="eSave">Save</button>`;
  $("#vBody").innerHTML = `<textarea id="editor" spellcheck="false" style="width:100%;height:100%;border:0;outline:none;resize:none;padding:10px 14px;font-family:'Cascadia Mono',Consolas,monospace;font-size:12.5px;line-height:1.5;background:var(--panel);color:var(--text);tab-size:4;white-space:pre;overflow:auto"></textarea>`;
  const ed = $("#editor");
  ed.value = v.text.replace(/\r\n/g, "\n");
  ed.focus();
  const save = async () => {
    const btn = $("#eSave"); btn.disabled = true;
    const r = await act("file-write", { projectId: code.project, path: v.path, content: ed.value, modified: v.modified });
    btn.disabled = false;
    if (r) { code.editing = null; code.savedPath = v.path; code.fileView = r; toast("Saved " + v.path); drawViewer(); refreshTree(); if (code.previewUrl) reloadPreview(); }
  };
  ed.onkeydown = (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") { e.preventDefault(); save(); }
    else if (e.key === "Tab") { e.preventDefault(); const a = ed.selectionStart, b = ed.selectionEnd; ed.setRangeText("    ", a, b, "end"); }
  };
  $("#eSave").onclick = save;
  $("#eCancel").onclick = async () => {
    if (ed.value !== v.text.replace(/\r\n/g, "\n") && !(await confirmBox("Discard your edits?", "Your changes to this file haven't been saved.", "Discard", true))) return;
    code.editing = null; drawViewer();
  };
}

function openPreview(url) {
  code.previewUrl = url;
  openViewer("preview");
}
function reloadPreview() {
  act("preview-errors-clear", { projectId: code.project }); code.pErrSeq = -1; drawPreviewErrors([]);
  const f = $("#vBody iframe");
  if (f) f.src = code.previewUrl + (code.previewUrl.includes("?") ? "&" : "?") + "_r=" + Date.now();
}
function drawPreviewTab() {
  const isLocalServer = !/^http:\/\/127\.0\.0\.1:\d+\/[0-9a-f]{32}\//.test(code.previewUrl);
  $("#vTool").innerHTML = `<span class="mono" style="flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(isLocalServer ? code.previewUrl : "Preview: " + decodeURIComponent(code.previewUrl.split("/").slice(5).join("/")))}</span>
    <button class="btn sm" id="pReload">⟳ Reload</button><button class="btn sm" id="pOpen">Open in browser</button>`;
  $("#vBody").innerHTML = `<div id="pErrs" class="perr" hidden></div><iframe sandbox="allow-scripts allow-forms allow-modals allow-popups allow-downloads" src="${esc(code.previewUrl)}"></iframe>`;
  $("#pReload").onclick = reloadPreview;
  if (!isLocalServer) { act("preview-errors-clear", { projectId: code.project }); code.pErrSeq = -1; pollPreviewErrors(); }
  $("#pOpen").onclick = () => act(isLocalServer ? "open-local-url" : "open-preview", { url: code.previewUrl });
}

// Errors the page reports while it runs in the preview.
async function pollPreviewErrors() {
  clearTimeout(code.pErrTimer);
  if (page !== "code" || !code.viewer || code.tab !== "preview") return;
  try {
    const r = await api("/api/action", { action: "preview-errors", projectId: code.project });
    if (r.seq !== code.pErrSeq) { code.pErrSeq = r.seq; code.pErrText = r.text; drawPreviewErrors(r.errors); }
  } catch (e) {}
  code.pErrTimer = setTimeout(pollPreviewErrors, 1500);
}
function drawPreviewErrors(errs) {
  const box = $("#pErrs");
  if (!box) return;
  box.hidden = !errs.length;
  if (!errs.length) { box.innerHTML = ""; return; }
  const n = errs.reduce((t, e) => t + e.count, 0);
  box.innerHTML = `<div class="perr-head"><b>⚠ ${errs.length === 1 ? "1 problem" : errs.length + " problems"} on this page</b>${n > errs.length ? `<span class="faint small">&nbsp;(${n} times)</span>` : ""}<span class="spacer"></span>
      <button class="btn ghost sm" id="pErrMore">Details</button><button class="btn primary sm" id="pErrFix">Ask the assistant to fix this</button></div>
    <div class="perr-list" hidden>${errs.map((e) => `<div><span class="badge ${e.kind === "console" ? "warn" : "bad"}">${esc({ error: "Error", rejection: "Promise", console: "Console", resource: "Missing file" }[e.kind] || e.kind)}</span> ${esc(e.message)}${e.source ? ` <span class="faint mono">${esc(e.source)}${e.line ? ":" + e.line : ""}</span>` : ""}</div>`).join("")}</div>`;
  $("#pErrMore").onclick = () => { const l = box.querySelector(".perr-list"); l.hidden = !l.hidden; };
  $("#pErrFix").onclick = () => {
    if (code.state && code.state.running) return toast("The assistant is busy. Wait for it or press Stop.", true);
    sendCode({ text: "The page in the preview shows these errors. Please find the cause and fix it:\n\n" + code.pErrText, plan: false });
  };
}

// --- run ---
async function fetchRun() {
  try { code.run = await api("/api/action", { action: "run-state", projectId: code.project }); } catch (e) {}
  return code.run;
}

async function startRun(command) {
  let r = await act("run-start", { projectId: code.project, command });
  if (r && r.confirm) {
    const block = r.level === "block";
    const ok = await confirmBox(block ? "This command is dangerous" : "Run this command?", `${r.confirm}\n\n${command}${block ? "\n\nThe assistant is never allowed to run this. Only continue if you're completely sure." : ""}`, block ? "I understand, run it" : "Run it", true);
    if (!ok) return false;
    r = await act("run-start", { projectId: code.project, command, confirmed: true });
  }
  if (r && !r.confirm) { await fetchRun(); openViewer("run"); pollRun(); return true; }
  return false;
}

async function runProject() {
  if (!code.project) return toast("Pick a project first", true);
  const st = await fetchRun();
  if (st.running) { await act("run-stop", { projectId: code.project }); setTimeout(pollRun, 300); return; }
  let cmd = st.command;
  if (!cmd && st.preview) { openPreview(st.preview); return; }
  if (!cmd) { cmd = await editRunCommand(true); if (!cmd) return; }
  await startRun(cmd);
}

async function editRunCommand(silent) {
  const st = await fetchRun();
  const sug = (st.suggested || []).filter((x) => x !== st.command);
  const cmd = await promptBox("How do you run this project?", `This is the command typed to start it, run inside the project folder.${sug.length ? " Suggestions: " + sug.slice(0, 4).join(" · ") : ""}${st.preview ? " (Leave it empty to just preview index.html.)" : ""}`, "e.g. python main.py", silent ? "Run" : "Save", st.command || sug[0] || "");
  if (cmd === null) return null;
  if (!silent) await startRun(cmd);
  return cmd;
}

async function pollRun() {
  clearTimeout(code.runTimer);
  if (page !== "code" || !code.viewer) return;
  const before = code.run && code.run.seq;
  await fetchRun();
  const rb = $("#runBtn");
  if (rb) rb.textContent = code.run.running ? "■ Stop" : "▶ Run";
  if (code.tab === "run" && code.run.seq !== before) drawRunTab();
  drawViewerTabsOnly();
  if (code.run.running) code.runTimer = setTimeout(pollRun, 700);
}
function drawViewerTabsOnly() { const t = $("#vTabs .tab[data-tab=run]"); if (t) t.textContent = (code.run.running ? "● " : "") + "▶ Run"; }

function drawRunTab() {
  const r = code.run;
  if (!r) return;
  const failed = !r.running && r.ended && (r.exitCode !== 0 || /Traceback|Error:|error:|Exception|ERR!/.test(r.output.slice(-6000)));
  $("#vTool").innerHTML = `<span class="mono" style="flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(r.command || "")}</span>
    ${r.running ? `<span class="badge ok">● Running</span><button class="btn sm" id="rStop">Stop</button>` : `<button class="btn sm" id="rAgain">▶ Run again</button>`}
    ${(r.urls || []).slice(0, 2).map((u) => `<button class="btn sm" data-url="${esc(u)}">Open ${esc(u.replace(/^https?:\/\//, ""))}</button>`).join("")}
    ${failed ? `<button class="btn primary sm" id="rFix">Ask the assistant to fix this</button>` : ""}`;
  const body = $("#vBody");
  const atBottom = body.scrollHeight - body.scrollTop - body.clientHeight < 60;
  body.innerHTML = `<pre class="runout">${esc(r.output || "")}</pre>`;
  if (atBottom || r.running) body.scrollTop = body.scrollHeight;
  const rs = $("#rStop"); if (rs) rs.onclick = async () => { await act("run-stop", { projectId: code.project }); setTimeout(pollRun, 300); };
  const ra = $("#rAgain"); if (ra) ra.onclick = () => startRun(r.command);
  $("#vTool").querySelectorAll("[data-url]").forEach((b) => (b.onclick = () => openPreview(b.dataset.url)));
  const rf = $("#rFix");
  if (rf) rf.onclick = () => {
    const tail = r.output.split("\n").slice(-60).join("\n").slice(-5000);
    $("#codeIn").value = `When I run \`${r.command}\` I get this:\n\`\`\`\n${tail}\n\`\`\`\nPlease find the cause and fix it.`;
    sendCode();
  };
}

// --- history ---
async function showHistory() {
  const list = (await act("agent-sessions", { projectId: code.project })) || [];
  const cur = code.state && code.state.sessionId;
  modal(`<h2>Past sessions</h2><p>Your conversations with the assistant in this project are saved automatically.</p>
    <div style="max-height:360px;overflow:auto">${list.length ? list.map((x) => `<div class="row" style="padding:8px 0;border-bottom:1px solid var(--line)">
      <div class="spacer" style="min-width:0"><div style="font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(x.title || "Untitled")}${x.id === cur ? ' <span class="badge star">Open</span>' : ""}</div>
      <div class="small muted">${new Date(x.updated).toLocaleString()} · ${x.changes} file change${x.changes === 1 ? "" : "s"}</div></div>
      ${x.id === cur ? "" : `<button class="btn sm" data-load="${esc(x.id)}">Open</button>`}<button class="btn ghost sm danger" data-del="${esc(x.id)}">Delete</button></div>`).join("") : `<div class="muted">No saved sessions yet.</div>`}</div>
    <div class="actions"><button class="btn" data-close>Close</button></div>`, (close) => {
    $("#modalBox").querySelectorAll("[data-load]").forEach((b) => (b.onclick = async () => { close(); if (await act("agent-load", { projectId: code.project, sessionId: b.dataset.load })) { code.version = -1; code.lastChange = ""; pollCode(true); } }));
    $("#modalBox").querySelectorAll("[data-del]").forEach((b) => (b.onclick = async () => {
      if (!(await confirmBox("Delete this session?", "The conversation and its undo history are removed. Your files aren't changed.", "Delete", true))) return showHistory();
      await act("agent-delete-session", { projectId: code.project, sessionId: b.dataset.del });
      code.version = -1; pollCode(true); showHistory();
    }));
  });
}

async function sendCode(opts) {
  const ta = $("#codeIn");
  const text = (opts && opts.text) || ta.value.trim();
  if (!text || !code.project) return;
  if (!S.ollama.running) return toast("Start the AI engine first (Health page)", true);
  if (!S.models.length) return toast("Download a model first (Models page)", true);
  const plan = opts && "plan" in opts ? opts.plan : $("#codePlan") && $("#codePlan").checked;
  const r = await act("agent-send", { projectId: code.project, model: code.model, message: text, approval: code.approval, plan });
  if (r) { if (!(opts && opts.text)) { ta.value = ""; ta.style.height = "auto"; } code.state = r; code.version = r.version; drawCode(); $("#codeScroll").scrollTop = 1e9; pollCode(); }
}

// ----- drag and drop -----
const SKIP_DIRS = new Set(["node_modules", ".git", "__pycache__", ".venv", "venv", "dist", "build", ".next", "target", "bin", "obj"]);
async function collectDrop(dt) {
  const out = [];
  const walk = async (entry, prefix) => {
    if (out.length >= 2000) return;
    if (entry.isFile) {
      const file = await new Promise((res, rej) => entry.file(res, rej)).catch(() => null);
      if (file) out.push({ file, path: prefix + file.name });
    } else if (entry.isDirectory) {
      if (SKIP_DIRS.has(entry.name)) return;
      const reader = entry.createReader();
      for (;;) {
        const batch = await new Promise((res) => reader.readEntries(res, () => res([])));
        if (!batch.length) break;
        for (const e of batch) await walk(e, prefix + entry.name + "/");
      }
    }
  };
  const entries = [...dt.items].map((i) => i.webkitGetAsEntry && i.webkitGetAsEntry()).filter(Boolean);
  if (entries.length) for (const e of entries) await walk(e, "");
  else for (const f of dt.files) out.push({ file: f, path: f.name });
  return out;
}

function looksText(name) { return !/\.(png|jpe?g|gif|webp|ico|bmp|mp[34]|wav|ogg|zip|7z|rar|gz|exe|dll|so|dylib|pdf|docx?|xlsx?|pptx?|psd|bin|dat|iso|ttf|otf|woff2?)$/i.test(name); }

async function attachFiles(items) {
  const imgs = items.filter((it) => isImage(it.file));
  if (imgs.length) { await attachImages(imgs.map((it) => it.file)); items = items.filter((it) => !isImage(it.file)); if (!items.length) return; }
  let total = chat.attached.reduce((a, f) => a + f.text.length, 0), skipped = 0;
  for (const it of items) {
    if (!looksText(it.path) || it.file.size > 300000 || total > 400000) { skipped++; continue; }
    const text = await it.file.text();
    if (text.includes("\u0000")) { skipped++; continue; }
    chat.attached.push({ path: it.path, text }); total += text.length;
  }
  drawAttached();
  if (skipped) toast(`${skipped} file${skipped > 1 ? "s were" : " was"} skipped (not text, or too big for a chat)`);
}
function drawAttached() {
  const box = $("#chatFiles");
  if (!box) return;
  box.innerHTML = chat.images.map((im, i) => `<span class="img-chip"><img src="${esc(im.data)}" alt=""><button data-unimg="${i}" title="Remove">✕</button></span>`).join("") +
    chat.attached.map((f, i) => `<span class="badge info">📎 ${esc(f.path)} <button class="link" data-unattach="${i}" style="color:inherit">✕</button></span>`).join("");
  box.querySelectorAll("[data-unattach]").forEach((b) => (b.onclick = () => { chat.attached.splice(+b.dataset.unattach, 1); drawAttached(); }));
  box.querySelectorAll("[data-unimg]").forEach((b) => (b.onclick = () => { chat.images.splice(+b.dataset.unimg, 1); drawAttached(); }));
}

async function copyIntoProject(projectId, items) {
  const p = S.config.projects.find((x) => x.id === projectId);
  if (!p) return;
  let ok = 0, skipped = 0, failed = 0;
  toast(`Copying ${items.length} file${items.length > 1 ? "s" : ""} into ${p.name}…`);
  for (const it of items) {
    try {
      const r = await fetch(`/api/upload?project=${encodeURIComponent(projectId)}&path=${encodeURIComponent(it.path)}`, { method: "POST", headers: { "X-AICM-Token": TOKEN }, body: it.file });
      const j = await r.json();
      if (!r.ok) failed++; else if (j.skipped) skipped++; else ok++;
    } catch (e) { failed++; }
  }
  toast(`Copied ${ok} file${ok === 1 ? "" : "s"} into ${p.name}${skipped ? `, ${skipped} already there (kept yours)` : ""}${failed ? `, ${failed} failed` : ""}`, failed > 0);
}

function dropHelp(items) {
  const projs = S.config.projects;
  modal(`<h2>Working on a folder</h2>
    <p>Windows doesn't tell apps <i>where</i> a dropped folder is, so it can't be opened in place from here. To work on a folder where it is:</p>
    <ul class="small" style="margin:0 0 12px;padding-left:20px;color:var(--muted)">
      <li>Right-click it in File Explorer → <b>Code with local AI</b>${S.config.explorerMenu ? "" : " (turn this on in Settings)"}</li>
      <li>Or drag it onto the app's <b>desktop icon</b></li>
      <li>Or in Explorer, select it, press <b>Ctrl+Shift+C</b> (copy as path) and paste below</li></ul>
    <div class="row"><input type="text" id="mPath" placeholder="Paste a folder path" style="flex:1"><button class="btn primary" id="mOpen">Open</button></div>
    ${projs.length ? `<p style="margin:16px 0 6px">Or copy the ${items.length} dropped file${items.length > 1 ? "s" : ""} into a project:</p>
    <div class="row"><select id="mProj" style="flex:1">${projs.map((p) => `<option value="${esc(p.id)}">${esc(p.name)}</option>`).join("")}</select><button class="btn" id="mCopy">Copy in</button></div>` : ""}
    <div class="actions"><button class="btn" data-close>Close</button></div>`, (close) => {
    $("#mOpen").onclick = async () => { const v = $("#mPath").value.trim(); if (!v) return; close(); let r = await act("open-path", { path: v }); if (r && r.riskyFolder) r = await confirmRiskyFolder(r.riskyFolder, r.path); if (r && r.id) { ui.project = r.id; localStorage.setItem("proj", r.id); go("home"); } };
    const mc = $("#mCopy"); if (mc) mc.onclick = () => { close(); copyIntoProject($("#mProj").value, items); };
  });
}

document.addEventListener("dragover", (e) => { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; });
document.addEventListener("drop", async (e) => {
  e.preventDefault(); // otherwise the window would navigate away to the file
  if (!S || !e.dataTransfer || !e.dataTransfer.items.length) return;
  const target = e.target.closest && e.target.closest("[data-dropproj]");
  const items = await collectDrop(e.dataTransfer);
  if (!items.length) return;
  if (page === "chat") return attachFiles(items);
  if (page === "code" && code.project) {
    await copyIntoProject(code.project, items);
    const ta = $("#codeIn");
    if (ta) { const names = items.slice(0, 20).map((i) => i.path).join(", "); ta.value = (ta.value ? ta.value + "\n" : "") + `I added these files to the project: ${names}${items.length > 20 ? ` and ${items.length - 20} more` : ""}. `; ta.focus(); }
    return;
  }
  if (target) return copyIntoProject(target.dataset.dropproj, items);
  dropHelp(items);
});

refresh();
pollJobs();
