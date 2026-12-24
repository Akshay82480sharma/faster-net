package downloader

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestModelSearchFindsComfyUI(t *testing.T) {
	home := t.TempDir()
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, home)
	}
	t.Setenv("LOCALAPPDATA", "")
	search := func(q string) (found []modelMatch) {
		w := httptest.NewRecorder()
		(&Server{}).handleModelResolve(w, httptest.NewRequest("GET", "/api/model/resolve?query="+q, nil))
		if err := json.NewDecoder(w.Body).Decode(&found); err != nil {
			t.Fatal(err)
		}
		return found
	}
	if got := search("clip"); len(got) != 0 {
		t.Fatalf("found %v without ComfyUI", got)
	}
	comfy := filepath.Join(home, "Documents", "ComfyUI")
	list := filepath.Join(comfy, "custom_nodes", "ComfyUI-Manager")
	for _, dir := range []string{list, filepath.Join(comfy, "models")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(list, "model-list.json"), []byte(`{"models":[
		{"name":"CLIP large","filename":"big.safetensors","url":"https://example.com/big","save_path":"clip"},
		{"name":"Other","filename":"other.safetensors","url":"https://example.com/other","save_path":"vae"}]}`), 0o644)
	got := search("CLIP")
	if len(got) != 1 || got[0].Filename != "big.safetensors" || got[0].TargetDir != filepath.Join(comfy, "models", "clip") {
		t.Fatalf("got %+v", got)
	}
	if _, err := NewManager(t.TempDir(), nil).allowedDir(got[0].TargetDir, modelsDir()); err != nil {
		t.Fatal("the model can't be saved where the search says:", err)
	}
}
