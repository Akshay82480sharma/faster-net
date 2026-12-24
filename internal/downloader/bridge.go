package downloader

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"faster-net/internal/logx"
)

// BridgeOffer represents a pending download handoff from the browser extension.
type BridgeOffer struct {
	URL      string
	FileName string
	Cookies  string
	PageURL  string
	AddedAt  time.Time
}

type BridgeCookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type BridgeBrowserContext struct {
	Cookies   []BridgeCookie `json:"cookies"`
	UserAgent string         `json:"userAgent"`
}

type BridgeAddRequest struct {
	URL      string                `json:"url"`
	Browser  *BridgeBrowserContext `json:"browser,omitempty"`
	PageURL  string                `json:"pageUrl,omitempty"`
	FileName string                `json:"fileName,omitempty"`
	MinBytes int64                 `json:"minBytes,omitempty"`
}

type BridgeHandoffResponse struct {
	Token string `json:"token"`
}

type BridgeConfirmRequest struct {
	Token string `json:"token"`
}

// BridgeServer listens on ports 19288-19290 for browser extensions that hand over a download in two
// steps, so that it never ends up in both the browser and FasterNet. The steps and messages are those
// of Plexo's browser bridge (see THIRD-PARTY-NOTICES.md), but /ping says that this is FasterNet: an
// extension made for Plexo looks for Plexo, and won't hand anything over.
type BridgeServer struct {
	listener net.Listener
	mgr      *Manager
	mu       sync.Mutex
	offers   map[string]*BridgeOffer
}

// StartBridgeServer binds to the bridge port and serves browser handoffs.
func StartBridgeServer(mgr *Manager) *BridgeServer {
	bridgePorts := []int{19288, 19289, 19290}
	var ln net.Listener
	var err error

	for _, p := range bridgePorts {
		ln, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			break
		}
	}
	if ln == nil {
		logx.Printf("note: Browser bridge ports (19288-19290) busy or unavailable\n")
		return nil
	}

	bs := &BridgeServer{
		listener: ln,
		mgr:      mgr,
		offers:   make(map[string]*BridgeOffer),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", guard(http.MethodGet, true, bs.handlePing))
	mux.HandleFunc("/add", guard(http.MethodPost, true, bs.handleAdd))
	mux.HandleFunc("/confirm", guard(http.MethodPost, true, bs.handleConfirm))

	go func() {
		logx.Printf("⚡ [Browser Extension Bridge] Listening on http://%s (Universal Browser Integration ready)\n", ln.Addr().String())
		_ = http.Serve(ln, secure(ln, mux))
	}()

	// Cleanup expired tokens every 30 seconds
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			bs.mu.Lock()
			now := time.Now()
			for k, v := range bs.offers {
				if now.Sub(v.AddedAt) > 60*time.Second {
					delete(bs.offers, k)
				}
			}
			bs.mu.Unlock()
		}
	}()

	return bs
}

// Close terminates the bridge listener.
func (bs *BridgeServer) Close() error {
	if bs.listener != nil {
		return bs.listener.Close()
	}
	return nil
}

func (bs *BridgeServer) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"app":     "faster-net",
		"version": "3.0.0",
		"api":     1,
	})
}

func (bs *BridgeServer) handleAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req BridgeAddRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	var cookiePairs []string
	if req.Browser != nil {
		for _, c := range req.Browser.Cookies {
			if c.Name != "" {
				cookiePairs = append(cookiePairs, fmt.Sprintf("%s=%s", c.Name, c.Value))
			}
		}
	}
	cookiesStr := strings.Join(cookiePairs, "; ")

	tokenBytes := make([]byte, 16)
	_, _ = rand.Read(tokenBytes)
	token := hex.EncodeToString(tokenBytes)

	bs.mu.Lock()
	bs.offers[token] = &BridgeOffer{
		URL:      req.URL,
		FileName: req.FileName,
		Cookies:  cookiesStr,
		PageURL:  req.PageURL,
		AddedAt:  time.Now(),
	}
	bs.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(BridgeHandoffResponse{Token: token})
}

func (bs *BridgeServer) handleConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req BridgeConfirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	bs.mu.Lock()
	offer, ok := bs.offers[req.Token]
	if ok {
		delete(bs.offers, req.Token)
	}
	bs.mu.Unlock()

	if !ok || offer == nil {
		http.Error(w, "expired or invalid token", http.StatusGone)
		return
	}

	logx.Printf("⚡ [Browser Bridge Intercept] Starting download: %s\n", offer.URL)
	_, err := bs.mgr.Start(offer.URL, offer.FileName, "", offer.Cookies, offer.PageURL)
	if err != nil {
		logx.Printf("error starting bridge download: %v\n", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("{}"))
}
