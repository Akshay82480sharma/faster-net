"use strict";
// Names from web sites, adapters and files are only ever set as text (see el), never as HTML.
const $ = id => document.getElementById(id);
const SVG = "http://www.w3.org/2000/svg";

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k === "color") e.style.setProperty("--c", v);
    else if (k in e) e[k] = v;
    else e.setAttribute(k, v);
  }
  e.append(...kids);
  return e;
}
function svg(tag, attrs, text) {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  return e;
}
function icon(name) {
  const s = svg("svg", { class: "icon", "aria-hidden": "true" });
  s.append(svg("use", { href: "#i-" + name }));
  return s;
}

function toast(text, action, label) {
  const t = el("div", { className: "toast" }, el("span", {}, text));
  const close = () => t.remove();
  if (action) t.append(el("button", { type: "button", onclick: () => { close(); action(); } }, label));
  $("toasts").append(t);
  setTimeout(close, action ? 15000 : 6000);
}

async function api(path, body) {
  const res = await fetch("/api/" + path, body === undefined ? {} :
    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const text = await res.text();
  if (!res.ok) throw new Error(text.trim() || `error ${res.status}`);
  try { return JSON.parse(text); } catch { return null; }
}
// Runs something the user asked for: the button waits meanwhile, and a failure is said out loud.
async function act(button, work) {
  if (button) button.disabled = true;
  try { return await work(); } catch (e) { toast("That didn't work: " + e.message); } finally { if (button) button.disabled = false; }
}

const speed = mbps => mbps >= 100 ? mbps.toFixed(0) : mbps >= 10 ? mbps.toFixed(1) : mbps >= 0.05 ? mbps.toFixed(2) : "0";
const size = b => b >= 1e9 ? (b / 1e9).toFixed(2) + " GB" : b >= 1e6 ? (b / 1e6).toFixed(1) + " MB" : Math.ceil(b / 1e3) + " kB";
const duration = s => s >= 3600 ? `${Math.floor(s / 3600)} h ${Math.round(s % 3600 / 60)} min` : s >= 60 ? `${Math.round(s / 60)} min` : `${s} s`;
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

// Every adapter keeps its colour in the whole window, in the order they first appear.
const colours = new Map();
const colour = name => {
  if (name === "Default" || name === "System route") return "var(--s5)";
  if (!colours.has(name)) colours.set(name, colours.size);
  return `var(--s${colours.get(name) % 5})`;
};
const labels = new Map(); // adapter -> the user's own name for it
const label = name => name === "Default" || name === "System route" ? "Your connection" : labels.get(name) || name;

/* pages */
const pages = ["home", "downloads", "test", "hotspot", "settings"];
function showPage() {
  const page = pages.includes(location.hash.slice(1)) ? location.hash.slice(1) : "home";
  for (const p of pages) $(p).hidden = p !== page;
  for (const a of document.querySelectorAll("nav a")) {
    if (a.hash === "#" + page) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  }
  document.querySelector("main").scrollTop = 0;
  if (page === "settings") loadBypass();
  if (page === "home") { drawStrands(); drawChart(); }
}
addEventListener("hashchange", showPage);

/* home */
let asking = false, takingOver = 0;
let status = null, rows = "", history = [], switching = null;

function linkRow(a) {
  const kind = a.is_tether || a.phone ? "phone" : /wi-?fi|wlan|wireless/i.test(a.name + " " + a.desc) ? "wifi" : "cable";
  const select = el("select", {
    ariaLabel: `When to use ${label(a.name)}`, title: "When this connection is used",
    onchange: () => act(select, () => api("speedify/priority", { adapter: a.name, priority: select.value }))
  }, ...[["always", "Always"], ["secondary", "Secondary"], ["backup", "Backup only"], ["never", "Never"]].map(([v, t]) => el("option", { value: v }, t)));
  const row = el("li", { className: "link", title: a.desc || "", color: colour(a.name) }, icon(kind), el("b", {}, label(a.name)), el("span", { className: "rate" }), select);
  row.dataset.name = a.name;
  return row;
}

function showStatus(s) {
  status = s;
  const adapters = s.adapters || [];
  for (const a of adapters) if (a.label) labels.set(a.name, a.label);
  const key = JSON.stringify(adapters.map(a => [a.name, a.label, a.is_tether]));
  if (key !== rows) { // only when the list changes, so an open menu is not closed under the user's hand
    rows = key;
    $("links").replaceChildren(...adapters.map(linkRow));
    if (adapters.length < 2) {
      $("links").append(el("li", { className: "link ghost" }, icon("plus"), el("span", {}, adapters.length ? "Add a second connection" : "No connection found")));
    }
  }
  adapters.forEach((a, i) => {
    const row = $("links").children[i], rate = row.querySelector(".rate"), select = row.querySelector("select");
    const dead = a.state === "no internet";
    rate.textContent = dead ? "No internet" : a.state === "checking" ? "Checking" : `↓ ${speed(a.down_mbps)}  ↑ ${speed(a.up_mbps)}`;
    rate.classList.toggle("bad", dead);
    row.classList.toggle("idle", a.priority === "never");
    if (document.activeElement !== select) select.value = a.priority;
  });

  const on = s.engine_active, usable = adapters.filter(a => a.priority !== "never" && a.state !== "no internet");
  if (switching !== null && switching.want === on) switching = null;
  const btn = $("mergeBtn");
  btn.classList.toggle("on", on);
  btn.disabled = switching !== null || asking || !(s.can_merge || s.can_ask);
  btn.textContent = asking ? "Waiting for Windows" : switching ? (switching.want ? "Starting" : "Pausing") : on ? "Pause merging" : "Start merging";
  $("heroTitle").textContent = on ? (usable.length > 1 ? `${usable.length} connections, one internet` : "Merging is on, with one connection")
    : adapters.length > 1 ? `${adapters.length} connections ready` : adapters.length ? "One connection so far" : "No connection found";
  $("heroText").textContent = asking ? "Choose Yes when Windows asks for permission. If you don't see the question, look for a shield flashing on the taskbar."
    : s.can_ask ? (adapters.length > 1 ? "Press Start merging to use them together. Windows asks for permission first." : "Merging needs two or more. Windows asks for permission when you start.")
    : !s.can_merge ? "Merging needs administrator rights. Close FasterNet, start it again and choose Yes when Windows asks."
    : on ? (usable.length > 1 ? "New connections are shared out over all of them." : s.game_tunnel?.on ? "Blocked games have a way through. Add another connection to get more speed." : "Add another one to get more speed.")
    : adapters.length > 1 ? "Merging is off, so your apps use one of them." : "FasterNet needs two or more to make a difference.";
  $("addPhone").hidden = adapters.length > 1;
  $("totalDown").textContent = speed(s.total_down_mbps);
  $("totalUp").textContent = speed(s.total_up_mbps);

  history.push([s.total_down_mbps, s.total_up_mbps]);
  history = history.slice(-60);
  if (!$("home").hidden) { drawStrands(); drawChart(); }

  for (const r of document.getElementsByName("mode")) r.checked = r.value === s.mode;
  if (document.activeElement !== $("overflow") && !$("overflow").dataset.dirty) $("overflow").value = s.overflow_mbps > 0 ? s.overflow_mbps : "";
  showProxy(s.vpn_state || "none", s.vpn_summary);
  showTunnel(s.game_tunnel || {}, on);
  const phone = adapters.find(a => a.is_tether);
  $("gameText").textContent = phone ? `That is ${label(phone.name)}, your USB phone.` : "That is a USB phone if one is plugged in; right now there is none.";
}

// One strand per connection, as thick as its share of the traffic. Merged, they end side by side.
function drawStrands() {
  const box = $("strands"), w = box.clientWidth, h = box.clientHeight, adapters = status?.adapters || [];
  if (!status || !w || !h) return;
  const on = status.engine_active, top = box.getBoundingClientRect().top;
  const most = Math.max(1, ...adapters.map(a => a.down_mbps + a.up_mbps));
  const width = adapters.map(a => 4 + 18 * (a.down_mbps + a.up_mbps) / most);
  const joined = adapters.map(a => on && a.priority !== "never" && a.state !== "no internet");
  let end = h / 2 - width.reduce((sum, x, i) => sum + (joined[i] ? x : 0), 0) / 2;
  box.classList.toggle("on", on);
  while (box.children.length > adapters.length) box.lastChild.remove();
  adapters.forEach((a, i) => {
    const r = $("links").children[i].getBoundingClientRect(), y = r.top + r.height / 2 - top;
    let to = y, d = `M0 ${y}H${w * 0.38}`; // not in use: it stops short
    if (joined[i]) {
      to = end + width[i] / 2;
      end += width[i];
      d = `M0 ${y}C${w * 0.5} ${y} ${w * 0.35} ${to} ${w * 0.8} ${to}H${w}`;
    }
    const busy = joined[i] && a.down_mbps + a.up_mbps > 0.05;
    // The elements stay, so the movement doesn't jump back every second.
    const g = box.children[i] || box.appendChild(svg("g", {}));
    if (!g.children.length) g.append(svg("path", {}), svg("path", { class: "moving" }));
    const [strand, light] = g.children;
    g.setAttribute("opacity", joined[i] ? 1 : 0.45);
    for (const p of g.children) p.setAttribute("d", d);
    strand.setAttribute("stroke", colour(a.name));
    strand.setAttribute("stroke-width", joined[i] ? width[i] : 4);
    light.setAttribute("stroke-width", Math.max(2, width[i] * 0.3));
    light.toggleAttribute("hidden", !busy);
  });
}

function drawChart() {
  const box = $("chart"), w = box.clientWidth, h = 170, base = h - 24;
  if (!w) return;
  const peak = Math.max(...history.flat(), 0);
  let top = 1;
  for (const step of [1, 2, 4, 6, 10, 20, 30, 50, 80, 120, 160, 250, 400, 600, 1000, 2000, 5000, 10000]) { top = step; if (step >= peak) break; }
  const x = i => w - (history.length - 1 - i) * (w - 1) / 59, y = v => base - v / top * (base - 20);
  const line = k => history.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(p[k]).toFixed(1)}`).join("");
  const parts = [0, top / 2, top].flatMap(v => [
    svg("path", { d: `M0 ${y(v)}H${w}`, stroke: "var(--line)" }),
    svg("text", { x: 0, y: y(v) - 5 }, v === top ? `${v} Mbit/s` : v ? String(v) : "")
  ]);
  if (history.length > 1) {
    parts.push(svg("path", { d: `${line(0)}V${base}H${x(0)}Z`, fill: "var(--ink)", opacity: 0.12 }),
      svg("path", { d: line(1), fill: "none", stroke: "var(--edge)", "stroke-width": 2, "stroke-dasharray": "3 4" }),
      svg("path", { d: line(0), fill: "none", stroke: "var(--ink)", "stroke-width": 2.5 }));
  }
  const at = (tx, text, fill) => { const t = svg("text", { x: tx, y: h - 4 }, text); t.style.fill = fill; return t; };
  parts.push(at(0, "Download (solid)", "var(--ink)"), at(130, "Upload (dotted)", "var(--soft)"));
  box.replaceChildren(...parts);
  const avg = history.reduce((n, p) => n + p[0], 0) / Math.max(1, history.length);
  $("chartText").textContent = `Fastest ${speed(Math.max(0, ...history.map(p => p[0])))}, average ${speed(avg)} Mbit/s`;
}
new ResizeObserver(() => { if (status && !$("home").hidden) { drawStrands(); drawChart(); } }).observe($("flow"));

// Without administrator rights the button asks for them first. A copy that has them then takes this
// window over and starts merging by itself as soon as two connections work.
async function askWindows() {
  asking = true;
  showStatus(status);
  try {
    await api("engine/elevate", {});
    takingOver = Date.now() + 45000;
  } catch (e) {
    toast(e.message);
  }
  asking = false;
  poll();
}
$("mergeBtn").addEventListener("click", async () => {
  if (status.can_ask) return askWindows();
  const want = !status.engine_active, mine = { want };
  switching = mine;
  showSwitching();
  try {
    await api("engine/toggle", { enable: want });
  } catch (e) {
    switching = null;
    toast(`Merging could not be ${want ? "started" : "paused"}: ${e.message}`);
  }
  setTimeout(() => { if (switching === mine) { switching = null; toast("FasterNet didn't answer. Close it and start it again as administrator."); } }, 15000);
  poll();
});
const showSwitching = () => { $("mergeBtn").disabled = true; $("mergeBtn").textContent = switching.want ? "Starting" : "Pausing"; };

/* downloads */
const taskRows = new Map();
const testNames = /^FasterNet_SpeedTest_/;

const words = { probing: "Asking the server", completed: "Done", cancelled: "Cancelled", paused: "Paused", error: "Stopped" };

function shares(t, total) {
  return Object.entries(t.adapter_stats || {}).sort().map(([name, bytes]) => ({ name, bytes, part: total > 0 ? Math.min(100, bytes / total * 100) : 0 }));
}
function fillTrack(track, list, progress) {
  const sum = list.reduce((n, s) => n + s.part, 0);
  let bits = list.map(s => [colour(s.name), sum ? s.part / sum * progress : 0]);
  if (!sum) bits = [["var(--s5)", progress]]; // an earlier run's part: nobody knows which link fetched it
  while (track.children.length > bits.length) track.lastChild.remove();
  bits.forEach(([c, w], i) => {
    const bit = track.children[i] || track.appendChild(el("i"));
    bit.style.setProperty("--c", c);
    bit.style.width = w + "%";
  });
}

function taskButtons(t) {
  const b = (path, text, cls = "") => {
    const x = el("button", { type: "button", className: cls, onclick: () => act(x, async () => { await api(`${path}?id=${encodeURIComponent(t.id)}`, {}); await pollTasks(); }) }, text);
    return x;
  };
  switch (t.status) {
    case "probing": return [b("cancel", "Cancel", "danger")];
    case "downloading": return [...(t.total_blocks > 0 ? [b("pause", "Pause")] : []), b("cancel", "Cancel", "danger")];
    case "paused": case "error": return [...(t.resumable ? [b("resume", "Resume", "primary")] : []), b("remove", "Delete", "danger")];
    case "completed": return [el("button", { type: "button", onclick: () => act(null, () => api("open-folder", { path: t.dest_path })) }, "Show in folder"), b("remove", "Clear")];
    default: return [b("remove", "Clear")];
  }
}

function showTasks(all) {
  const tasks = all.filter(t => !testNames.test(t.filename)).reverse();
  const active = tasks.filter(t => t.status === "downloading" || t.status === "probing").length;
  $("navDownloads").textContent = active;
  $("navDownloads").hidden = !active;
  $("noTasks").hidden = tasks.length > 0;
  for (const [id, r] of taskRows) if (!tasks.some(t => t.id === id)) { r.root.remove(); taskRows.delete(id); }
  tasks.forEach((t, i) => {
    let r = taskRows.get(t.id);
    if (!r) {
      r = { name: el("b"), actions: el("div", { className: "actions" }), track: el("div", { className: "track" }), text: el("p"), legend: el("ul", { className: "legend" }) };
      r.root = el("article", { className: "task" }, el("div", {}, r.name, r.actions), r.track, r.text, r.legend);
      taskRows.set(t.id, r);
    }
    if ($("tasks").children[i] !== r.root) $("tasks").insertBefore(r.root, $("tasks").children[i] || null);
    r.name.textContent = t.filename || t.url;
    const key = t.status + t.resumable + (t.total_blocks > 0);
    if (key !== r.key) { r.key = key; r.actions.replaceChildren(...taskButtons(t)); }
    const list = shares(t, t.total_bytes);
    fillTrack(r.track, list, t.progress);
    const amount = t.total_bytes > 0 ? (t.status === "completed" ? size(t.total_bytes) : `${size(t.done_bytes)} of ${size(t.total_bytes)}`) : t.done_bytes ? size(t.done_bytes) : "";
    const parts = t.status === "downloading"
      ? [`${speed(t.speed_mbs * 1.048576 * 8)} Mbit/s`, amount, t.eta_seconds > 0 ? `${duration(t.eta_seconds)} left` : ""]
      : [t.error ? `${words[t.status]}: ${t.error}` : words[t.status], t.status === "cancelled" ? "" : amount];
    r.text.textContent = parts.filter(Boolean).join("  ·  ");
    r.text.classList.toggle("bad", t.status === "error");
    r.legend.replaceChildren(...(list.length > 1 ? list : []).map(s => el("li", { color: colour(s.name) }, `${label(s.name)} ${size(s.bytes)}`)));
  });
}

async function download(url, more = {}) {
  await api("download", { url, ...more });
  await pollTasks();
}
$("dlForm").addEventListener("submit", e => {
  e.preventDefault();
  act(e.submitter, async () => { await download($("dlUrl").value.trim()); $("dlUrl").value = ""; });
});
$("modelForm").addEventListener("submit", e => {
  e.preventDefault();
  act(e.submitter, async () => {
    const found = await api("model/resolve?query=" + encodeURIComponent($("modelQuery").value.trim())) || [];
    $("models").replaceChildren(...found.map(m => {
      const b = el("button", { type: "button", onclick: () => act(b, async () => { await download(m.url, { filename: m.filename, dir: m.target_dir }); toast("Added to your downloads"); }) }, "Download");
      return el("li", {}, el("span", {}, m.filename, el("small", {}, m.target_dir || m.save_path)), b);
    }));
    if (!found.length) $("models").append(el("li", {}, el("span", {}, "Nothing found. Try a shorter name, or search on huggingface.co and paste the link above.")));
  });
});

/* speed test */
let testId = null;
$("testBtn").addEventListener("click", () => act(null, async () => {
  $("testBtn").disabled = true;
  try {
    const t = await api("speedtest", { url: $("testServer").value });
    testId = t.id;
    $("testText").textContent = "Connecting";
    $("testShare").replaceChildren();
  } catch (e) { $("testBtn").disabled = false; throw e; }
}));
let testBest = 0, testStart = 0;
function showTest(all) {
  const t = testId && all.find(t => t.id === testId);
  if (!t) return;
  const list = shares(t, t.total_bytes);
  fillTrack($("testBar"), list, t.progress);
  $("testShare").replaceChildren(...list.filter(s => s.bytes).map(s => el("li", { color: colour(s.name) }, `${label(s.name)} ${Math.round(s.bytes / Math.max(1, t.done_bytes) * 100)}%`)));
  if (t.status === "probing") { testStart = 0; return; }
  if (t.status === "downloading") {
    if (!testStart) testStart = performance.now();
    $("testSpeed").textContent = speed(t.speed_mbs * 1.048576 * 8);
    $("testText").textContent = `${size(t.done_bytes)} of ${size(t.total_bytes)}`;
    testBest = t.done_bytes * 8 / 1e6 / Math.max(0.5, (performance.now() - testStart) / 1000);
    return;
  }
  testId = null;
  $("testBtn").disabled = false;
  $("testBtn").textContent = "Test again";
  if (t.status !== "completed") { $("testSpeed").textContent = "0"; $("testText").textContent = `The test stopped: ${t.error || t.status}`; return; }
  if (testStart) $("testSpeed").textContent = speed(testBest);
  const used = list.filter(s => s.bytes).length;
  $("testText").textContent = used > 1 ? `Average speed, using ${used} connections together.` : "Average speed, using one connection. Add a second one and test again to compare.";
}

/* hotspot */
let hotspot = null, hsBusy = false;
function showHotspot(h) {
  hotspot = h;
  const ok = h && h.supported, on = ok && h.is_on;
  const all = on && (h.profile_name || "").toLowerCase() === "faster-net";
  $("hsBtn").disabled = !ok || hsBusy;
  $("hsBtn").classList.toggle("on", !!on);
  if (!hsBusy) $("hsBtn").textContent = on ? "Stop sharing" : "Start sharing";
  $("hsForm").hidden = !ok;
  $("navHotspot").hidden = !on;
  $("navHotspot").textContent = on ? h.client_count || "on" : "";
  $("hsTitle").textContent = on ? (h.client_count ? `Shared with ${plural(h.client_count, "device")}` : "Your hotspot is on") : "Share your internet";
  $("hsText").textContent = !ok ? `This computer can't share its connection right now${h && h.error ? `: ${h.error}` : "."}`
    : all ? "Your devices use all your connections together."
    : on ? `Your devices only use ${h.profile_name || "one connection"}. Start merging on Home, then stop and start sharing.`
    : "Phones, tablets and laptops nearby can use your connections over Wi-Fi.";
  for (const [id, v] of [["hsName", h && h.ssid], ["hsPass", h && h.passphrase]]) {
    if (v && !$(id).dataset.dirty) $(id).value = v;
  }
}
const pollHotspot = async force => { try { showHotspot(await api("hotspot/status" + (force ? "?force=true" : ""))); } catch { /* the next poll tries again */ } };
$("hsBtn").addEventListener("click", async () => {
  const enable = !(hotspot && hotspot.is_on);
  hsBusy = true;
  $("hsBtn").textContent = enable ? "Starting" : "Stopping";
  await act($("hsBtn"), async () => {
    const r = await api("hotspot/toggle", { enable });
    if (r && r.success === false) throw new Error(r.error || "Windows refused");
  });
  hsBusy = false;
  pollHotspot(true);
});
for (const id of ["hsName", "hsPass", "overflow"]) $(id).addEventListener("input", () => { $(id).dataset.dirty = "1"; });
$("hsShow").addEventListener("click", () => {
  const show = $("hsPass").type === "password";
  $("hsPass").type = show ? "text" : "password";
  $("hsShow").textContent = show ? "Hide" : "Show";
  $("hsShow").setAttribute("aria-pressed", show);
});
$("hsForm").addEventListener("submit", e => {
  e.preventDefault();
  act(e.submitter, async () => {
    const r = await api("hotspot/configure", { ssid: $("hsName").value.trim(), password: $("hsPass").value });
    if (r && r.success === false) throw new Error(r.error || "Windows refused");
    delete $("hsName").dataset.dirty; delete $("hsPass").dataset.dirty;
    toast("Saved");
  });
});

/* settings */
$("modes").addEventListener("change", e => act(null, () => api("speedify/mode", { mode: e.target.value })));
$("overflowForm").addEventListener("submit", e => {
  e.preventDefault();
  act(e.submitter, async () => {
    await api("speedify/overflow", { overflow_mbps: Number($("overflow").value) || 0 });
    delete $("overflow").dataset.dirty;
    toast("Saved");
  });
});

async function loadBypass() {
  try {
    const c = await api("speedify/settings"), all = [...c.bypass_domains || [], ...c.bypass_ips || [], ...(c.bypass_ports || []).map(String)];
    $("bypassList").replaceChildren(...all.map(target => {
      const b = el("button", { type: "button", ariaLabel: `Remove ${target}`, onclick: () => act(b, () => changeBypass("remove", target)) }, "×");
      return el("li", {}, target, b);
    }));
  } catch { /* shown again when the page is opened */ }
}
const changeBypass = async (action, target) => { await api("speedify/bypass", { action, target }); await loadBypass(); };
$("bypassForm").addEventListener("submit", e => {
  e.preventDefault();
  act(e.submitter, async () => { await changeBypass("add", $("bypassInput").value.trim()); $("bypassInput").value = ""; });
});

// The proxy's real state, judged by its connections. The switch alone proves nothing.
const proxyStates = {
  none: ["No proxy", "Your traffic goes out directly over your own connections."],
  off: ["Proxy is off", "Your traffic goes out directly over your own connections."],
  waiting: ["Proxy is on, not used yet", "Nothing has gone through it yet, so FasterNet can't tell whether it works."],
  working: ["Proxy is working", "Connections are going through it."],
  failing: ["Proxy isn't connecting", "The latest connections through it failed. Check that it is running and that its address is right."]
};
function showProxy(state, summary) {
  const [title, text] = proxyStates[state] || proxyStates.none, set = state !== "none" && state in proxyStates;
  $("proxyTitle").textContent = title;
  $("proxyTitle").classList.toggle("bad", state === "failing");
  $("proxyText").textContent = set && state !== "off" && summary ? `${text} (${summary})` : text;
  $("proxySwitch").disabled = !set;
  $("proxySwitch").checked = set && state !== "off";
}
$("proxySwitch").addEventListener("change", e => act(null, async () => { try { await api("vpn/toggle", { enable: e.target.checked }); } finally { poll(); } }));
// Blocked games: a tunnel only for their sites, so everything else keeps its speed.
function showTunnel(t, on) {
  const text = !t.set ? "Your network blocks a game? Choose a WireGuard file, for example one for Cloudflare WARP or your own VPN."
    : !t.on ? "Off. Games connect like everything else."
    : !on ? "On, but it only works while merging is on. One connection is enough."
    : { waiting: "On. No game has needed it yet.", working: "Working: a game got through.", failing: "The tunnel isn't answering. Your network may block it too, or the file is out of date." }[t.state] || "Starting";
  $("tunnelText").textContent = text;
  $("tunnelText").classList.toggle("bad", !!(t.on && on && t.state === "failing"));
  $("tunnelSwitch").disabled = !t.set;
  $("tunnelSwitch").checked = t.set && t.on;
  $("tunnelPick").textContent = t.set ? "Change WireGuard file" : "Choose WireGuard file";
}
$("tunnelSwitch").addEventListener("change", e => act(null, async () => { try { await api("games/tunnel", { enable: e.target.checked }); } finally { poll(); } }));
$("tunnelFile").addEventListener("change", e => act(null, async () => {
  const file = e.target.files[0];
  e.target.value = "";
  if (!file) return;
  if (file.size > 20000) throw new Error("that file is too big to be a WireGuard file");
  await api("games/tunnel", { enable: true, conf: await file.text() });
  toast("Blocked games now have a way through");
  poll();
}));
$("extBtn").addEventListener("click", e => act(e.target, () => api("open-folder", { path: "extension" })));
$("fixBtn").addEventListener("click", e => act(e.target, async () => { const r = await api("engine/deconflict", {}); toast((r && r.message) || "Checked"); }));

/* copied links */
let lastLink = "";
const fileLink = /^https?:\/\/\S+\.(zip|exe|iso|bin|mp4|mkv|tar|gz|dmg|msi|7z|rar|deb|rpm|apk|safetensors|pt|pth|ckpt|gguf|onnx)(\?\S*)?$/i;
$("clipSwitch").checked = localStorage.clip !== "off";
$("clipSwitch").addEventListener("change", e => { localStorage.clip = e.target.checked ? "on" : "off"; });
addEventListener("focus", async () => {
  if (!$("clipSwitch").checked) return;
  try {
    const text = (await navigator.clipboard.readText()).trim();
    if (text === lastLink || !fileLink.test(text)) return;
    lastLink = text;
    toast(`Download ${decodeURIComponent(new URL(text).pathname.split("/").pop())}?`, () => { location.hash = "downloads"; act(null, () => download(text)); }, "Download");
  } catch { /* the browser said no, or the clipboard holds no text */ }
});

/* polling: one request of a kind at a time */
async function poll() {
  try {
    const s = await api("status");
    if (takingOver) {
      if (s.can_merge && !s.can_ask) { takingOver = 0; pollHotspot(true); }
      else if (Date.now() > takingOver) { takingOver = 0; toast("FasterNet didn't start. Its log is faster-net.log in %LOCALAPPDATA%\\faster-net."); }
    }
    showStatus(s);
    $("offline").hidden = true;
  } catch {
    if (takingOver > Date.now()) $("heroText").textContent = "Starting FasterNet with permission";
    else { takingOver = 0; $("offline").hidden = false; }
  }
}
async function pollTasks() {
  try { const all = await api("tasks") || []; showTasks(all); showTest(all); } catch { /* poll says when FasterNet is gone */ }
}
const loop = async (work, ms) => { for (;;) { await work(); await new Promise(r => setTimeout(r, ms)); } };
showPage();
loop(poll, 1000);
loop(pollTasks, 1000);
pollHotspot(true);
setInterval(() => { if (!hsBusy && !document.hidden) pollHotspot(false); }, 5000);
api("ping").then(p => { $("version").textContent = p.version; }).catch(() => {});
