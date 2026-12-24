// FasterNet Turbo Popup Controller
const API_URL = "http://127.0.0.1:42424/api";

// File and adapter names go into HTML below: never let them act as markup.
const esc = v => String(v ?? "").replace(/[&<>"'`]/g, c => `&#${c.charCodeAt(0)};`);

document.addEventListener("DOMContentLoaded", async () => {
  const statusBadge = document.getElementById("statusBadge");
  const statusText = document.getElementById("statusText");
  const urlInput = document.getElementById("urlInput");
  const downloadBtn = document.getElementById("downloadBtn");
  const interceptToggle = document.getElementById("interceptToggle");
  const taskList = document.getElementById("taskList");

  // Load toggle state from storage
  const storage = await chrome.storage.local.get("autoIntercept");
  interceptToggle.checked = storage.autoIntercept !== false;

  interceptToggle.addEventListener("change", () => {
    chrome.storage.local.set({ autoIntercept: interceptToggle.checked });
  });

  // Handle manual download start
  downloadBtn.addEventListener("click", async () => {
    const rawUrl = urlInput.value.trim();
    if (!rawUrl) return;

    downloadBtn.disabled = true;
    try {
      const res = await fetch(`${API_URL}/download`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: rawUrl })
      });
      if (res.ok) {
        urlInput.value = "";
        await refreshTasks();
      } else {
        alert("Download start failed: " + res.statusText);
      }
    } catch (err) {
      alert("Could not connect to FasterNet engine. Is FasterNet running?");
    } finally {
      downloadBtn.disabled = false;
    }
  });

  // Check connection status & fetch tasks
  async function checkHealth() {
    try {
      const res = await fetch(`${API_URL}/ping`, { signal: AbortSignal.timeout(1500) });
      if (res.ok) {
        statusBadge.className = "status-badge";
        statusText.textContent = "Online";
        return true;
      }
    } catch {
      statusBadge.className = "status-badge offline";
      statusText.textContent = "Offline";
    }
    return false;
  }

  async function refreshTasks() {
    const online = await checkHealth();
    if (!online) {
      taskList.innerHTML = '<div class="empty-state">FasterNet engine is offline.<br>Start FasterNet on your PC to enable Turbo downloads.</div>';
      return;
    }

    try {
      const res = await fetch(`${API_URL}/tasks`);
      if (!res.ok) return;
      const tasks = await res.json();

      if (!tasks || tasks.length === 0) {
        taskList.innerHTML = '<div class="empty-state">No active downloads.<br>Click any download in your browser to parallelize!</div>';
        return;
      }

      taskList.innerHTML = "";
      tasks.forEach(t => {
        const card = document.createElement("div");
        card.className = "task-card";

        const speedText = t.status === "downloading" ? `${t.speed_mbs.toFixed(1)} MB/s` : t.status.toUpperCase();
        const progressVal = t.progress ? t.progress.toFixed(1) : 0;
        const etaText = t.eta_seconds > 0 ? `${t.eta_seconds}s left` : "";

        let adapterBadges = "";
        if (t.adapter_stats) {
          for (const [name, bytes] of Object.entries(t.adapter_stats)) {
            const mb = (bytes / (1024 * 1024)).toFixed(1);
            adapterBadges += `<span class="adapter-tag">${esc(name)}: ${mb}MB</span>`;
          }
        }

        card.innerHTML = `
          <div class="task-filename" title="${esc(t.filename)}">${esc(t.filename)}</div>
          <div class="task-meta">
            <span class="task-speed">${speedText} (${progressVal}%)</span>
            <span>${etaText}</span>
          </div>
          <div class="progress-bar-bg">
            <div class="progress-bar-fill" style="width: ${progressVal}%"></div>
          </div>
          <div class="adapter-tags">${adapterBadges}</div>
        `;
        taskList.appendChild(card);
      });
    } catch (err) {
      console.warn("Tasks refresh error:", err);
    }
  }

  await refreshTasks();
  setInterval(refreshTasks, 1000);
});
