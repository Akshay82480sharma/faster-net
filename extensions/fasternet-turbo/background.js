// FasterNet Turbo Background Service Worker (Manifest V3)
const API_URL = "http://127.0.0.1:42424/api";
const WAIT_MS = 60000; // how long FasterNet gets to receive the first bytes
// Smaller files are done before splitting them could help. The browser fetches those itself, which goes
// through FasterNet's adapter like all other traffic.
const MIN_SIZE_MB = 1;

// Initialize Context Menu and Defaults on Install
chrome.runtime.onInstalled.addListener((details) => {
  chrome.contextMenus.create({
    id: "fasternet-download-link",
    title: "Download with FasterNet",
    contexts: ["link", "video", "audio", "image"]
  });

  chrome.storage.local.get(["autoIntercept", "minSizeMB", "interceptExtensions"], (res) => {
    // Up to 3.0.1 only files over 5 MB went to FasterNet. There was no way to choose that.
    if (details?.reason === "update" && res.minSizeMB === 5) chrome.storage.local.set({ minSizeMB: MIN_SIZE_MB });
    if (res.autoIntercept === undefined) {
      chrome.storage.local.set({
        autoIntercept: true,
        minSizeMB: MIN_SIZE_MB,
        interceptExtensions: [
          "exe", "zip", "iso", "msi", "dmg", "pkg", "tar", "gz", "7z", "rar",
          "mp4", "mkv", "avi", "mov", "bin", "apk", "pdf", "whl", "tar.gz",
          "safetensors", "gguf", "ckpt", "pt", "pth", "onnx", "sft", "model"
        ]
      });
    }
  });
});

// A link picked from the menu: nothing is downloading yet, so there is nothing to lose.
chrome.contextMenus.onClicked.addListener(async (info) => {
  const url = info.linkUrl || info.srcUrl;
  if (!url) return;
  try {
    const task = await sendToFasterNet(url, "");
    notify("FasterNet is downloading it", task.filename || url);
  } catch (err) {
    notify("FasterNet didn't take the download", reason(err));
  }
});

// The browser's own downloads. The browser keeps its download, paused, until FasterNet has really
// received some of the file. If that fails for any reason, the browser's download goes on.
chrome.downloads.onCreated.addListener(async (item) => {
  const url = item.finalUrl || item.url;
  if (!/^https?:/i.test(url || "") || item.state !== "in_progress") return;
  const config = await chrome.storage.local.get(["autoIntercept", "minSizeMB", "interceptExtensions"]);
  if (config.autoIntercept === false || !wanted(item, url, config)) return;
  if (!(await isRunning())) return; // FasterNet is closed: the browser just carries on

  try {
    await chrome.downloads.pause(item.id);
  } catch {
    return; // finished already, or can't be paused
  }
  let task;
  try {
    task = await sendToFasterNet(url, item.filename, item.referrer);
    await received(task.id);
  } catch (err) {
    await chrome.downloads.resume(item.id).catch(() => {});
    notify("Your browser is downloading it instead", reason(err));
    return;
  }
  await chrome.downloads.cancel(item.id).catch(() => {});
  await chrome.downloads.erase({ id: item.id }).catch(() => {});
  notify("FasterNet is downloading it", task.filename || url);
});

function wanted(item, url, config) {
  const name = (item.filename || "").toLowerCase();
  let path = url.toLowerCase();
  try { path = new URL(url).pathname.toLowerCase(); } catch { /* keep the whole address */ }
  const known = (config.interceptExtensions || []).some(ext => path.endsWith("." + ext) || name.endsWith("." + ext));
  return known || item.totalBytes > (config.minSizeMB ?? MIN_SIZE_MB) * 1024 * 1024;
}

async function isRunning() {
  try {
    return (await fetch(`${API_URL}/ping`, { signal: AbortSignal.timeout(1500) })).ok;
  } catch {
    return false;
  }
}

async function sendToFasterNet(url, filename, referrer) {
  const payload = { url, filename: filename || "" };
  if (/^https?:/i.test(referrer || "")) payload.referrer = referrer; // some sites refuse a download without it
  try {
    const cookies = await chrome.cookies.getAll({ url });
    if (cookies.length) payload.cookies = cookies.map(c => `${c.name}=${c.value}`).join("; ");
  } catch { /* without cookies it still works for most sites */ }
  const res = await fetch(`${API_URL}/download`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
    signal: AbortSignal.timeout(10000)
  });
  if (!res.ok) throw new Error((await res.text()).trim() || `FasterNet answered with ${res.status}`);
  return res.json();
}

// received waits until FasterNet has the first bytes. Accepting a link proves nothing: the site may
// still refuse it, for example because the link works only once or needs you to be signed in.
async function received(id) {
  for (const end = Date.now() + WAIT_MS; Date.now() < end; await new Promise(r => setTimeout(r, 300))) {
    const res = await fetch(`${API_URL}/tasks`, { signal: AbortSignal.timeout(5000) });
    const task = ((await res.json()) || []).find(t => t.id === id);
    if (!task) throw new Error("FasterNet dropped the download");
    if (task.status === "error" || task.status === "cancelled") throw new Error(task.error || "The download was cancelled in FasterNet");
    if (task.status === "completed" || task.done_bytes > 0) return;
  }
  throw new Error("The site took too long to answer FasterNet");
}

const reason = err => err instanceof TypeError ? "FasterNet isn't running. Open it and try again." : String(err.message || err);

function notify(title, message) {
  chrome.notifications.create({ type: "basic", iconUrl: "icons/icon-128.png", title, message: message.slice(0, 200) });
}
