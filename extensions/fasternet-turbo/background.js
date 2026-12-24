// FasterNet Turbo Background Service Worker (Manifest V3)
const API_URL = "http://127.0.0.1:42424/api";

// Initialize Context Menu and Defaults on Install
chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({
    id: "fasternet-download-link",
    title: "⚡ Download with FasterNet Turbo (Multi-WAN)",
    contexts: ["link", "video", "audio", "image"]
  });

  chrome.storage.local.get(["autoIntercept", "minSizeMB", "interceptExtensions"], (res) => {
    if (res.autoIntercept === undefined) {
      chrome.storage.local.set({
        autoIntercept: true,
        minSizeMB: 5,
        interceptExtensions: [
          "exe", "zip", "iso", "msi", "dmg", "pkg", "tar", "gz", "7z", "rar",
          "mp4", "mkv", "avi", "mov", "bin", "apk", "pdf", "whl", "tar.gz",
          "safetensors", "gguf", "ckpt", "pt", "pth", "onnx", "sft", "model"
        ]
      });
    }
  });
});

// Handle Context Menu Clicks
chrome.contextMenus.onClicked.addListener(async (info) => {
  const targetUrl = info.linkUrl || info.srcUrl;
  if (!targetUrl) return;

  await dispatchToFasterNet(targetUrl, "");
});

// Intercept Standard Browser Downloads
const processingDownloads = new Set();

chrome.downloads.onCreated.addListener(async (item) => {
  if (!item.url || item.url.startsWith("blob:") || item.url.startsWith("data:")) return;
  if (processingDownloads.has(item.id)) return;

  const config = await chrome.storage.local.get(["autoIntercept", "interceptExtensions"]);
  if (!config.autoIntercept) return;

  // Check if filename matches target extensions
  const urlLower = item.url.toLowerCase();
  const filename = item.filename ? item.filename.toLowerCase() : "";
  const isTargetExt = config.interceptExtensions?.some(ext => 
    urlLower.endsWith(`.${ext}`) || urlLower.includes(`.${ext}?`) || filename.endsWith(`.${ext}`)
  );

  // If size is unknown or >= 5MB, or matches file extension
  if (isTargetExt || item.totalBytes > 5 * 1024 * 1024) {
    processingDownloads.add(item.id);

    try {
      // 1. Cancel the slow single-stream browser download
      await chrome.downloads.cancel(item.id);
      await chrome.downloads.erase({ id: item.id });

      // 2. Dispatch to FasterNet Turbo parallel engine
      await dispatchToFasterNet(item.url, item.filename);
    } catch (err) {
      console.warn("Could not intercept download:", err);
    } finally {
      setTimeout(() => processingDownloads.delete(item.id), 5000);
    }
  }
});

// Dispatch download to FasterNet local Go API
async function dispatchToFasterNet(url, filename) {
  let cookieHeader = "";
  try {
    if (chrome.cookies) {
      const cookies = await chrome.cookies.getAll({ url: url });
      if (cookies && cookies.length > 0) {
        cookieHeader = cookies.map(c => `${c.name}=${c.value}`).join("; ");
      }
    }
  } catch (e) {}

  try {
    const payload = {
      url: url,
      filename: filename || ""
    };
    if (cookieHeader) {
      payload.cookies = cookieHeader;
    }

    const res = await fetch(`${API_URL}/download`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });

    if (!res.ok) {
      throw new Error(`FasterNet returned status ${res.status}`);
    }

    const task = await res.json();
    chrome.notifications.create({
      type: "basic",
      iconUrl: "icons/icon-128.png",
      title: "⚡ FasterNet Turbo Downloader",
      message: `Accelerating ${task.filename || "file"} across all bonded connections!`
    });
  } catch (err) {
    console.error("Failed to connect to FasterNet service:", err);
    chrome.notifications.create({
      type: "basic",
      iconUrl: "icons/icon-128.png",
      title: "FasterNet Service Not Detected",
      message: "Please ensure FasterNet v3.0 is running (Run-FasterNet.bat) on your PC."
    });
  }
}
