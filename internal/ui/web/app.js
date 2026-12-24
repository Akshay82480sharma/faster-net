// FasterNet v3.0 Pro Desktop Controller
// Engineered by Akshay Sharma
const API = "/api";

// Names from web sites, adapters and files go into HTML below: never let them act as markup.
const esc = v => String(v ?? "").replace(/[&<>"'`]/g, c => `&#${c.charCodeAt(0)};`);

document.addEventListener("DOMContentLoaded", () => {
  // Navigation Tabs
  const navButtons = document.querySelectorAll(".nav-btn");
  const tabPanes = document.querySelectorAll(".tab-pane");

  function switchTab(tabName) {
    navButtons.forEach(b => b.classList.remove("active"));
    tabPanes.forEach(p => p.classList.remove("active"));

    const btn = document.querySelector(`.nav-btn[data-tab="${tabName}"]`);
    const target = document.getElementById(`tab-${tabName}`);
    if (btn) btn.classList.add("active");
    if (target) target.classList.add("active");
  }

  navButtons.forEach(btn => {
    btn.addEventListener("click", () => switchTab(btn.dataset.tab));
  });

  // Header Elements
  const totalDownSpeed = document.getElementById("totalDownSpeed");
  const totalDownDetail = document.getElementById("totalDownDetail");
  const totalUpSpeed = document.getElementById("totalUpSpeed");
  const totalUpDetail = document.getElementById("totalUpDetail");
  const engineToggle = document.getElementById("engineToggle");
  const vpnToggle = document.getElementById("vpnToggle");
  const vpnStatusBadge = document.getElementById("vpnStatusBadge");
  const headerBenchmarkBtn = document.getElementById("headerBenchmarkBtn");

  // Bonding Elements
  const multiWanBanner = document.getElementById("multiWanBanner");
  const adaptersGrid = document.getElementById("adaptersGrid");
  const refreshNicsBtn = document.getElementById("refreshNicsBtn");
  const deconflictBtn = document.getElementById("deconflictBtn");

  // Graph Elements
  const canvas = document.getElementById("trafficCanvas");
  const ctx = canvas ? canvas.getContext("2d") : null;
  const graphPeakText = document.getElementById("graphPeakText");
  const graphAvgText = document.getElementById("graphAvgText");
  const graphCurrentText = document.getElementById("graphCurrentText");

  // Downloader Elements
  const quickUrlInput = document.getElementById("quickUrlInput");
  const quickStartBtn = document.getElementById("quickStartBtn");
  const taskCardsList = document.getElementById("taskCardsList");
  const activeDlCount = document.getElementById("activeDlCount");
  const dlSummaryText = document.getElementById("dlSummaryText");

  // Benchmark Elements
  const startBenchmarkBtn = document.getElementById("startBenchmarkBtn");
  const speedoFillArc = document.getElementById("speedoFillArc");
  const benchmarkSpeedNum = document.getElementById("benchmarkSpeedNum");
  const benchmarkSpeedUnit = document.getElementById("benchmarkSpeedUnit");
  const benchmarkSpeedSub = document.getElementById("benchmarkSpeedSub");
  const benchmarkStatusText = document.getElementById("benchmarkStatusText");
  const benchmarkBreakdown = document.getElementById("benchmarkBreakdown");
  const benchmarkContribBars = document.getElementById("benchmarkContribBars");
  const benchmarkVerdict = document.getElementById("benchmarkVerdict");
  const benchPresetBtns = document.querySelectorAll(".benchmark-preset-buttons button");

  // Clipboard & Toast Elements
  const clipboardToggle = document.getElementById("clipboardToggle");
  const clipboardToast = document.getElementById("clipboardToast");
  const toastUrlPreview = document.getElementById("toastUrlPreview");
  const toastStartBtn = document.getElementById("toastStartBtn");
  const toastCloseBtn = document.getElementById("toastCloseBtn");
  const openExtFolderBtn = document.getElementById("openExtFolderBtn");

  // VPN Elements

  // Hotspot Elements
  const headerHotspotToggle = document.getElementById("headerHotspotToggle");
  const hotspotBadge = document.getElementById("hotspotBadge");
  const bondingHotspotStatusPill = document.getElementById("bondingHotspotStatusPill");
  const bondingHotspotToggleBtn = document.getElementById("bondingHotspotToggleBtn");
  const bondingHotspotDetails = document.getElementById("bondingHotspotDetails");
  const bondingHotspotSSID = document.getElementById("bondingHotspotSSID");
  const bondingHotspotPassword = document.getElementById("bondingHotspotPassword");
  const bondingHotspotClients = document.getElementById("bondingHotspotClients");
  const copyBondingSsidBtn = document.getElementById("copyBondingSsidBtn");
  const copyBondingPassBtn = document.getElementById("copyBondingPassBtn");

  const hotspotMainStatusBadge = document.getElementById("hotspotMainStatusBadge");
  const hotspotMainToggleBtn = document.getElementById("hotspotMainToggleBtn");
  const hotspotSsidInput = document.getElementById("hotspotSsidInput");
  const hotspotPassInput = document.getElementById("hotspotPassInput");
  const hotspotSaveConfigBtn = document.getElementById("hotspotSaveConfigBtn");
  const hotspotConnectedCount = document.getElementById("hotspotConnectedCount");
  const hotspotBandText = document.getElementById("hotspotBandText");

  // State
  let activeBenchmarkTaskId = null;
  let benchmarkSelectedUrl = "https://bom1-ynm1.speedtest.network.ovh.net/files/100Mb.dat";
  let peakSpeedMbps = 0.0;
  let speedHistory = []; // { down: float, up: float, time: ms }
  const MAX_HISTORY_SECONDS = 60;
  let lastDetectedClipboardUrl = "";

  // ---------------------------------------------------------------------------
  // Speed Auto-Formatting Helpers
  // ---------------------------------------------------------------------------
  function formatSpeed(mbps) {
    if (!mbps || mbps < 0.001) {
      return { main: "0.00 Mbit/s", sub: "0.0 KB/s" };
    }
    const kbs = (mbps * 1e6) / (8 * 1024);
    if (mbps < 0.1) {
      return { main: `${kbs.toFixed(1)} KB/s`, sub: `${(mbps * 1000).toFixed(0)} Kbps` };
    } else if (mbps < 1.0) {
      return { main: `${(mbps * 1000).toFixed(0)} Kbps`, sub: `${kbs.toFixed(1)} KB/s` };
    } else {
      return { main: `${mbps.toFixed(2)} Mbit/s`, sub: `${(kbs / 1024).toFixed(2)} MB/s` };
    }
  }

  function formatNicRate(mbps) {
    if (!mbps || mbps < 0.001) return "0.00 Mbit/s";
    const kbs = (mbps * 1e6) / (8 * 1024);
    if (mbps < 0.1) {
      return `${kbs.toFixed(1)} KB/s`;
    } else if (mbps < 1.0) {
      return `${(mbps * 1000).toFixed(0)} Kbps (${kbs.toFixed(1)} KB/s)`;
    }
    return `${mbps.toFixed(2)} Mbit/s`;
  }

  // ---------------------------------------------------------------------------
  // Canvas Real-Time Hardware Waveform Graph
  // ---------------------------------------------------------------------------
  function resizeCanvas() {
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    canvas.width = rect.width * dpr;
    canvas.height = rect.height * dpr;
    if (ctx) ctx.scale(dpr, dpr);
  }
  window.addEventListener("resize", resizeCanvas);
  setTimeout(resizeCanvas, 50);

  function drawTrafficGraph() {
    if (!canvas || !ctx) return;
    const rect = canvas.getBoundingClientRect();
    const width = rect.width;
    const height = rect.height;

    ctx.clearRect(0, 0, width, height);

    // Calculate max scale dynamically (minimum 1.0 Mbit/s)
    let maxVal = 1.0;
    let sumDown = 0;
    for (const pt of speedHistory) {
      if (pt.down > maxVal) maxVal = pt.down;
      if (pt.up > maxVal) maxVal = pt.up;
      sumDown += pt.down;
    }
    maxVal = maxVal * 1.25; // 25% headroom

    // Update stats pills
    const curr = speedHistory.length > 0 ? speedHistory[speedHistory.length - 1].down : 0;
    const avg = speedHistory.length > 0 ? (sumDown / speedHistory.length) : 0;
    if (curr > peakSpeedMbps) peakSpeedMbps = curr;

    if (graphPeakText) graphPeakText.textContent = `Peak: ${peakSpeedMbps.toFixed(2)} Mbit/s`;
    if (graphAvgText) graphAvgText.textContent = `Avg: ${avg.toFixed(2)} Mbit/s`;
    if (graphCurrentText) graphCurrentText.textContent = `Current: ${formatNicRate(curr)}`;

    // Draw subtle gridlines
    ctx.strokeStyle = "rgba(30, 41, 59, 0.6)";
    ctx.lineWidth = 1;
    ctx.beginPath();
    for (let i = 1; i <= 3; i++) {
      const y = height - (height * (i / 4));
      ctx.moveTo(0, y);
      ctx.lineTo(width, y);
    }
    ctx.stroke();

    // Draw scale numbers
    ctx.fillStyle = "#64748b";
    ctx.font = "9px monospace";
    ctx.fillText(`${(maxVal * 0.75).toFixed(1)}M`, 4, height * 0.25 + 10);
    ctx.fillText(`${(maxVal * 0.5).toFixed(1)}M`, 4, height * 0.5 + 10);

    if (speedHistory.length < 2) return;

    // Draw curve helper
    function plotCurve(dataProp, strokeColor, gradStart, gradEnd) {
      ctx.save();
      const points = [];
      const step = width / (MAX_HISTORY_SECONDS - 1);
      const startOffset = width - ((speedHistory.length - 1) * step);

      for (let i = 0; i < speedHistory.length; i++) {
        const x = startOffset + (i * step);
        const val = speedHistory[i][dataProp];
        const y = height - ((val / maxVal) * (height - 12)) - 6;
        points.push({ x, y });
      }

      // Draw Gradient Area
      ctx.beginPath();
      ctx.moveTo(points[0].x, height);
      for (let i = 0; i < points.length; i++) {
        ctx.lineTo(points[i].x, points[i].y);
      }
      ctx.lineTo(points[points.length - 1].x, height);
      ctx.closePath();

      const grad = ctx.createLinearGradient(0, 0, 0, height);
      grad.addColorStop(0, gradStart);
      grad.addColorStop(1, gradEnd);
      ctx.fillStyle = grad;
      ctx.fill();

      // Draw Line
      ctx.beginPath();
      ctx.moveTo(points[0].x, points[0].y);
      for (let i = 1; i < points.length; i++) {
        ctx.lineTo(points[i].x, points[i].y);
      }
      ctx.strokeStyle = strokeColor;
      ctx.lineWidth = 2;
      ctx.shadowColor = strokeColor;
      ctx.shadowBlur = 6;
      ctx.stroke();

      ctx.restore();
    }

    // Plot Upload (Purple) first, then Download (Cyan) on top
    plotCurve("up", "#8b5cf6", "rgba(139, 92, 246, 0.25)", "rgba(139, 92, 246, 0.0)");
    plotCurve("down", "#06b6d4", "rgba(6, 182, 212, 0.35)", "rgba(6, 182, 212, 0.0)");
  }

  // ---------------------------------------------------------------------------
  // Polling Hardware Status (/api/status)
  // ---------------------------------------------------------------------------
  async function fetchNics() {
    try {
      const res = await fetch(`${API}/status`);
      if (!res.ok) return;
      const data = await res.json();

      // Push to sliding history for live graph
      const downMbps = data.total_down_mbps || 0;
      const upMbps = data.total_up_mbps || 0;
      speedHistory.push({ down: downMbps, up: upMbps, time: Date.now() });
      if (speedHistory.length > MAX_HISTORY_SECONDS) {
        speedHistory.shift();
      }
      drawTrafficGraph();

      // Total speeds in header
      const downFmt = formatSpeed(downMbps);
      const upFmt = formatSpeed(upMbps);
      totalDownSpeed.textContent = downFmt.main;
      totalDownDetail.textContent = downFmt.sub;
      totalUpSpeed.textContent = upFmt.main;
      totalUpDetail.textContent = upFmt.sub;

      if (data.engine_active !== undefined) {
        engineToggle.checked = data.engine_active;
      }

      if (data.vpn_active !== undefined) {
        updateVpnUI(data.vpn_state || "none", data.vpn_summary);
      }

      if (data.mode) {
        updateSpeedifyModeUI(data.mode);
      }
      if (data.overflow_mbps !== undefined && document.activeElement !== overflowInput) {
        overflowInput.value = data.overflow_mbps > 0 ? data.overflow_mbps : "";
      }

      const adapters = data.adapters || [];

      // Multi-WAN Smart Banner
      if (adapters.length <= 1) {
        const singleName = adapters.length === 1 ? adapters[0].name : "";
        multiWanBanner.innerHTML = `
          <div class="guide-banner">
            <div class="guide-header">
              <span class="guide-icon">💡</span>
              <div>
                <h4>${singleName ? `Only one connection: ${esc(singleName)}` : "No connection found"}</h4>
                <p>FasterNet needs at least two. To add your phone:</p>
                <div class="guide-steps">
                  <span class="step-item"><span class="step-num">1</span> Plug phone USB cable</span>
                  <span class="step-item"><span class="step-num">2</span> Enable <b>USB Tethering</b> in Phone Settings</span>
                  <span class="step-item"><span class="step-num">3</span> FasterNet adds it within a few seconds</span>
                </div>
              </div>
            </div>
            <button class="btn btn-secondary" id="bannerRescanBtn">🔄 Re-Scan</button>
          </div>
        `;
        const bBtn = document.getElementById("bannerRescanBtn");
        if (bBtn) bBtn.addEventListener("click", () => fetchNics());
      } else {
        const on = Boolean(data.engine_active);
        multiWanBanner.innerHTML = `
          <div class="multi-wan-active-banner">
            <span class="banner-icon">${on ? "⚡" : "⏸"}</span>
            <div>
              <h4>${on ? `Sharing traffic over ${adapters.length} connections` : `${adapters.length} connections found, but FasterNet is paused`}</h4>
              <p>${on ? "Apps that open many connections can use the speed of all of them together." : "Turn on Bonding at the top to use them together."}</p>
            </div>
          </div>
        `;
      }

      const phone = adapters.find(n => n.is_tether);
      const gameTargetPill = document.getElementById("gameTargetPill");
      if (gameTargetPill) {
        gameTargetPill.textContent = phone ? `USB phone found: ${phone.name}` : "No USB phone found: games use any connection";
      }

      // Render Adapter Cards
      if (adapters.length === 0) {
        adaptersGrid.innerHTML = '<div class="card">No network adapters detected. Plug in phone or connect Wi-Fi.</div>';
        return;
      }

      adaptersGrid.innerHTML = "";
      adapters.forEach(nic => {
        const card = document.createElement("div");
        card.className = "nic-card";

        const icon = nic.is_tether ? "📱" : (nic.name.toLowerCase().includes("wi-fi") ? "📶" : "🔌");
        const badgeClass = nic.state === "up" ? "green" : "purple";
        const downFormatted = formatNicRate(nic.down_mbps);
        const upFormatted = formatNicRate(nic.up_mbps);
        const barWidth = Math.min(100, (nic.down_mbps || 0) * 3);

        const prio = (nic.priority || "always").toLowerCase();
        let prioColor = "#06b6d4";
        if (prio === "secondary") prioColor = "#eab308";
        if (prio === "backup") prioColor = "#a855f7";
        if (prio === "never") prioColor = "#ef4444";

        card.innerHTML = `
          <div class="nic-header">
            <span class="nic-title">${icon} ${esc(nic.name)}</span>
            <span class="status-pill ${badgeClass}">${esc(nic.state.toUpperCase())}</span>
          </div>
          <div class="nic-desc">${esc(nic.desc || "Network Adapter")}</div>
          <div style="display: flex; align-items: center; justify-content: space-between; margin-top: 6px; font-size: 11px;">
            <span style="color: var(--text-muted);">IP: <strong>${esc(nic.ip || "None")}</strong></span>
            <div style="display: flex; align-items: center; gap: 4px;">
              <span style="color: var(--text-muted); font-size: 10px;">Priority:</span>
              <select class="nic-priority-select" data-nic="${esc(nic.name)}" style="background: #090d16; border: 1px solid var(--border-color); border-radius: 4px; color: ${prioColor}; font-size: 11px; font-weight: 700; padding: 2px 4px; outline: none; cursor: pointer;">
                <option value="always" ${prio === "always" ? "selected" : ""}>Always</option>
                <option value="secondary" ${prio === "secondary" ? "selected" : ""}>Secondary</option>
                <option value="backup" ${prio === "backup" ? "selected" : ""}>Backup</option>
                <option value="never" ${prio === "never" ? "selected" : ""}>Never</option>
              </select>
            </div>
          </div>
          <div class="nic-stats" style="margin-top: 10px;">
            <span>Down: <strong class="nic-speed">${downFormatted}</strong></span>
            <span>Up: <strong>${upFormatted}</strong></span>
          </div>
          <div class="nic-progress-bg">
            <div class="nic-progress-fill" style="width: ${barWidth}%"></div>
          </div>
        `;

        const select = card.querySelector(".nic-priority-select");
        if (select) {
          select.addEventListener("change", async (e) => {
            const newPrio = e.target.value;
            try {
              await fetch(`${API}/speedify/priority`, {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ adapter: nic.name, priority: newPrio })
              });
              fetchNics();
            } catch (err) {
              console.error("Failed to update priority:", err);
            }
          });
        }

        adaptersGrid.appendChild(card);
      });

    } catch (e) {
      console.warn("Status error:", e);
    }
  }

  // ---------------------------------------------------------------------------
  // Turbo Downloader Tasks Rendering (/api/tasks)
  // ---------------------------------------------------------------------------
  // The buttons that make sense for a download in its present state.
  function taskButtons(t) {
    const style = "padding: 4px 8px; font-size: 11px;";
    const action = (name, label, extra = "") =>
      `<button class="btn btn-secondary task-action-btn" data-action="${name}" data-id="${esc(t.id)}" style="${style}${extra}">${label}</button>`;
    const red = " color: var(--red);";
    switch (t.status) {
      case "probing":
        return action("cancel", "Cancel", red);
      case "downloading":
        return (t.total_blocks > 0 ? action("pause", "Pause") : "") + action("cancel", "Cancel", red);
      case "paused":
      case "error":
        return (t.resumable ? action("resume", "Resume") : "") + action("remove", "Delete", red);
      case "completed":
        return `<button class="btn btn-secondary open-folder-btn" data-path="${esc(t.dest_path)}" style="${style}">📂 Open</button>` + action("remove", "Clear");
      default:
        return action("remove", "Clear");
    }
  }

  async function fetchTasks() {
    try {
      const res = await fetch(`${API}/tasks`);
      if (!res.ok) return;
      const tasks = await res.json();

      const activeTasks = tasks ? tasks.filter(t => t.status === "downloading" || t.status === "probing") : [];
      activeDlCount.textContent = activeTasks.length;
      dlSummaryText.textContent = `${tasks.length} total (${activeTasks.length} active)`;

      // If active benchmark task running, update benchmark HUD
      if (activeBenchmarkTaskId) {
        const bTask = tasks.find(t => t.id === activeBenchmarkTaskId);
        if (bTask) {
          updateBenchmarkHUD(bTask);
        }
      }

      if (!tasks || tasks.length === 0) {
        taskCardsList.innerHTML = `
          <div class="empty-placeholder">
            <span style="font-size: 36px;">📥</span>
            <p>No active downloads in queue.</p>
            <small>Paste any link above, click a 1-click test above, or copy any download link in your browser!</small>
          </div>
        `;
        return;
      }

      taskCardsList.innerHTML = "";
      tasks.forEach(t => {
        const card = document.createElement("div");
        card.className = "task-item-card";

        const mbpsRate = (t.speed_mbs || 0) * 8;
        const speedFormatted = t.status === "downloading"
          ? `${t.speed_mbs.toFixed(2)} MB/s (${mbpsRate.toFixed(1)} Mbps)`
          : t.status.toUpperCase();

        const progressVal = t.progress ? t.progress.toFixed(1) : 0;
        const etaText = t.eta_seconds > 0 ? `ETA: ${t.eta_seconds}s` : "";
        const mbDone = (t.done_bytes / (1024 * 1024)).toFixed(1);
        const mbTotal = t.total_bytes > 0 ? (t.total_bytes / (1024 * 1024)).toFixed(1) : "?";
        const blocksInfo = t.total_blocks > 0 ? `[${t.done_blocks || 0}/${t.total_blocks} blocks]` : "";

        // Per-adapter contributions
        let adapterBadges = "";
        if (t.adapter_stats) {
          for (const [name, bytes] of Object.entries(t.adapter_stats)) {
            const mb = (bytes / (1024 * 1024)).toFixed(1);
            const pct = t.total_bytes > 0 ? ((bytes / t.total_bytes) * 100).toFixed(0) : 0;
            adapterBadges += `<span class="status-pill cyan">${esc(name)}: ${mb} MB (${pct}%)</span>`;
          }
        }

        // IDM-Style Segment Block Grid (up to 32 blocks)
        let blockGridHtml = "";
        if (t.total_blocks > 0) {
          const numBlocks = Math.min(32, t.total_blocks);
          const doneRatio = t.total_blocks > 0 ? (t.done_blocks / t.total_blocks) : 0;
          const completedCount = Math.floor(doneRatio * numBlocks);

          blockGridHtml = `<div class="chunk-block-grid">`;
          for (let b = 0; b < numBlocks; b++) {
            if (b < completedCount) {
              blockGridHtml += `<div class="chunk-block done" title="Block ${b+1} Done"></div>`;
            } else if (b === completedCount && t.status === "downloading") {
              blockGridHtml += `<div class="chunk-block active-cyan" title="Active Block"></div>`;
            } else {
              blockGridHtml += `<div class="chunk-block" title="Queued"></div>`;
            }
          }
          blockGridHtml += `</div>`;
        }

        // Active dynamic worker threads
        let workerBadges = "";
        if (t.workers && t.workers.length > 0 && t.status === "downloading") {
          workerBadges = `<div class="worker-chips-row" style="display:flex; flex-wrap:wrap; gap:4px; margin-top:6px;">`;
          t.workers.forEach((w, i) => {
            const isAct = w.status === "downloading";
            const chipClass = isAct ? "green" : "purple";
            const blockText = isAct ? `B#${w.current_block}` : "idle";
            workerBadges += `<span class="status-pill ${chipClass}" style="font-size:10px; padding:2px 6px;">W${i+1} [${esc(w.adapter)}]: ${blockText} (${w.blocks_done}✓)</span>`;
          });
          workerBadges += `</div>`;
        }

        card.innerHTML = `
          <div class="task-top">
            <span class="task-name">${esc(t.filename)} <small style="color:var(--text-muted); font-size:11px;">${blocksInfo}</small></span>
            <div class="task-controls">
              ${taskButtons(t)}
            </div>
          </div>
          <div class="task-metrics">
            <span style="color: var(--cyan); font-weight: 700;">${speedFormatted}</span>
            <span>${mbDone} MB / ${mbTotal} MB (${progressVal}%)</span>
            <span>${etaText}</span>
          </div>
          ${t.error ? `<div style="color: var(--red); font-size: 12px; margin: 6px 0;">${esc(t.error)}</div>` : ""}
          <div class="nic-progress-bg">
            <div class="nic-progress-fill" style="width: ${progressVal}%;"></div>
          </div>
          ${blockGridHtml}
          <div class="task-adapters-row">
            ${adapterBadges}
          </div>
          ${workerBadges}
        `;
        taskCardsList.appendChild(card);
      });

      // Bind folder open & cancel buttons
      document.querySelectorAll(".open-folder-btn").forEach(b => {
        b.addEventListener("click", async () => {
          fetch(`${API}/open-folder`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ path: b.dataset.path })
          });
        });
      });

      document.querySelectorAll(".task-action-btn").forEach(b => {
        b.addEventListener("click", async () => {
          b.disabled = true;
          await fetch(`${API}/${b.dataset.action}?id=${encodeURIComponent(b.dataset.id)}`, { method: "POST" });
          fetchTasks();
        });
      });

    } catch (e) {
      console.warn("Fetch tasks error:", e);
    }
  }

  // ---------------------------------------------------------------------------
  // Multi-WAN Benchmark Engine
  // ---------------------------------------------------------------------------
  benchPresetBtns.forEach(btn => {
    btn.addEventListener("click", () => {
      benchPresetBtns.forEach(b => b.classList.remove("active-preset"));
      btn.classList.add("active-preset");
      benchmarkSelectedUrl = btn.dataset.benchUrl;
    });
  });

  headerBenchmarkBtn.addEventListener("click", () => {
    switchTab("benchmark");
    runBenchmark();
  });

  startBenchmarkBtn.addEventListener("click", () => runBenchmark());

  async function runBenchmark() {
    startBenchmarkBtn.disabled = true;
    benchmarkStatusText.textContent = "Connecting parallel streams...";
    benchmarkBreakdown.style.display = "none";

    try {
      const res = await fetch(`${API}/speedtest`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: benchmarkSelectedUrl })
      });
      if (res.ok) {
        const task = await res.json();
        activeBenchmarkTaskId = task.id;
        benchmarkStatusText.textContent = "Benchmarking merged throughput...";
      } else {
        benchmarkStatusText.textContent = "Benchmark start failed.";
        startBenchmarkBtn.disabled = false;
      }
    } catch (e) {
      benchmarkStatusText.textContent = "Failed to contact engine.";
      startBenchmarkBtn.disabled = false;
    }
  }

  function updateBenchmarkHUD(t) {
    const mbps = (t.speed_mbs || 0) * 8;
    benchmarkSpeedNum.textContent = mbps.toFixed(1);
    benchmarkSpeedSub.textContent = `${(t.speed_mbs || 0).toFixed(2)} MB/s`;

    // Speedo Arc: max 200 Mbps scale (arc circumference is 251.2)
    const pct = Math.min(1.0, mbps / 200.0);
    const offset = 251.2 * (1.0 - pct);
    if (speedoFillArc) speedoFillArc.style.strokeDashoffset = offset;

    if (t.status === "completed" || t.status === "error" || t.status === "cancelled") {
      activeBenchmarkTaskId = null;
      startBenchmarkBtn.disabled = false;
      benchmarkStatusText.textContent = t.status === "completed" ? "Benchmark completed!" : "Test finished.";

      // Display breakdown
      benchmarkBreakdown.style.display = "block";
      benchmarkContribBars.innerHTML = "";

      let totalBytes = t.done_bytes || 1;
      let totalContribCount = 0;
      if (t.adapter_stats) {
        for (const [name, bytes] of Object.entries(t.adapter_stats)) {
          totalContribCount++;
          const mb = (bytes / (1024 * 1024)).toFixed(1);
          const pctVal = ((bytes / totalBytes) * 100).toFixed(0);
          const row = document.createElement("div");
          row.className = "contrib-row";
          row.innerHTML = `
            <span class="contrib-name">${esc(name)}</span>
            <div class="contrib-bar-wrap">
              <div class="contrib-bar-fill" style="width: ${pctVal}%"></div>
            </div>
            <span class="contrib-val">${mb} MB (${pctVal}%)</span>
          `;
          benchmarkContribBars.appendChild(row);
        }
      }

      const boost = totalContribCount > 1 ? `Used ${totalContribCount} connections together.` : "Used one connection. Add a second one, such as a USB phone, and test again to compare.";
      benchmarkVerdict.textContent = boost;
    }
  }

  // ---------------------------------------------------------------------------
  // 1-Click Preset Downloads
  // ---------------------------------------------------------------------------
  document.querySelectorAll(".preset-pill").forEach(pill => {
    pill.addEventListener("click", () => {
      const url = pill.dataset.presetUrl;
      quickUrlInput.value = url;
      quickStartBtn.click();
    });
  });

  // Quick Download Start
  quickStartBtn.addEventListener("click", async () => {
    const url = quickUrlInput.value.trim();
    if (!url) return;
    quickStartBtn.disabled = true;
    try {
      const res = await fetch(`${API}/download`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: url })
      });
      if (res.ok) {
        quickUrlInput.value = "";
        fetchTasks();
        switchTab("downloader");
      } else {
        alert("Download failed: " + res.statusText);
      }
    } catch (e) {
      alert("Error contacting FasterNet engine.");
    } finally {
      quickStartBtn.disabled = false;
    }
  });

  // ---------------------------------------------------------------------------
  // App Model Link Finder & Auto-Downloader
  // ---------------------------------------------------------------------------
  const modelSearchInput = document.getElementById("modelSearchInput");
  const modelSearchBtn = document.getElementById("modelSearchBtn");
  const modelSearchResults = document.getElementById("modelSearchResults");

  async function searchModelLink() {
    const q = modelSearchInput ? modelSearchInput.value.trim() : "";
    if (!q) return;
    if (modelSearchBtn) modelSearchBtn.textContent = "Searching...";
    try {
      const res = await fetch(`${API}/model/resolve?query=${encodeURIComponent(q)}`);
      if (!res.ok) throw new Error("Search failed");
      const list = await res.json();
      renderModelSearchResults(list);
    } catch (e) {
      alert("Error finding model: " + e.message);
    } finally {
      if (modelSearchBtn) modelSearchBtn.textContent = "🔍 Find Direct Link";
    }
  }

  function renderModelSearchResults(list) {
    if (!modelSearchResults) return;
    if (!list || list.length === 0) {
      modelSearchResults.style.display = "block";
      modelSearchResults.innerHTML = `
        <div style="padding: 12px; background: rgba(239, 68, 68, 0.1); border: 1px solid rgba(239, 68, 68, 0.3); border-radius: 8px; font-size: 13px; color: #fca5a5;">
          No exact cached model match found. Tip: You can also search the filename directly on <a href="https://huggingface.co" target="_blank" style="color: var(--cyan);">huggingface.co</a> or press <code>Ctrl+Shift+I</code> in ComfyUI to grab the URL.
        </div>`;
      return;
    }

    modelSearchResults.style.display = "block";
    modelSearchResults.innerHTML = `
      <div style="font-size: 12px; font-weight: 700; color: var(--cyan); margin-bottom: 8px;">
        MATCHING DIRECT DOWNLOAD LINKS (${list.length}):
      </div>
      <div style="display: flex; flex-direction: column; gap: 8px; max-height: 240px; overflow-y: auto;">
        ${list.map(m => `
          <div style="background: rgba(15, 23, 42, 0.9); border: 1px solid var(--border-color); padding: 10px 14px; border-radius: 8px; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;">
            <div style="flex: 1; min-width: 200px;">
              <div style="font-size: 13px; font-weight: 700; color: #fff;">${esc(m.filename)}</div>
              <div style="font-size: 11px; color: var(--text-muted); margin-top: 2px; word-break: break-all;">
                Save Target: <code style="color: var(--green);">${esc(m.target_dir || m.save_path)}</code>
              </div>
            </div>
            <div style="display: flex; gap: 8px;">
              <button class="btn btn-secondary btn-copy-link" data-url="${esc(m.url)}" style="padding: 6px 12px; font-size: 12px;">📋 Copy Link</button>
              <button class="btn btn-turbo-sm btn-start-model-dl" data-url="${esc(m.url)}" data-filename="${esc(m.filename)}" data-dir="${esc(m.target_dir)}" style="padding: 6px 14px; font-size: 12px;">⚡ Turbo Download</button>
            </div>
          </div>
        `).join("")}
      </div>
    `;

    modelSearchResults.querySelectorAll(".btn-copy-link").forEach(b => {
      b.addEventListener("click", () => {
        navigator.clipboard.writeText(b.dataset.url).then(() => {
          b.textContent = "✓ Copied!";
          setTimeout(() => { b.textContent = "📋 Copy Link"; }, 1500);
        });
      });
    });

    modelSearchResults.querySelectorAll(".btn-start-model-dl").forEach(b => {
      b.addEventListener("click", async () => {
        b.textContent = "Starting...";
        try {
          const res = await fetch(`${API}/download`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              url: b.dataset.url,
              filename: b.dataset.filename,
              dir: b.dataset.dir
            })
          });
          if (res.ok) {
            b.textContent = "✓ Added!";
            fetchTasks();
          } else {
            alert("Failed to start download");
          }
        } catch (e) {
          alert("Error: " + e.message);
        } finally {
          setTimeout(() => { b.textContent = "⚡ Turbo Download"; }, 1500);
        }
      });
    });
  }

  if (modelSearchBtn) {
    modelSearchBtn.addEventListener("click", searchModelLink);
  }
  if (modelSearchInput) {
    modelSearchInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") searchModelLink();
    });
  }

  // ---------------------------------------------------------------------------
  // Floating Clipboard Link Sniffer
  // ---------------------------------------------------------------------------
  const FILE_EXT_REGEX = /\.(zip|exe|iso|bin|mp4|mkv|tar|gz|dmg|msi|7z|rar|deb|rpm|apk|safetensors|pt|pth|ckpt|gguf|onnx)(\?.*)?$/i;

  async function checkClipboard() {
    if (!clipboardToggle || !clipboardToggle.checked) return;
    try {
      if (!navigator.clipboard || !navigator.clipboard.readText) return;
      const text = await navigator.clipboard.readText();
      if (!text || text === lastDetectedClipboardUrl) return;

      const trimmed = text.trim();
      if ((trimmed.startsWith("http://") || trimmed.startsWith("https://")) && FILE_EXT_REGEX.test(trimmed)) {
        lastDetectedClipboardUrl = trimmed;
        toastUrlPreview.textContent = trimmed;
        clipboardToast.style.display = "block";
      }
    } catch (e) {
      // Clipboard access denied or inactive
    }
  }

  window.addEventListener("focus", checkClipboard);
  setInterval(checkClipboard, 3000);

  if (toastCloseBtn) {
    toastCloseBtn.addEventListener("click", () => {
      clipboardToast.style.display = "none";
    });
  }

  if (toastStartBtn) {
    toastStartBtn.addEventListener("click", () => {
      if (lastDetectedClipboardUrl) {
        quickUrlInput.value = lastDetectedClipboardUrl;
        clipboardToast.style.display = "none";
        quickStartBtn.click();
      }
    });
  }

  // Open Extension Folder
  if (openExtFolderBtn) {
    openExtFolderBtn.addEventListener("click", () => {
      fetch(`${API}/open-folder`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: "extension" })
      });
    });
  }

  // ---------------------------------------------------------------------------
  // Engine & VPN Toggles
  // ---------------------------------------------------------------------------
  engineToggle.addEventListener("change", async () => {
    try {
      await fetch(`${API}/engine/toggle`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enable: engineToggle.checked })
      });
    } catch (e) {}
  });

  vpnToggle.addEventListener("change", async () => {
    try {
      const res = await fetch(`${API}/vpn/toggle`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enable: vpnToggle.checked })
      });
      if (!res.ok) alert("The proxy could not be switched: " + (await res.text()));
    } catch (e) {}
    fetchNics(); // shows what really happened
  });

  // The proxy's real state, judged by its connections. The switch alone proves nothing.
  const vpnStates = {
    none: ["NOT SET UP", "", "No proxy is set up", "Your traffic goes out directly over your own connections."],
    off: ["OFF", "", "The proxy is off", "Your traffic goes out directly over your own connections."],
    waiting: ["ON, NOT USED YET", "purple", "The proxy is on", "No connection has gone through it yet, so FasterNet can't tell whether it works."],
    working: ["WORKING", "green", "The proxy is working", "Connections are going through it."],
    failing: ["NOT CONNECTING", "purple", "The proxy isn't connecting", "Your latest connections through it failed. Check that it is running and that its address is right."]
  };

  function updateVpnUI(state, summary) {
    const [badge, color, title, text] = vpnStates[state] || vpnStates.none;
    vpnToggle.checked = state !== "none" && state !== "off";
    vpnToggle.disabled = !vpnStates[state] || state === "none";
    vpnToggle.closest(".control-box").title = state === "none" ? "No proxy is set up. See Proxy & Games." : title;
    vpnStatusBadge.textContent = badge;
    vpnStatusBadge.className = `status-pill ${color}`;
    document.getElementById("vpnStateTitle").textContent = title;
    document.getElementById("vpnStateText").textContent = summary && state !== "off" ? `${text} ${summary}` : text;
  }

  // Re-scan NICs & Deconflict
  refreshNicsBtn.addEventListener("click", () => fetchNics());
  deconflictBtn.addEventListener("click", async () => {
    deconflictBtn.textContent = "De-conflicting...";
    try {
      const res = await fetch(`${API}/engine/deconflict`, { method: "POST" });
      const data = await res.json();
      alert(data.message || "All tether adapters successfully isolated!");
    } catch {
      alert("Completed tether isolation check.");
    } finally {
      deconflictBtn.textContent = "Resolve Phone Conflicts";
      fetchNics();
    }
  });

  // ---------------------------------------------------------------------------
  // Mobile Hotspot Controller
  // ---------------------------------------------------------------------------
  let currentHotspotState = null;

  async function fetchHotspotStatus(force = false) {
    try {
      const res = await fetch(`${API}/hotspot/status${force ? "?force=true" : ""}`);
      if (!res.ok) return;
      const data = await res.json();
      currentHotspotState = data;
      updateHotspotUI(data);
    } catch (e) {
      console.warn("hotspot status poll error:", e);
    }
  }

  function updateHotspotUI(data) {
    if (!data || !data.supported) {
      if (hotspotBadge) hotspotBadge.textContent = "N/A";
      if (bondingHotspotStatusPill) bondingHotspotStatusPill.textContent = "UNAVAILABLE";
      if (bondingHotspotToggleBtn) bondingHotspotToggleBtn.disabled = true;
      if (headerHotspotToggle) headerHotspotToggle.disabled = true;
      return;
    }

    const isOn = data.is_on;

    // Header Toggle
    if (headerHotspotToggle) {
      headerHotspotToggle.checked = isOn;
    }

    // Windows may be sharing another connection than FasterNet's
    const source = data.profile_name || "";
    const combined = source.toLowerCase() === "faster-net";
    const sourceText = !source ? "-" : (combined ? "FasterNet (all connections)" : `${source} only`);
    for (const id of ["bondingHotspotSource", "hotspotSource"]) {
      const el = document.getElementById(id);
      if (el) el.textContent = isOn ? sourceText : "-";
    }

    // Sidebar Badge
    if (hotspotBadge) {
      hotspotBadge.textContent = isOn ? `${data.client_count || 0} LINKED` : "OFF";
      hotspotBadge.style.background = isOn ? "var(--green)" : "";
      hotspotBadge.style.color = isOn ? "#000" : "";
    }

    // Bonding Tab Card
    if (bondingHotspotStatusPill) {
      bondingHotspotStatusPill.textContent = isOn ? "🟢 BROADCASTING" : "OFF";
      bondingHotspotStatusPill.className = isOn ? "status-pill green" : "status-pill";
    }
    if (bondingHotspotToggleBtn) {
      bondingHotspotToggleBtn.textContent = isOn ? "🛑 Stop Sharing" : "⚡ Share Merged Net";
      bondingHotspotToggleBtn.className = isOn ? "btn btn-secondary" : "btn btn-turbo-sm";
    }
    if (bondingHotspotDetails) {
      bondingHotspotDetails.style.display = isOn ? "block" : "none";
    }
    if (bondingHotspotSSID) {
      bondingHotspotSSID.textContent = data.ssid || "FasterNet Hotspot";
    }
    if (bondingHotspotPassword) {
      bondingHotspotPassword.textContent = data.passphrase || "(Open)";
    }
    if (bondingHotspotClients) {
      bondingHotspotClients.textContent = `${data.client_count || 0} / ${data.max_clients || 8} devices`;
    }

    // Hotspot Main Tab
    if (hotspotMainStatusBadge) {
      hotspotMainStatusBadge.textContent = !isOn ? "OFF" : (combined ? "🟢 ON, COMBINED" : "ON, NOT COMBINED");
      hotspotMainStatusBadge.className = isOn ? "status-pill green" : "status-pill";
    }
    if (hotspotMainToggleBtn) {
      hotspotMainToggleBtn.textContent = isOn ? "🛑 Turn Hotspot OFF" : "⚡ Turn Hotspot ON";
      hotspotMainToggleBtn.className = isOn ? "btn btn-secondary" : "btn btn-turbo-sm";
    }
    if (hotspotConnectedCount) {
      hotspotConnectedCount.textContent = `${data.client_count || 0} / ${data.max_clients || 8} Active`;
    }
    if (hotspotBandText) {
      hotspotBandText.textContent = `${data.band || "Auto"} (${data.profile_name || "faster-net"})`;
    }

    // Sync input fields if user hasn't modified them
    if (hotspotSsidInput && !hotspotSsidInput.matches(":focus") && data.ssid) {
      hotspotSsidInput.value = data.ssid;
    }
    if (hotspotPassInput && !hotspotPassInput.matches(":focus") && data.passphrase) {
      hotspotPassInput.value = data.passphrase;
    }
  }

  async function toggleHotspot(enable) {
    try {
      const body = enable !== undefined ? JSON.stringify({ enable }) : "{}";
      const res = await fetch(`${API}/hotspot/toggle`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body
      });
      const data = await res.json();
      if (data && data.success) {
        currentHotspotState = data;
        updateHotspotUI(data);
      } else if (data && data.error) {
        alert("Mobile Hotspot error: " + data.error);
      }
    } catch (e) {
      alert("Failed to toggle Mobile Hotspot: " + e.message);
    } finally {
      fetchHotspotStatus(true);
    }
  }

  async function saveHotspotConfig() {
    const ssid = hotspotSsidInput ? hotspotSsidInput.value.trim() : "";
    const password = hotspotPassInput ? hotspotPassInput.value.trim() : "";
    if (!ssid) {
      alert("Please provide a valid Hotspot Network Name (SSID).");
      return;
    }
    if (password.length < 8) {
      alert("Hotspot password must be at least 8 characters.");
      return;
    }
    if (hotspotSaveConfigBtn) hotspotSaveConfigBtn.textContent = "Saving...";
    try {
      const res = await fetch(`${API}/hotspot/configure`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ssid, password })
      });
      const data = await res.json();
      if (data && data.success) {
        alert("Hotspot credentials updated successfully!");
        currentHotspotState = data;
        updateHotspotUI(data);
      } else {
        alert("Failed to update credentials: " + (data.error || "Unknown error"));
      }
    } catch (e) {
      alert("Error saving hotspot credentials: " + e.message);
    } finally {
      if (hotspotSaveConfigBtn) hotspotSaveConfigBtn.textContent = "💾 Save & Apply Hotspot Credentials";
      fetchHotspotStatus(true);
    }
  }

  // Hotspot Event Listeners
  if (headerHotspotToggle) {
    headerHotspotToggle.addEventListener("change", () => toggleHotspot(headerHotspotToggle.checked));
  }
  if (bondingHotspotToggleBtn) {
    bondingHotspotToggleBtn.addEventListener("click", () => {
      const currentlyOn = currentHotspotState && currentHotspotState.is_on;
      toggleHotspot(!currentlyOn);
    });
  }
  if (hotspotMainToggleBtn) {
    hotspotMainToggleBtn.addEventListener("click", () => {
      const currentlyOn = currentHotspotState && currentHotspotState.is_on;
      toggleHotspot(!currentlyOn);
    });
  }
  if (hotspotSaveConfigBtn) {
    hotspotSaveConfigBtn.addEventListener("click", saveHotspotConfig);
  }

  // Copy Buttons
  function copyTextToClipboard(text, btn) {
    navigator.clipboard.writeText(text).then(() => {
      const orig = btn.textContent;
      btn.textContent = "✓";
      setTimeout(() => { btn.textContent = orig; }, 1500);
    }).catch(() => {});
  }

  if (copyBondingSsidBtn) {
    copyBondingSsidBtn.addEventListener("click", () => {
      if (bondingHotspotSSID) copyTextToClipboard(bondingHotspotSSID.textContent, copyBondingSsidBtn);
    });
  }
  if (copyBondingPassBtn) {
    copyBondingPassBtn.addEventListener("click", () => {
      if (bondingHotspotPassword) copyTextToClipboard(bondingHotspotPassword.textContent, copyBondingPassBtn);
    });
  }

  // Balancing mode, priorities and overflow
  const activeModeBadge = document.getElementById("activeModeBadge");
  const modeButtonGroup = document.getElementById("modeButtonGroup");
  const overflowInput = document.getElementById("overflowInput");
  const saveOverflowBtn = document.getElementById("saveOverflowBtn");
  const bypassManageBtn = document.getElementById("bypassManageBtn");
  const bypassSection = document.getElementById("bypassSection");
  const bypassInput = document.getElementById("bypassInput");
  const addBypassBtn = document.getElementById("addBypassBtn");
  const bypassTagsList = document.getElementById("bypassTagsList");
  const bypassCountText = document.getElementById("bypassCountText");

  function updateSpeedifyModeUI(mode) {
    if (!mode) return;
    const m = mode.toLowerCase();
    if (activeModeBadge) {
      activeModeBadge.textContent = `${m.toUpperCase()} MODE`;
      activeModeBadge.className = `status-pill ${m === "aggregate" || m === "speed" ? "cyan" : (m === "streaming" ? "green" : "purple")}`;
    }
    if (modeButtonGroup) {
      const btns = modeButtonGroup.querySelectorAll(".mode-btn");
      btns.forEach(b => {
        if (b.getAttribute("data-mode") === m) {
          b.className = "btn btn-primary mode-btn";
        } else {
          b.className = "btn btn-secondary mode-btn";
        }
      });
    }
  }

  if (modeButtonGroup) {
    modeButtonGroup.addEventListener("click", async (e) => {
      const btn = e.target.closest(".mode-btn");
      if (!btn) return;
      const mode = btn.getAttribute("data-mode");
      if (!mode) return;
      try {
        await fetch(`${API}/speedify/mode`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ mode })
        });
        updateSpeedifyModeUI(mode);
        fetchNics();
      } catch (err) {
        console.error("Failed to switch mode:", err);
      }
    });
  }

  if (saveOverflowBtn && overflowInput) {
    saveOverflowBtn.addEventListener("click", async () => {
      const val = parseFloat(overflowInput.value) || 0;
      saveOverflowBtn.textContent = "...";
      try {
        await fetch(`${API}/speedify/overflow`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ overflow_mbps: val })
        });
        saveOverflowBtn.textContent = "Saved ✓";
        setTimeout(() => { saveOverflowBtn.textContent = "Set"; }, 1500);
      } catch (err) {
        alert("Failed to save overflow threshold: " + err.message);
        saveOverflowBtn.textContent = "Set";
      }
    });
  }

  if (bypassManageBtn && bypassSection) {
    bypassManageBtn.addEventListener("click", () => {
      const isHidden = bypassSection.style.display === "none";
      bypassSection.style.display = isHidden ? "block" : "none";
      if (isHidden) fetchBypassRules();
    });
  }

  async function fetchBypassRules() {
    try {
      const res = await fetch(`${API}/speedify/settings`);
      if (!res.ok) return;
      const cfg = await res.json();
      renderBypassTags(cfg);
    } catch (err) {
      console.warn("Error fetching bypass settings:", err);
    }
  }

  function renderBypassTags(cfg) {
    if (!bypassTagsList) return;
    bypassTagsList.innerHTML = "";
    const domains = (cfg && cfg.bypass_domains && cfg.bypass_domains.length > 0) ? cfg.bypass_domains : [
      "netflix.com", "nflxvideo.net", "disneyplus.com", "bamgrid.com", 
      "primevideo.com", "hotstar.com", "hulu.com", "max.com"
    ];
    const ips = (cfg && cfg.bypass_ips) || [];
    const ports = (cfg && cfg.bypass_ports) || [];

    const totalCount = domains.length + ips.length + ports.length;
    if (bypassCountText) bypassCountText.textContent = `${totalCount} Rules`;

    domains.forEach(d => {
      const tag = document.createElement("span");
      tag.className = "stat-tag cyan";
      tag.style.cssText = "display: inline-flex; align-items: center; gap: 4px; font-size: 11px; padding: 3px 8px;";
      tag.innerHTML = `<span>${esc(d)}</span> <button style="background:none; border:none; color:inherit; cursor:pointer; font-size:12px;" data-del="${esc(d)}">&times;</button>`;
      tag.querySelector("button").addEventListener("click", () => deleteBypassRule(d));
      bypassTagsList.appendChild(tag);
    });

    ips.forEach(ip => {
      const tag = document.createElement("span");
      tag.className = "stat-tag purple";
      tag.style.cssText = "display: inline-flex; align-items: center; gap: 4px; font-size: 11px; padding: 3px 8px;";
      tag.innerHTML = `<span>${esc(ip)}</span> <button style="background:none; border:none; color:inherit; cursor:pointer; font-size:12px;" data-del="${esc(ip)}">&times;</button>`;
      tag.querySelector("button").addEventListener("click", () => deleteBypassRule(ip));
      bypassTagsList.appendChild(tag);
    });
  }

  async function deleteBypassRule(target) {
    try {
      await fetch(`${API}/speedify/bypass`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action: "remove", target })
      });
      fetchBypassRules();
    } catch (err) {
      console.error("Failed to delete bypass rule:", err);
    }
  }

  if (addBypassBtn && bypassInput) {
    addBypassBtn.addEventListener("click", async () => {
      const target = bypassInput.value.trim();
      if (!target) return;
      try {
        await fetch(`${API}/speedify/bypass`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ action: "add", target })
        });
        bypassInput.value = "";
        fetchBypassRules();
      } catch (err) {
        alert("Failed to add bypass rule: " + err.message);
      }
    });
  }

  // Initial Poll & Interval
  fetchNics();
  fetchTasks();
  fetchHotspotStatus(true);
  setInterval(() => {
    fetchNics();
    fetchTasks();
  }, 1000);
  setInterval(() => {
    fetchHotspotStatus();
  }, 3000);
});
