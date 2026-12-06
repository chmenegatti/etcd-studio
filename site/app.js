import { KEYS, THEMES } from "./themes.js";

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const root = document.documentElement;
const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const REPO = "chmenegatti/etcd-studio";

/* ——————————————— textos ——————————————— */

const THEME_NAMES = {
  pt: { "studio-dark": "Studio Dark", midnight: "Meia-noite", graphite: "Grafite", forest: "Floresta", ember: "Brasa", amethyst: "Ametista", ocean: "Oceano", carbon: "Carbono (alto contraste)", dusk: "Crepúsculo", slate: "Ardósia", "studio-light": "Studio Light", paper: "Papel", sand: "Areia", mint: "Menta", daylight: "Luz do dia (alto contraste)" },
  en: { "studio-dark": "Studio Dark", midnight: "Midnight", graphite: "Graphite", forest: "Forest", ember: "Ember", amethyst: "Amethyst", ocean: "Ocean", carbon: "Carbon (high contrast)", dusk: "Dusk", slate: "Slate", "studio-light": "Studio Light", paper: "Paper", sand: "Sand", mint: "Mint", daylight: "Daylight (high contrast)" },
};

// inglês das partes fixas da página (o português está no próprio HTML)
const EN = {
  skip: "Skip to content",
  "nav.preview": "Change Preview", "nav.features": "Features", "nav.themes": "Themes", "nav.download": "Download",
  "hero.title": "Your etcd, browsable like folders.",
  "hero.lede": "Desktop manager for etcd v3 clusters on Linux, Windows and macOS. Every write goes through a preview and lands in the audit trail. Works offline and sends nothing anywhere.",
  "hero.download": "Download", "hero.source": "View the source", "hero.fine": "Free, MIT license. Go, Wails and React.",
  "mock.keys": "Keys", "mock.raw": "Raw", "mock.fmt": "Formatted", "mock.save": "Save", "mock.preview": "Change Preview", "mock.over": "1 overwrite", "mock.cancel": "Cancel", "mock.apply": "Apply",
  "pv.title": "Nothing changes in the cluster before you see it.",
  "pv.text": "Imports, syncs, bulk deletes and automations go through the Change Preview: what will be created, overwritten, deleted or skipped, key by key. On PROD, the app asks you to type the connection name. Everything lands in the audit trail.",
  "pv.importing": "Importing", "pv.same": "same", "pv.type": "Type <b>Demo PROD</b> to confirm", "pv.apply": "Apply 4 changes",
  "op.create": "create", "op.over": "overwrite", "op.del": "delete", "op.skip": "skip",
  "ft.title": "One app for everyday etcd work.",
  "ft.text": "From the first <code>get</code> to cluster administration, without switching tools or downloading the whole database.",
  g1: "Explore and edit",
  "g1.a": "Prefix tree", "g1.a.d": "Virtualized, with favorites, open by path and drag and drop. Thousands of keys without freezing.",
  "g1.b": "Value editor", "g1.b.d": "JSON, YAML and text, safe formatting, a visual JSON editor and JSON Schema validation.",
  "g1.c": "Revisions and history", "g1.c.d": "MVCC revisions, an encrypted local history of every edit, compare and revert.",
  "g1.d": "Search, import and backup", "g1.d.d": "Search by key and value; JSON, YAML and <code>.etcdstudio</code> packages with SHA-256.",
  g2: "Environments and operations",
  "g2.a": "Environment Diff", "g2.a.d": "Compare DEV, HML and PROD, or two folders, and sync with a preview and a revision check.",
  "g2.b": "Cluster administration", "g2.b.d": "Members, learners, alarms, defrag, snapshot and compaction, each with a confirmation.",
  "g2.c": "Monitoring", "g2.c.d": "Local series of latency, reads, writes and database size, with alerts.",
  "g2.d": "Terminal and automations", "g2.d.d": "A subset of etcdctl (never a shell) plus scheduled export, compare, sync and backup.",
  g3: "Connections and access",
  "g3.a": "TLS, user and password", "g3.a.d": "Passwords and private keys in the system keyring, never in a file.",
  "g3.b": "Built-in SSH tunnel", "g3.b.d": "Password, key or agent, with mandatory host verification and reconnection.",
  "g3.c": "Color-coded environments", "g3.c.d": "DEV, HML and PROD always visible; read-only enforced in the backend, not just the UI.",
  "g3.d": "Workspaces and dependencies", "g3.d.d": "Several clusters open at once, per-project workspaces and a graph of keys that reference others.",
  "th.title": "The app's 15 themes. Pick one and the site follows.",
  "th.text": "The same palettes as the Appearance screen, all checked for AA contrast. Shortcuts, density, fonts, Portuguese and English adjust too.",
  "th.dark": "Dark", "th.light": "Light",
  "dl.title": "Download ETCD Studio",
  "dl.text": "Every release ships a <code>SHA256SUMS</code> file to verify the download. Binaries are not digitally signed yet: the install guide shows how to open them on Windows and macOS.",
  "dl.linux": "Ubuntu 24.04+, Debian 13+, Fedora 40+ or any distro with Flatpak.",
  "dl.windows": "Windows 10 and 11. Portable: extract the .zip into a folder of yours and open it.",
  "dl.mac": "macOS 12+, Intel and Apple Silicon in the same DMG.",
  "dl.guide": "Install guide", "dl.all": "All versions", "dl.changes": "What changed",
  "foot.a": "ETCD Studio is free software, MIT license. Not affiliated with the etcd project or the CNCF.",
  "foot.b": "Code, issues and discussions on GitHub",
  "alt.explorer": "ETCD Studio explorer: prefix tree on the left and a JSON value editor on the right",
  "alt.deps": "Dependency Viewer: graph of relations between etcd keys",
};

const STR = {
  pt: {
    downloadFor: (os) => `Baixar para ${os}`, mine: "Seu sistema",
    release: (v, pre) => (pre ? `Versão candidata ${v}` : `${v} disponível`),
    releasesPage: "Abrir a página de releases", noRelease: "Nenhuma versão publicada ainda.",
    saved: "Salvo, rev 679", valid: "JSON válido",
    summary: (n, e) => `${n} alterações em ${e}, 1 chave igual pulada`,
    applying: "Aplicando…", applied: "Aplicado", again: "Recomeçar",
    audit: (e) => `<b>audit</b> ${new Date().toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })} import staging-2026-12.json em Demo ${e}: 2 criadas, 1 sobrescrita, 1 excluída, 1 pulada (rev 681)`,
    leader: (n, t) => `${n} é o líder (termo ${t}) e manda heartbeats aos outros.`,
    stopped: (n) => `${n} parou. Os outros esperam o heartbeat…`,
    candidate: (n) => `${n} virou candidato e pediu votos.`,
    elected: (n, t) => `${n} foi eleito líder no termo ${t}.`,
    stopBtn: "Parar o líder", restartBtn: (n) => `Religar ${n}`,
    roleLeader: "líder", roleFollower: "seguidor", roleCandidate: "candidato", roleDown: "parado",
  },
  en: {
    downloadFor: (os) => `Download for ${os}`, mine: "Your system",
    release: (v, pre) => (pre ? `Release candidate ${v}` : `${v} is out`),
    releasesPage: "Open the releases page", noRelease: "No version published yet.",
    saved: "Saved, rev 679", valid: "Valid JSON",
    summary: (n, e) => `${n} changes on ${e}, 1 unchanged key skipped`,
    applying: "Applying…", applied: "Applied", again: "Start over",
    audit: (e) => `<b>audit</b> ${new Date().toLocaleTimeString("en-US", { hour: "2-digit", minute: "2-digit" })} import staging-2026-12.json on Demo ${e}: 2 created, 1 overwritten, 1 deleted, 1 skipped (rev 681)`,
    leader: (n, t) => `${n} is the leader (term ${t}) and sends heartbeats to the others.`,
    stopped: (n) => `${n} stopped. The others wait for a heartbeat…`,
    candidate: (n) => `${n} became a candidate and asked for votes.`,
    elected: (n, t) => `${n} was elected leader in term ${t}.`,
    stopBtn: "Stop the leader", restartBtn: (n) => `Restart ${n}`,
    roleLeader: "leader", roleFollower: "follower", roleCandidate: "candidate", roleDown: "stopped",
  },
};

let lang = (() => {
  try { const s = localStorage.getItem("es-lang"); if (s) return s; } catch {}
  return navigator.language?.toLowerCase().startsWith("pt") ? "pt" : "en";
})();
const t = () => STR[lang];

const PT = {};
$$("[data-i18n]").forEach((el) => (PT[el.dataset.i18n] = el.innerHTML));
$$("[data-i18n-alt]").forEach((el) => (PT[el.dataset.i18nAlt] = el.alt));

const langHooks = [];
function applyLang() {
  root.lang = lang === "pt" ? "pt-BR" : "en";
  const dict = lang === "pt" ? PT : EN;
  $$("[data-i18n]").forEach((el) => { const v = dict[el.dataset.i18n]; if (v != null) el.innerHTML = v; });
  $$("[data-i18n-alt]").forEach((el) => { const v = dict[el.dataset.i18nAlt]; if (v != null) el.alt = v; });
  $("#lang").textContent = lang === "pt" ? "EN" : "PT";
  $("#guide-link").href = `https://github.com/${REPO}/blob/main/docs/${lang === "pt" ? "INSTALACAO.md" : "INSTALL.en.md"}`;
  document.title = lang === "pt" ? "ETCD Studio — gerenciador desktop de clusters etcd" : "ETCD Studio — desktop manager for etcd clusters";
  langHooks.forEach((f) => f());
}
$("#lang").addEventListener("click", () => {
  lang = lang === "pt" ? "en" : "pt";
  try { localStorage.setItem("es-lang", lang); } catch {}
  applyLang();
});

/* ——————————————— temas ——————————————— */

const themeMap = Object.fromEntries(THEMES.map(([id, dark, cols]) => {
  const p = {}; cols.split(" ").forEach((c, i) => (p[KEYS[i]] = "#" + c));
  return [id, { id, dark: !!dark, p }];
}));
const rgb = (hex) => { const n = parseInt(hex.slice(1), 16); return `${(n >> 16) & 255} ${(n >> 8) & 255} ${n & 255}`; };

function applyTheme(id) {
  const th = themeMap[id] || themeMap["studio-dark"];
  const p = th.p, s = root.style;
  const set = { "--bg": p.bg, "--bg-2": p.bgElevated, "--surface": p.surface, "--surface-2": p.surfaceHover,
    "--line": p.border, "--line-2": p.borderStrong, "--fg": p.text, "--muted": p.textMuted, "--faint": p.textFaint,
    "--accent": p.accent, "--accent-fg": p.accentFg, "--from": p.accentFrom, "--to": p.accentTo,
    "--accent2": p.accent2, "--accent2-l": p.accent2Light, "--accent2-fg": p.accent2Fg,
    "--ok": p.success, "--warn": p.warning, "--danger": p.danger,
    "--dev": p.envDev, "--hml": p.envHml, "--qa": p.envQa, "--prod": p.envProd,
    "--accent-rgb": rgb(p.accent), "--accent2-rgb": rgb(p.accent2),
    "--shadow-rgb": th.dark ? "0 0 0" : rgb(p.text), "--shadow-a": th.dark ? ".45" : ".18" };
  for (const k in set) s.setProperty(k, set[k]);
  s.colorScheme = th.dark ? "dark" : "light";
  root.dataset.theme = th.id;
  document.querySelector('meta[name="theme-color"]').content = p.bg;
  $$(".sw").forEach((b) => b.setAttribute("aria-checked", String(b.dataset.id === th.id)));
}

function buildSwatches() {
  for (const th of Object.values(themeMap)) {
    const b = document.createElement("button");
    b.type = "button"; b.className = "sw"; b.dataset.id = th.id; b.setAttribute("role", "radio");
    const p = th.p;
    b.style.cssText = `--sbg:${p.bg};--ssurf:${p.surface};--sline:${p.border};--sfg:${p.text};--smuted:${p.textMuted};--sfrom:${p.accentFrom};--sto:${p.accentTo};--sa2:${p.accent2Light}`;
    b.innerHTML = `<span class="sw-art" aria-hidden="true"><span class="sw-side"><i></i><i></i><i></i><i></i></span><span class="sw-main"><i></i><i></i><i></i><b></b></span></span><span class="sw-name"><em></em><span></span></span>`;
    b.querySelector(".sw-name em").style.fontStyle = "normal";
    b.addEventListener("click", (e) => pickTheme(th.id, e));
    $(th.dark ? "#sw-dark" : "#sw-light").append(b);
  }
  const names = () => $$(".sw").forEach((b) => (b.querySelector("em").textContent = THEME_NAMES[lang][b.dataset.id]));
  names(); langHooks.push(names);
}

let nameTimer;
function pickTheme(id, ev) {
  try { localStorage.setItem("es-theme", id); } catch {}
  const x = ev?.clientX || innerWidth / 2, y = ev?.clientY || innerHeight / 2;
  root.style.setProperty("--vx", x + "px");
  root.style.setProperty("--vy", y + "px");
  root.style.setProperty("--vr", Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y)) + "px");
  if (document.startViewTransition && !reduced) document.startViewTransition(() => applyTheme(id));
  else applyTheme(id);
  const tn = $("#theme-name");
  tn.textContent = THEME_NAMES[lang][id];
  tn.classList.add("on");
  clearTimeout(nameTimer);
  nameTimer = setTimeout(() => tn.classList.remove("on"), 1600);
}

buildSwatches();
applyTheme(root.dataset.theme);

/* ——————————————— janela do app (abertura) ——————————————— */

const win = $("#win");
if (!reduced && matchMedia("(pointer: fine)").matches) {
  const stage = $("#stage");
  stage.addEventListener("pointermove", (e) => {
    const r = stage.getBoundingClientRect();
    const px = (e.clientX - r.left) / r.width - 0.5, py = (e.clientY - r.top) / r.height - 0.5;
    win.style.setProperty("--ry", `${-10 + px * 12}deg`);
    win.style.setProperty("--rx", `${6 - py * 8}deg`);
  });
  stage.addEventListener("pointerleave", () => { win.style.removeProperty("--ry"); win.style.removeProperty("--rx"); });
}

const code = $("#code");
const segs = (ver) => [
  ["{\n  ", ""], ['"payments"', "k"], [": ", ""], [`"http://service-000:8080/${ver}"`, "s"], [",\n  ", ""],
  ['"cache"', "k"], [": ", ""], ['"/demo/dev/service-000/config/redis"', "s"], ["\n}", ""],
];
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");
function renderCode(list, n, caret) {
  let out = "", left = n;
  for (const [txt, cls] of list) {
    if (left <= 0) break;
    const part = esc(txt.slice(0, left)); left -= txt.length;
    out += cls ? `<span class="${cls}">${part}</span>` : part;
  }
  code.innerHTML = out + (caret ? '<span class="caret"></span>' : "");
}
const total = (list) => list.reduce((a, [s]) => a + s.length, 0);

function heroStatic() {
  $("#k-svc").classList.add("open"); $("#k-cfg").classList.add("open");
  $("#n-svc").classList.add("open"); $("#n-cfg").classList.add("open"); $("#n-up").classList.add("sel");
  $("#crumbs").classList.add("on"); $("#valid").classList.add("on");
  renderCode(segs("v1"), 999, false);
}

async function heroLoop() {
  const svc = $("#n-svc"), cfg = $("#n-cfg"), up = $("#n-up");
  const ksvc = $("#k-svc"), kcfg = $("#k-cfg"), save = $("#save"), sheet = $("#sheet");
  const apply = $("#apply"), toast = $("#toast"), rev = $("#rev"), crumbs = $("#crumbs"), valid = $("#valid");
  for (;;) {
    // estado inicial
    [svc, cfg].forEach((n) => n.classList.remove("open", "hot")); up.classList.remove("sel");
    ksvc.classList.remove("open"); kcfg.classList.remove("open");
    crumbs.classList.remove("on"); valid.classList.remove("on"); save.classList.remove("dirty");
    sheet.classList.remove("on"); toast.classList.remove("on"); rev.textContent = "rev 678"; rev.classList.remove("bump");
    code.innerHTML = "";
    await sleep(900);
    svc.classList.add("hot"); await sleep(350);
    svc.classList.add("open"); ksvc.classList.add("open"); svc.classList.remove("hot"); await sleep(700);
    cfg.classList.add("hot"); await sleep(350);
    cfg.classList.add("open"); kcfg.classList.add("open"); cfg.classList.remove("hot"); await sleep(750);
    up.classList.add("hot"); await sleep(300); up.classList.remove("hot"); up.classList.add("sel");
    crumbs.classList.add("on");
    // valor aparece
    const v1 = segs("v1"), all = total(v1);
    for (let n = 0; n <= all; n += 3) { renderCode(v1, n, true); await sleep(14); }
    renderCode(v1, all, false); valid.classList.add("on");
    await sleep(1100);
    // edição: v1 → v2
    const cut = total(v1.slice(0, 4)) - 2; // antes do 1"
    renderCode(v1, all, false);
    code.innerHTML = renderPartial(v1, cut, "1", true);
    await sleep(500);
    code.innerHTML = renderPartial(v1, cut, "", true);
    await sleep(320);
    code.innerHTML = renderPartial(v1, cut, "2", true);
    save.classList.add("dirty");
    await sleep(900);
    save.classList.add("press"); await sleep(160); save.classList.remove("press");
    sheet.classList.add("on");
    await sleep(2100);
    apply.classList.add("press"); await sleep(170); apply.classList.remove("press");
    sheet.classList.remove("on"); save.classList.remove("dirty");
    renderCode(segs("v2"), 999, false);
    toast.textContent = t().saved; toast.classList.add("on");
    rev.textContent = "rev 679"; rev.classList.add("bump");
    await sleep(2600);
    toast.classList.remove("on");
    await sleep(1400);
  }
}
// valor com o cursor no meio da string do payments
function renderPartial(list, cut, ch, caret) {
  const flat = [];
  for (const [txt, cls] of list) for (const c of txt) flat.push([c, cls]);
  const before = flat.slice(0, cut), after = flat.slice(cut + 1);
  const span = (arr) => arr.map(([c, cls]) => (cls ? `<span class="${cls}">${esc(c)}</span>` : esc(c))).join("");
  return span(before) + (ch ? `<span class="s">${ch}</span>` : "") + (caret ? '<span class="caret"></span>' : "") + span(after);
}

if (reduced) heroStatic(); else heroLoop();
langHooks.push(() => ($("#valid").textContent = t().valid));

/* ——————————————— change preview interativo ——————————————— */

const lab = $("#lab");
let env = "dev", busy = false, done = false;
const confirm = $("#confirm"), input = $("#confirm-input"), applyBtn = $("#lab-apply"), audit = $("#audit");

function labUI() {
  lab.classList.toggle("prod", env === "prod");
  confirm.hidden = env !== "prod" || done;
  const ok = env !== "prod" || input.value.trim() === "Demo PROD";
  applyBtn.disabled = busy || (!done && !ok);
  $("#summary").textContent = done ? t().applied : t().summary(4, env.toUpperCase());
  if (done) applyBtn.textContent = t().again;
  else if (busy) applyBtn.textContent = t().applying;
  else applyBtn.innerHTML = (lang === "pt" ? PT : EN)["pv.apply"];
}
$$(".envswitch button").forEach((b) => b.addEventListener("click", () => {
  if (busy) return;
  env = b.dataset.env;
  $$(".envswitch button").forEach((x) => x.setAttribute("aria-checked", String(x === b)));
  resetLab();
  if (env === "prod") input.focus();
}));
input.addEventListener("input", labUI);
input.addEventListener("keydown", (e) => { if (e.key === "Enter" && !applyBtn.disabled) applyBtn.click(); });

function resetLab() {
  done = false; input.value = "";
  $$("#rows li").forEach((li) => li.classList.remove("done"));
  audit.classList.remove("on"); audit.innerHTML = "";
  labUI();
}
applyBtn.addEventListener("click", async () => {
  if (done) { resetLab(); return; }
  busy = true; labUI();
  for (const li of $$("#rows li")) {
    if (li.dataset.op === "skip") continue;
    await sleep(reduced ? 0 : 380);
    li.classList.add("done");
  }
  await sleep(reduced ? 0 : 300);
  busy = false; done = true;
  audit.innerHTML = t().audit(env.toUpperCase()); audit.classList.add("on");
  labUI();
});
langHooks.push(() => { labUI(); if (done) audit.innerHTML = t().audit(env.toUpperCase()); });

/* ——————————————— cluster raft ——————————————— */

const pos = [[210, 62], [78, 238], [342, 238]];
const names = ["etcd-1", "etcd-2", "etcd-3"];
const raft = { leader: 0, term: 3, down: -1, candidate: -1, status: () => t().leader(names[0], 3) };
const members = $$(".member");
const pulses = $("#pulses");

function raftUI() {
  members.forEach((m, i) => {
    m.classList.toggle("leader", i === raft.leader);
    m.classList.toggle("candidate", i === raft.candidate);
    m.classList.toggle("down", i === raft.down);
    m.querySelector(".role").textContent = i === raft.down ? t().roleDown : i === raft.leader ? t().roleLeader : i === raft.candidate ? t().roleCandidate : t().roleFollower;
  });
  $("#raft-status").textContent = raft.status();
  const btn = $("#raft-btn");
  btn.textContent = raft.down >= 0 ? t().restartBtn(names[raft.down]) : t().stopBtn;
  btn.disabled = raft.leader < 0;
}
function shoot(from, to, cls = "") {
  if (reduced) return;
  const c = document.createElementNS("http://www.w3.org/2000/svg", "circle");
  c.setAttribute("r", "5"); c.setAttribute("class", "pulse " + cls);
  pulses.append(c);
  const [x1, y1] = pos[from], [x2, y2] = pos[to];
  c.animate([{ transform: `translate(${x1}px, ${y1}px)`, opacity: 0 }, { opacity: 1, offset: .15 }, { opacity: 1, offset: .85 }, { transform: `translate(${x2}px, ${y2}px)`, opacity: 0 }],
    { duration: 800, easing: "ease-in-out" }).onfinish = () => c.remove();
}
let raftVisible = false;
new IntersectionObserver(([e]) => (raftVisible = e.isIntersecting)).observe($("#raft"));
setInterval(() => {
  if (!raftVisible || raft.leader < 0 || document.hidden) return;
  [0, 1, 2].forEach((i) => i !== raft.leader && i !== raft.down && shoot(raft.leader, i));
}, 1200);

$("#raft-btn").addEventListener("click", async () => {
  if (raft.down >= 0) { // religa como seguidor
    raft.down = -1;
    raft.status = () => t().leader(names[raft.leader], raft.term);
    raftUI(); return;
  }
  const old = raft.leader;
  raft.down = old; raft.leader = -1;
  raft.status = () => t().stopped(names[old]);
  raftUI();
  await sleep(1600);
  const alive = [0, 1, 2].filter((i) => i !== old);
  const cand = alive[Math.floor(Math.random() * alive.length)];
  raft.candidate = cand; raft.term += 1;
  raft.status = () => t().candidate(names[cand]);
  raftUI();
  alive.filter((i) => i !== cand).forEach((i) => shoot(cand, i, "vote"));
  await sleep(1300);
  raft.candidate = -1; raft.leader = cand;
  const term = raft.term;
  raft.status = () => t().elected(names[cand], term);
  raftUI();
});
langHooks.push(raftUI);

/* ——————————————— downloads ——————————————— */

const OS = (() => {
  const p = (navigator.userAgentData?.platform || navigator.platform || navigator.userAgent).toLowerCase();
  if (p.includes("win")) return "windows";
  if (p.includes("mac") || /iphone|ipad/.test(p)) return "mac";
  if (p.includes("linux") || p.includes("x11")) return "linux";
  return "";
})();
const OS_NAME = { linux: "Linux", windows: "Windows", mac: "macOS" };

const RULES = {
  linux: [["DEB", /_amd64\.deb$/, "amd64"], ["DEB", /_arm64\.deb$/, "arm64"], ["RPM", /\.x86_64\.rpm$/, "x86_64"], ["RPM", /\.aarch64\.rpm$/, "aarch64"],
    ["AppImage", /_linux_x86_64\.AppImage$/, "x86_64"], ["AppImage", /_linux_aarch64\.AppImage$/, "aarch64"], ["Flatpak", /_linux_x86_64\.flatpak$/, "x86_64"], ["Flatpak", /_linux_aarch64\.flatpak$/, "aarch64"]],
  windows: [["Portable (.zip)", /_windows_amd64_portable\.zip$/, "amd64"], ["Portable (.zip)", /_windows_arm64_portable\.zip$/, "arm64"]],
  mac: [["DMG", /_macos_universal\.dmg$/, "Universal"]],
};

$$(".files").forEach((ul) => (ul.innerHTML = '<li class="skeleton"></li><li class="skeleton"></li>'));
let release = null, releaseFailed = false;

function renderDownloads() {
  if (OS) {
    const card = $(`.platform[data-os="${OS}"]`);
    card.classList.add("mine"); card.dataset.mine = t().mine;
    $("#cta-download").textContent = t().downloadFor(OS_NAME[OS]);
  }
  if (!release && !releaseFailed) return;
  for (const ul of $$(".files")) {
    if (!release) { ul.innerHTML = `<li><a href="https://github.com/${REPO}/releases"><span class="fmt">${t().releasesPage}</span></a></li>`; continue; }
    const rows = new Map();
    for (const [fmt, re, arch] of RULES[ul.dataset.files]) {
      const a = release.assets.find((x) => re.test(x.name));
      if (!a) continue;
      if (!rows.has(fmt)) rows.set(fmt, []);
      rows.get(fmt).push(`<a href="${a.browser_download_url}" title="${a.name} (${(a.size / 1048576).toFixed(0)} MB)">${arch}</a>`);
    }
    ul.innerHTML = rows.size
      ? [...rows].map(([fmt, links]) => `<li><span class="fmt">${fmt}</span><span class="archs">${links.join("")}</span></li>`).join("")
      : `<li><a href="${release.html_url}"><span class="fmt">${t().releasesPage}</span></a></li>`;
  }
  if (release) {
    $("#release-pill").hidden = false;
    $("#release-pill").href = release.html_url;
    $("#release-text").textContent = t().release(release.tag_name, release.prerelease);
  }
}
langHooks.push(renderDownloads);

fetch(`https://api.github.com/repos/${REPO}/releases?per_page=10`, { headers: { Accept: "application/vnd.github+json" } })
  .then((r) => (r.ok ? r.json() : Promise.reject(r.status)))
  .then((list) => { release = list.find((r) => !r.draft && !r.prerelease) || list.find((r) => !r.draft) || null; releaseFailed = !release; })
  .catch(() => { releaseFailed = true; })
  .finally(renderDownloads);

applyLang();
