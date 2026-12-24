package downloader

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"faster-net/internal/nics"
)

func TestPlexoBridgeServer(t *testing.T) {
	mgr := NewManager("", func() []nics.Nic {
		return []nics.Nic{{Name: "MockAdapter", Index: 1}}
	})

	bs := StartBridgeServer(mgr)
	if bs == nil {
		t.Skip("bridge port busy, skipping integration test")
	}
	defer bs.Close()

	addr := bs.listener.Addr().String()

	// 1. Test GET /ping
	resp, err := http.Get("http://" + addr + "/ping")
	if err != nil {
		t.Fatalf("GET /ping failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var pingData map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&pingData); err != nil {
		t.Fatalf("decode ping failed: %v", err)
	}
	if pingData["app"] != "plexo" || pingData["api"] != float64(1) {
		t.Fatalf("unexpected ping response: %v", pingData)
	}

	// 2. Test POST /add
	addPayload := BridgeAddRequest{
		URL:      "http://127.0.0.1:9999/test-file.bin",
		FileName: "test-file.bin",
		Browser: &BridgeBrowserContext{
			Cookies: []BridgeCookie{
				{Name: "session", Value: "123456"},
			},
			UserAgent: "Mozilla/5.0",
		},
		PageURL: "http://127.0.0.1:9999/",
	}
	buf, _ := json.Marshal(addPayload)
	addResp, err := http.Post("http://"+addr+"/add", "application/json", bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("POST /add failed: %v", err)
	}
	defer addResp.Body.Close()

	if addResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /add, got %d", addResp.StatusCode)
	}

	var handoff BridgeHandoffResponse
	if err := json.NewDecoder(addResp.Body).Decode(&handoff); err != nil || handoff.Token == "" {
		t.Fatalf("invalid handoff response: %v", handoff)
	}

	// 3. Test POST /confirm
	confirmPayload := BridgeConfirmRequest{Token: handoff.Token}
	cBuf, _ := json.Marshal(confirmPayload)
	confirmResp, err := http.Post("http://"+addr+"/confirm", "application/json", bytes.NewReader(cBuf))
	if err != nil {
		t.Fatalf("POST /confirm failed: %v", err)
	}
	defer confirmResp.Body.Close()

	if confirmResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /confirm, got %d", confirmResp.StatusCode)
	}

	// Small pause so background goroutine registers
	time.Sleep(50 * time.Millisecond)
}
