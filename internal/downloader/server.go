package downloader

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"faster-net/internal/engine"
	"faster-net/internal/gametunnel"
	"faster-net/internal/hotspot"
	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/platform"
	"faster-net/internal/state"
	"faster-net/internal/ui"
)

type nicSample struct {
	lastIn   uint64
	lastOut  uint64
	lastTime time.Time
	downMbps float64
	upMbps   float64
	primed   bool
}

type speedSampler struct {
	mu      sync.RWMutex
	samples map[string]*nicSample
}

// Server provides the local HTTP API and Web Dashboard for FasterNet v3.0.
type Server struct {
	mgr            *Manager
	listener       net.Listener
	bridge         *BridgeServer
	mu             sync.Mutex
	clients        map[chan []byte]struct{}
	statusProvider func() map[string]interface{}
	vpnToggler     func(bool) error
	engineToggler  func(bool) error
	elevate        func() error // asks for administrator rights, nil if there is nothing to ask for
	http           *http.Server
	requests       atomic.Int64
	sampler        *speedSampler
}

// StartServer starts the local web dashboard and API server on addr (default 127.0.0.1:42424).
func StartServer(addr string, mgr *Manager) (*Server, error) {
	if addr == "" {
		addr = "127.0.0.1:42424"
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("failed to bind downloader API on %s: %w", addr, err)
	}

	s := &Server{
		mgr:      mgr,
		listener: ln,
		bridge:   StartBridgeServer(mgr),
		clients:  make(map[chan []byte]struct{}),
		sampler:  &speedSampler{samples: make(map[string]*nicSample)},
	}
	s.startBandwidthSampler()

	// Register progress broadcaster
	mgr.SetOnProgress(func(t *Task) {
		s.broadcast(t)
	})

	mux := http.NewServeMux()

	// API endpoints: method, and whether browser extensions may use it (see guard.go)
	mux.HandleFunc("/api/ping", guard(http.MethodGet, true, s.handlePing))
	mux.HandleFunc("/api/status", guard(http.MethodGet, false, s.handleStatus))
	mux.HandleFunc("/api/download", guard(http.MethodPost, true, s.handleDownload))
	mux.HandleFunc("/api/tasks", guard(http.MethodGet, true, s.handleTasks))
	mux.HandleFunc("/api/cancel", guard(http.MethodPost, false, taskAction("cancelled", mgr.CancelTask)))
	mux.HandleFunc("/api/pause", guard(http.MethodPost, false, taskAction("paused", mgr.Pause)))
	mux.HandleFunc("/api/resume", guard(http.MethodPost, false, taskAction("resumed", mgr.Resume)))
	mux.HandleFunc("/api/remove", guard(http.MethodPost, false, taskAction("removed", mgr.Remove)))
	mux.HandleFunc("/api/events", guard(http.MethodGet, false, s.handleEvents))
	mux.HandleFunc("/api/open-folder", guard(http.MethodPost, false, s.handleOpenFolder))
	mux.HandleFunc("/api/engine/deconflict", guard(http.MethodPost, false, s.handleDeconflict))
	mux.HandleFunc("/api/games/tunnel", guard(http.MethodPost, false, s.handleGameTunnel))
	mux.HandleFunc("/api/engine/elevate", guard(http.MethodPost, false, s.handleElevate))
	mux.HandleFunc("/api/engine/toggle", guard(http.MethodPost, false, s.handleEngineToggle))
	mux.HandleFunc("/api/vpn/toggle", guard(http.MethodPost, false, s.handleVpnToggle))
	mux.HandleFunc("/api/speedtest", guard(http.MethodPost, false, s.handleSpeedtest))
	mux.HandleFunc("/api/hotspot/status", guard(http.MethodGet, false, s.handleHotspotStatus))
	mux.HandleFunc("/api/hotspot/toggle", guard(http.MethodPost, false, s.handleHotspotToggle))
	mux.HandleFunc("/api/hotspot/configure", guard(http.MethodPost, false, s.handleHotspotConfigure))
	mux.HandleFunc("/api/model/resolve", guard(http.MethodGet, false, s.handleModelResolve))

	// Speedify Feature Endpoints (Priorities, Overflow, Modes, Streaming Bypass)
	mux.HandleFunc("/api/speedify/settings", guard(http.MethodGet, false, s.handleSpeedifySettings))
	mux.HandleFunc("/api/speedify/priority", guard(http.MethodPost, false, s.handleSpeedifyPriority))
	mux.HandleFunc("/api/speedify/overflow", guard(http.MethodPost, false, s.handleSpeedifyOverflow))
	mux.HandleFunc("/api/speedify/mode", guard(http.MethodPost, false, s.handleSpeedifyMode))
	mux.HandleFunc("/api/speedify/bypass", guard(http.MethodPost, false, s.handleSpeedifyBypass))

	// Serve FasterNet Web Desktop Dashboard
	mux.Handle("/", ui.Handler())

	s.http = &http.Server{Handler: secure(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		mux.ServeHTTP(w, r)
	}))}
	go func() {
		logx.Printf("⚡ [FasterNet Unified App] Desktop Dashboard ready at http://%s\n", addr)
		if err := s.http.Serve(ln); err != nil && err != http.ErrServerClosed {
			logx.Printf("dashboard server error: %v\n", err)
		}
	}()

	return s, nil
}

// SetStatusProvider provides live engine statistics to the web UI.
func (s *Server) SetStatusProvider(p func() map[string]interface{}) {
	s.statusProvider = p
}

// SetTogglers sets hooks to toggle engine and VPN from the UI.
func (s *Server) SetTogglers(engineToggle, vpnToggle func(bool) error) {
	s.engineToggler = engineToggle
	s.vpnToggler = vpnToggle
}

// Close terminates the server.
func (s *Server) Close() error {
	if s.bridge != nil {
		_ = s.bridge.Close()
	}
	return s.http.Close() // open connections too, so the browser goes to whoever serves the port next
}

func (s *Server) startBandwidthSampler() {
	ticker := time.NewTicker(1 * time.Second)
	go func() {
		for range ticker.C {
			if s.mgr == nil || s.mgr.nicProvider == nil {
				continue
			}
			activeNics := s.mgr.nicProvider()
			now := time.Now()

			s.sampler.mu.Lock()
			for _, n := range activeNics {
				idx := n.Index
				if idx <= 0 {
					if ifc, err := net.InterfaceByName(n.Name); err == nil {
						idx = ifc.Index
					}
				}
				if idx <= 0 {
					continue
				}

				in, out, ok := nics.Octets(idx)
				if !ok {
					continue
				}

				samp, exists := s.sampler.samples[n.Name]
				if !exists {
					s.sampler.samples[n.Name] = &nicSample{
						lastIn:   in,
						lastOut:  out,
						lastTime: now,
						primed:   true,
					}
					continue
				}

				dt := now.Sub(samp.lastTime).Seconds()
				if samp.primed && dt > 0.1 {
					if in >= samp.lastIn {
						samp.downMbps = float64(in-samp.lastIn) * 8 / (1e6 * dt)
					}
					if out >= samp.lastOut {
						samp.upMbps = float64(out-samp.lastOut) * 8 / (1e6 * dt)
					}
				}
				samp.lastIn = in
				samp.lastOut = out
				samp.lastTime = now
				samp.primed = true
			}
			s.sampler.mu.Unlock()
		}
	}()
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"version": "3.1.0",
		"service": "FasterNet Unified App",
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	engineActive := false
	vpnActive := false
	vpnSummary, vpnState := "", ""

	if s.statusProvider != nil {
		data := s.statusProvider()
		if ea, ok := data["engine_active"].(bool); ok {
			engineActive = ea
		}
		if va, ok := data["vpn_active"].(bool); ok {
			vpnActive = va
		}
		if vs, ok := data["vpn_summary"].(string); ok {
			vpnSummary = vs
		}
		if vs, ok := data["vpn_state"].(string); ok {
			vpnState = vs
		}
	} else {
		st, on := state.Read(state.DefaultDir())
		if on {
			engineActive = true
			vpnActive = st.VPNActive
			vpnSummary = st.VPN
			vpnState = st.VPNState
		}
	}

	var activeNics []nics.Nic
	if s.mgr != nil && s.mgr.nicProvider != nil {
		activeNics = s.mgr.nicProvider()
	}

	spCfg, _ := state.LoadSpeedifyConfig(state.DefaultDir())
	prefs, _ := state.LoadTrayPreferences(state.DefaultDir())
	// Only the engine knows whether a connection reaches the internet, and only while merging.
	checked, gameTunnel := map[string]engine.SlotStats{}, ""
	if st, on := state.Read(state.DefaultDir()); on && engineActive {
		gameTunnel = st.GameTunnel
		for _, n := range st.NICs {
			checked[n.Name] = n
		}
	}

	s.sampler.mu.RLock()
	var totalDown, totalUp float64
	var adaptersList []map[string]interface{}

	for _, n := range activeNics {
		ipStr := ""
		if n.IP != nil {
			ipStr = n.IP.String()
		}

		downMbps := 0.0
		upMbps := 0.0

		if samp, ok := s.sampler.samples[n.Name]; ok {
			downMbps = samp.downMbps
			upMbps = samp.upMbps
		}

		totalDown += downMbps
		totalUp += upMbps

		prio := "always"
		if spCfg != nil && spCfg.Priorities != nil {
			if p, ok := spCfg.Priorities[n.Name]; ok && p != "" {
				prio = p
			}
		}

		adaptersList = append(adaptersList, map[string]interface{}{
			"name":      n.Name,
			"desc":      n.Desc,
			"ip":        ipStr,
			"is_tether": nics.IsPhoneTether(n.Name, n.Desc),
			"label":     prefs.Aliases[n.Name],
			"phone":     n.Phone,
			"state":     internetState(checked, n.Name), // "" if nobody checked
			"down_mbps": downMbps,
			"up_mbps":   upMbps,
			"weight":    n.Weight,
			"priority":  prio,
		})
	}
	s.sampler.mu.RUnlock()

	mode := state.DefaultMode
	overflowMbps := 0.0
	if spCfg != nil {
		if spCfg.Mode != "" {
			mode = spCfg.Mode
		}
		overflowMbps = spCfg.OverflowMbps
	}

	_, tunnelSet := os.Stat(state.GameTunnelPath(state.DefaultDir()))
	canMerge := s.engineToggler != nil || platform.InstanceRunning()
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":          "online",
		"engine_active":   engineActive,
		"can_merge":       canMerge,
		"can_ask":         !canMerge && s.elevator() != nil,
		"total_down_mbps": totalDown,
		"total_up_mbps":   totalUp,
		"vpn_active":      vpnActive,
		"vpn_summary":     vpnSummary,
		"vpn_state":       vpnState, // "" if no proxy is set up
		"mode":            mode,
		"overflow_mbps":   overflowMbps,
		"game_tunnel": map[string]any{ // state is "" unless merging is on
			"set": tunnelSet == nil, "on": spCfg != nil && spCfg.GameTunnel, "state": gameTunnel,
		},
		"adapters": adaptersList,
	})
}

// internetState sums up a connection's two address families: one that works is enough.
func internetState(checked map[string]engine.SlotStats, name string) string {
	n, ok := checked[name]
	switch {
	case !ok:
		return ""
	case n.State == "up" || n.State6 == "up":
		return "up"
	case n.State == "checking" || n.State6 == "checking":
		return "checking"
	}
	return "no internet"
}

type downloadRequest struct {
	URL      string `json:"url"`
	Filename string `json:"filename,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Cookies  string `json:"cookies,omitempty"`
	Referrer string `json:"referrer,omitempty"`
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req downloadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.URL == "" {
		http.Error(w, "missing 'url' parameter", http.StatusBadRequest)
		return
	}

	if identify(r) == callerExtension {
		req.Dir = "" // extensions always save to the download folder
	}
	dir, err := s.mgr.allowedDir(req.Dir, modelsDir())
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	task, err := s.mgr.Start(req.URL, req.Filename, dir, req.Cookies, req.Referrer)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(task)
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tasks := s.mgr.GetTasks()
	json.NewEncoder(w).Encode(tasks)
}

// taskAction does something to the download named in the query and answers {"<done>": true or false}.
func taskAction(done string, do func(id string) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(w, "missing 'id' query parameter", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]bool{done: do(id)})
	}
}

// handleOpenFolder shows a finished download, or the browser extension's folder, in Explorer.
func (s *Server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	switch {
	case req.Path == "extension":
		dir := extensionDir()
		if dir == "" {
			http.Error(w, "extension folder not found", http.StatusNotFound)
			return
		}
		exec.Command("explorer.exe", dir).Start()
	case s.mgr.isDownloadedFile(req.Path):
		exec.Command("explorer.exe", "/select,", req.Path).Start()
	default:
		http.Error(w, "not a FasterNet download", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// extensionDir finds the browser extension next to the program, or one folder up in the source tree.
func extensionDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	for _, base := range []string{filepath.Dir(exe), filepath.Dir(filepath.Dir(exe))} {
		dir := filepath.Join(base, "extensions", "fasternet-turbo")
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
	}
	return ""
}

func (s *Server) handleDeconflict(w http.ResponseWriter, r *http.Request) {
	actions, err := nics.DeconflictTethers()
	w.Header().Set("Content-Type", "application/json")
	msg := "All tether adapters checked and isolated."
	if err != nil {
		msg = err.Error()
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"actions": actions,
		"message": msg,
	})
}

// SetElevator sets how a dashboard without administrator rights asks for them. ask returns once the user
// has answered; nil means yes.
func (s *Server) SetElevator(ask func() error) {
	s.mu.Lock()
	s.elevate = ask
	s.mu.Unlock()
}

func (s *Server) elevator() func() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.elevate
}

// Requests counts what the dashboard and browsers have asked for, to tell whether a window is still open.
func (s *Server) Requests() int64 { return s.requests.Load() }

func (s *Server) handleElevate(w http.ResponseWriter, r *http.Request) {
	ask := s.elevator()
	if ask == nil {
		http.Error(w, "FasterNet already has what it needs", http.StatusConflict)
		return
	}
	if err := ask(); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleGameTunnel switches the tunnel for blocked games, or sets it up from a WireGuard file's text.
func (s *Server) handleGameTunnel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enable bool   `json:"enable"`
		Conf   string `json:"conf"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	dir := state.DefaultDir()
	if req.Conf != "" {
		if _, err := gametunnel.Parse(req.Conf); err != nil {
			http.Error(w, "this is not a usable WireGuard file: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := state.SaveGameTunnel(dir, []byte(req.Conf)); err != nil {
			http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else if _, err := gametunnel.Load(state.GameTunnelPath(dir)); err != nil && req.Enable {
		http.Error(w, "choose a WireGuard file first", http.StatusConflict)
		return
	}
	cfg, err := state.LoadSpeedifyConfig(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cfg.GameTunnel = req.Enable
	if err := state.SaveSpeedifyConfig(dir, cfg); err != nil {
		http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"success": true})
}

func (s *Server) handleEngineToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
		if s.engineToggler != nil {
			if err := s.engineToggler(req.Enable); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
		} else {
			action := "off"
			if req.Enable {
				action = "on"
			}
			state.SendMarker(state.DefaultDir(), action)
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleVpnToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
		if s.vpnToggler != nil {
			if err := s.vpnToggler(req.Enable); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
		} else {
			action := "vpn_off"
			if req.Enable {
				action = "vpn_on"
			}
			state.SendMarker(state.DefaultDir(), action)
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleSpeedtest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	targetURL := req.URL
	if targetURL == "" {
		targetURL = "https://bom1-ynm1.speedtest.network.ovh.net/files/100Mb.dat"
	}
	tmpDir := os.TempDir()
	task, err := s.mgr.start(targetURL, fmt.Sprintf("FasterNet_SpeedTest_%d.bin", time.Now().Unix()), tmpDir, "", "", true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Delete the test file once it is complete or cancelled
	go func(taskID string) {
		for {
			time.Sleep(1 * time.Second)
			t := s.mgr.GetTask(taskID)
			if t == nil {
				return
			}
			if t.Status == "completed" || t.Status == "error" || t.Status == "cancelled" {
				time.Sleep(2 * time.Second)
				if t.Status == "completed" { // only then is the file at DestPath ours
					_ = os.Remove(t.DestPath)
				}
				return
			}
		}
	}(task.ID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(task)
}

// handleEvents streams Server-Sent Events (SSE) to connected web dashboards.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 32)
	s.mu.Lock()
	s.clients[ch] = struct{}{}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		s.mu.Unlock()
		close(ch)
	}()

	notify := r.Context().Done()
	for {
		select {
		case <-notify:
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		}
	}
}

func (s *Server) broadcast(t *Task) {
	data, err := json.Marshal(t)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- data:
		default:
		}
	}
}

func (s *Server) handleHotspotStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	force := r.URL.Query().Get("force") == "true"
	st, err := hotspot.GetStatus(force)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"supported": false,
			"error":     err.Error(),
		})
		return
	}
	json.NewEncoder(w).Encode(st)
}

func (s *Server) handleHotspotToggle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Enable *bool  `json:"enable"`
		Action string `json:"action"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var st *hotspot.Status
	var err error
	if strings.EqualFold(req.Action, "bond") {
		st, err = hotspot.Bond()
	} else if req.Enable != nil {
		if *req.Enable {
			st, err = hotspot.Start()
		} else {
			st, err = hotspot.Stop()
		}
	} else {
		curr, _ := hotspot.GetStatus(true)
		if curr != nil && curr.IsOn {
			st, err = hotspot.Stop()
		} else {
			st, err = hotspot.Start()
		}
	}

	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		})
		return
	}
	json.NewEncoder(w).Encode(st)
}

func (s *Server) handleHotspotConfigure(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req hotspot.Config
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	st, err := hotspot.Configure(req.SSID, req.Password)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		})
		return
	}
	json.NewEncoder(w).Encode(st)
}

type modelMatch struct {
	Name      string `json:"name"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	SavePath  string `json:"save_path"`
	TargetDir string `json:"target_dir"`
}

// SaveDirs is where downloads may be saved besides the download folder.
func SaveDirs() []string { return []string{modelsDir()} }

// comfyDirs is where ComfyUI is usually installed; a folder need not exist.
func comfyDirs() []string {
	var dirs []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		dirs = append(dirs, filepath.Join(local, "Comfy-Desktop", "ComfyUI-Shared"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "Documents", "ComfyUI"), filepath.Join(home, "ComfyUI"))
	}
	return dirs
}

// modelsDir is ComfyUI's model folder, or the download folder if ComfyUI isn't installed.
func modelsDir() string {
	for _, dir := range comfyDirs() {
		models := filepath.Join(dir, "models")
		if fi, err := os.Stat(models); err == nil && fi.IsDir() {
			return models
		}
	}
	return DefaultDownloadDir()
}

// modelLists finds the model lists that ComfyUI Manager keeps, in its newer and older places.
func modelLists() []string {
	var lists []string
	for _, dir := range comfyDirs() {
		for _, place := range []string{
			"user/__manager/cache", "user/default/ComfyUI-Manager/cache", "custom_nodes/ComfyUI-Manager", "custom_nodes/comfyui-manager",
			".venv/Lib/site-packages/comfyui_manager",
		} {
			found, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(place), "*model-list*.json"))
			lists = append(lists, found...)
		}
	}
	return lists
}

func (s *Server) handleModelResolve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	if query == "" {
		json.NewEncoder(w).Encode([]modelMatch{})
		return
	}

	comfyBase := modelsDir()

	type modelEntry struct {
		Name     string `json:"name"`
		Filename string `json:"filename"`
		URL      string `json:"url"`
		SavePath string `json:"save_path"`
	}

	var results []modelMatch
	seen := make(map[string]bool)

search:
	for _, f := range modelLists() {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var ml struct {
			Models []modelEntry `json:"models"`
		}
		if json.Unmarshal(data, &ml) != nil {
			continue
		}
		for _, m := range ml.Models {
			if m.URL == "" || seen[m.URL] || !strings.Contains(strings.ToLower(m.Filename+"\n"+m.Name), query) {
				continue
			}
			seen[m.URL] = true
			results = append(results, modelMatch{Name: m.Name, Filename: m.Filename, URL: m.URL, SavePath: m.SavePath,
				TargetDir: filepath.Join(comfyBase, filepath.FromSlash(m.SavePath))})
			if len(results) >= 20 {
				break search
			}
		}
	}

	json.NewEncoder(w).Encode(results)
}

func (s *Server) handleSpeedifySettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := state.LoadSpeedifyConfig(state.DefaultDir())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(cfg)
}

func (s *Server) handleSpeedifyPriority(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Adapter  string `json:"adapter"`
		Priority string `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	prio, ok := engine.ParsePriority(req.Priority)
	if !ok {
		http.Error(w, "invalid priority: choose always, secondary, backup, or never", http.StatusBadRequest)
		return
	}
	cfg, _ := state.LoadSpeedifyConfig(state.DefaultDir())
	if cfg == nil {
		cfg = &state.SpeedifyConfig{Priorities: make(map[string]string)}
	}
	cfg.Priorities[req.Adapter] = prio.String()
	if err := state.SaveSpeedifyConfig(state.DefaultDir(), cfg); err != nil {
		http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":  true,
		"adapter":  req.Adapter,
		"priority": prio.String(),
	})
}

func (s *Server) handleSpeedifyOverflow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		OverflowMbps float64 `json:"overflow_mbps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg, _ := state.LoadSpeedifyConfig(state.DefaultDir())
	if cfg == nil {
		cfg = &state.SpeedifyConfig{Priorities: make(map[string]string)}
	}
	if req.OverflowMbps < 0 {
		http.Error(w, "the speed can't be negative", http.StatusBadRequest)
		return
	}
	cfg.OverflowMbps = req.OverflowMbps
	if err := state.SaveSpeedifyConfig(state.DefaultDir(), cfg); err != nil {
		http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":       true,
		"overflow_mbps": req.OverflowMbps,
	})
}

func (s *Server) handleSpeedifyMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m, ok := engine.ParseMode(req.Mode)
	if !ok {
		http.Error(w, "invalid mode: choose speed, aggregate, streaming, or redundant", http.StatusBadRequest)
		return
	}
	cfg, _ := state.LoadSpeedifyConfig(state.DefaultDir())
	if cfg == nil {
		cfg = &state.SpeedifyConfig{Priorities: make(map[string]string)}
	}
	cfg.Mode = m.String()
	if err := state.SaveSpeedifyConfig(state.DefaultDir(), cfg); err != nil {
		http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"mode":    m.String(),
	})
}

func (s *Server) handleSpeedifyBypass(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action string `json:"action"` // "add" or "remove"
		Target string `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg, _ := state.LoadSpeedifyConfig(state.DefaultDir())
	if cfg == nil {
		cfg = &state.SpeedifyConfig{Priorities: make(map[string]string)}
	}
	switch strings.ToLower(req.Action) {
	case "add":
		if err := cfg.AddBypass(req.Target); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "remove":
		cfg.RemoveBypass(req.Target)
	default:
		http.Error(w, "action must be add or remove", http.StatusBadRequest)
		return
	}
	if err := state.SaveSpeedifyConfig(state.DefaultDir(), cfg); err != nil {
		http.Error(w, "not saved: "+err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
}
