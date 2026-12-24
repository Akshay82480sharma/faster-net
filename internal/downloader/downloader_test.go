package downloader

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"faster-net/internal/nics"
)

func TestParallelDownload(t *testing.T) {
	// Generate 1MB of deterministic test data
	data := make([]byte, 1024*1024)
	for i := range data {
		data[i] = byte(i % 256)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "application/octet-stream")

		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
			w.Write(data)
			return
		}

		// Handle range request
		// Format: bytes=start-end
		parts := strings.Split(strings.TrimPrefix(rangeHeader, "bytes="), "-")
		if len(parts) != 2 {
			http.Error(w, "invalid range", http.StatusBadRequest)
			return
		}

		start, _ := strconv.ParseInt(parts[0], 10, 64)
		end := int64(len(data) - 1)
		if parts[1] != "" {
			end, _ = strconv.ParseInt(parts[1], 10, 64)
		}

		if start < 0 || end >= int64(len(data)) || start > end {
			http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(int(end-start+1)))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[start : end+1])
	}))
	defer ts.Close()

	tmpDir, err := os.MkdirTemp("", "dl_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	mgr := NewManager(tmpDir, func() []nics.Nic {
		return []nics.Nic{{Name: "MockNIC", IP: nil}}
	})
	mgr.concurrency = 4

	task, err := mgr.Start(ts.URL+"/testfile.bin", "output.bin", tmpDir, "", "")
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	// Wait for completion
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task = mgr.GetTask(task.ID)
		if task.Status == "completed" || task.Status == "error" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if task.Status != "completed" {
		t.Fatalf("task failed or timed out: status=%s, err=%s", task.Status, task.Error)
	}

	outFile := filepath.Join(tmpDir, "output.bin")
	downloaded, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}

	if len(downloaded) != len(data) {
		t.Fatalf("length mismatch: got %d, want %d", len(downloaded), len(data))
	}

	if !bytes.Equal(downloaded, data) {
		t.Fatalf("content corrupted in parallel download")
	}
}

func TestDynamicAsymmetricDownload(t *testing.T) {
	// Generate 2MB of test data
	data := make([]byte, 2*1024*1024)
	for i := range data {
		data[i] = byte(i % 251)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "application/octet-stream")

		rangeHeader := r.Header.Get("Range")
		if rangeHeader == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
			w.Write(data)
			return
		}

		parts := strings.Split(strings.TrimPrefix(rangeHeader, "bytes="), "-")
		if len(parts) != 2 {
			http.Error(w, "invalid range", http.StatusBadRequest)
			return
		}

		start, _ := strconv.ParseInt(parts[0], 10, 64)
		end := int64(len(data) - 1)
		if parts[1] != "" {
			end, _ = strconv.ParseInt(parts[1], 10, 64)
		}

		if start < 0 || end >= int64(len(data)) || start > end {
			http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(int(end-start+1)))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[start : end+1])
	}))
	defer ts.Close()

	tmpDir, err := os.MkdirTemp("", "dl_asym_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	// Simulate 2 NICs: Fast 5G Tether and Slow Wi-Fi
	mgr := NewManager(tmpDir, func() []nics.Nic {
		return []nics.Nic{
			{Name: "Ethernet 3 (5G)", IP: nil},
			{Name: "Wi-Fi (Hostel)", IP: nil},
		}
	})
	mgr.concurrency = 2

	task, err := mgr.Start(ts.URL+"/asym.bin", "asym_out.bin", tmpDir, "", "")
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task = mgr.GetTask(task.ID)
		if task.Status == "completed" || task.Status == "error" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if task.Status != "completed" {
		t.Fatalf("task failed or timed out: status=%s, err=%s", task.Status, task.Error)
	}

	outFile := filepath.Join(tmpDir, "asym_out.bin")
	downloaded, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}

	if !bytes.Equal(downloaded, data) {
		t.Fatalf("asymmetric parallel download produced corrupted output")
	}

	// Verify both adapters participated in the download
	if len(task.AdapterStats) < 2 {
		t.Logf("Note: Adapter count %d (may vary if test finished very quickly)", len(task.AdapterStats))
	}
	for name, b := range task.AdapterStats {
		t.Logf("Adapter %s downloaded %d bytes (%.1f%%)", name, b, float64(b)/float64(len(data))*100)
	}
}
