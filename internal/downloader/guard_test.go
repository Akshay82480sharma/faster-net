package downloader

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	website   = "https://some-website.example"
	extension = "chrome-extension://abcdefghijklmnopabcdefghijklmnop"
)

func startTestServer(t *testing.T) (*Server, *Manager, string) {
	t.Helper()
	m := NewManager(t.TempDir(), nil)
	s, err := StartServer("127.0.0.1:0", m)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, m, "http://" + s.listener.Addr().String()
}

func send(t *testing.T, method, u, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, u, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func waitDone(t *testing.T, m *Manager) *Task {
	t.Helper()
	for i := 0; i < 100; i++ {
		for _, task := range m.GetTasks() {
			if s := task.Status; s == "completed" || s == "error" {
				return task
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the download did not finish")
	return nil
}

func fileSite(t *testing.T, headers map[string]string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		io.WriteString(w, "content")
	}))
	t.Cleanup(ts.Close)
	return ts
}

// Every endpoint, called the ways a web page in the user's browser could call it.
func TestWebsitesAreBlocked(t *testing.T) {
	s, m, base := startTestServer(t)
	_, port, _ := strings.Cut(s.listener.Addr().String(), ":")
	endpoints := map[string]string{
		"ping": "GET", "status": "GET", "tasks": "GET", "events": "GET", "hotspot/status": "GET",
		"model/resolve": "GET", "speedify/settings": "GET", "download": "POST", "cancel": "POST",
		"open-folder": "POST", "engine/deconflict": "POST", "engine/toggle": "POST", "vpn/toggle": "POST",
		"speedtest": "POST", "hotspot/toggle": "POST", "hotspot/configure": "POST", "speedify/priority": "POST",
		"speedify/overflow": "POST", "speedify/mode": "POST", "speedify/bypass": "POST",
	}
	attacks := map[string]map[string]string{
		"another site":            {"Origin": website},
		"another site, as a form": {"Origin": website, "Content-Type": "text/plain"},
		"sandboxed page":          {"Origin": "null"},
		"image or link":           {"Sec-Fetch-Site": "cross-site"},
		"other local port":        {"Origin": "http://127.0.0.1:1"},
		"lookalike address":       {"Origin": "http://127.0.0.1.evil.example"},
		"rebound name":            {"Host": "evil.example:" + port},
		"rebound name, own site":  {"Host": "evil.example:" + port, "Origin": "http://evil.example:" + port},
	}
	for name, headers := range attacks {
		for ep, method := range endpoints {
			body := ""
			if method == "POST" {
				body = `{"url":"http://127.0.0.1:1/x","enable":true}`
			}
			for _, verb := range []string{method, "OPTIONS"} {
				resp := send(t, verb, base+"/api/"+ep, body, headers)
				if resp.StatusCode != http.StatusForbidden {
					t.Errorf("%s: %s %s got %d, want 403", name, verb, ep, resp.StatusCode)
				}
				if o := resp.Header.Get("Access-Control-Allow-Origin"); o != "" {
					t.Errorf("%s: %s %s allows origin %q", name, verb, ep, o)
				}
			}
		}
	}
	if n := len(m.GetTasks()); n != 0 {
		t.Errorf("%d downloads were started", n)
	}
	// Changing something must take a POST: a plain link or image can only GET.
	for ep, method := range endpoints {
		if method == "POST" {
			if resp := send(t, "GET", base+"/api/"+ep, "", nil); resp.StatusCode != http.StatusMethodNotAllowed {
				t.Errorf("GET %s got %d, want 405", ep, resp.StatusCode)
			}
		}
	}
	if resp := send(t, "GET", base+"/", "", nil); resp.Header.Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self';") {
		t.Error("the dashboard can be framed or run foreign scripts")
	}
}

func TestExtensionCanOnlyDownload(t *testing.T) {
	_, m, base := startTestServer(t)
	site := fileSite(t, nil)
	from := map[string]string{"Origin": extension}
	for _, ep := range []string{"engine/toggle", "vpn/toggle", "hotspot/configure", "open-folder", "speedify/mode"} {
		if resp := send(t, "POST", base+"/api/"+ep, "{}", from); resp.StatusCode != http.StatusForbidden {
			t.Errorf("extension POST %s got %d, want 403", ep, resp.StatusCode)
		}
	}
	if resp := send(t, "GET", base+"/api/hotspot/status", "", from); resp.StatusCode != http.StatusForbidden {
		t.Errorf("extension read the hotspot password: %d", resp.StatusCode)
	}
	pre := send(t, "OPTIONS", base+"/api/download", "", map[string]string{"Origin": extension, "Access-Control-Request-Private-Network": "true"})
	if pre.StatusCode != http.StatusNoContent || pre.Header.Get("Access-Control-Allow-Origin") != extension || pre.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Errorf("extension preflight: %d %v", pre.StatusCode, pre.Header)
	}
	elsewhere := t.TempDir()
	body := fmt.Sprintf(`{"url":%q,"filename":%q,"dir":%q}`, site.URL+"/f", `C:\Users\me\Downloads\file.zip`, elsewhere)
	if resp := send(t, "POST", base+"/api/download", body, from); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("extension download got %d", resp.StatusCode)
	}
	if task := waitDone(t, m); task.DestPath != filepath.Join(m.defaultDir, "file.zip") {
		t.Errorf("saved to %s (%s)", task.DestPath, task.Status)
	}
}

func TestDashboardStillWorks(t *testing.T) {
	_, m, base := startTestServer(t)
	site := fileSite(t, nil)
	from := map[string]string{"Origin": base, "Sec-Fetch-Site": "same-origin"}
	for _, ep := range []string{"ping", "status", "tasks"} {
		if resp := send(t, "GET", base+"/api/"+ep, "", map[string]string{"Sec-Fetch-Site": "same-origin"}); resp.StatusCode != http.StatusOK {
			t.Errorf("dashboard GET %s got %d", ep, resp.StatusCode)
		}
	}
	if resp := send(t, "GET", strings.Replace(base, "127.0.0.1", "localhost", 1)+"/", "", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("dashboard over localhost got %d", resp.StatusCode)
	}
	if resp := send(t, "POST", base+"/api/cancel?id=none", "", from); resp.StatusCode != http.StatusOK {
		t.Errorf("cancel got %d", resp.StatusCode)
	}
	for _, dir := range []string{t.TempDir(), m.defaultDir + "-other", filepath.Join(m.defaultDir, "..", "x")} {
		body := fmt.Sprintf(`{"url":%q,"dir":%q}`, site.URL+"/f.bin", dir)
		if resp := send(t, "POST", base+"/api/download", body, from); resp.StatusCode != http.StatusForbidden {
			t.Errorf("saving to %s got %d, want 403", dir, resp.StatusCode)
		}
	}
	sub := filepath.Join(m.defaultDir, "models")
	os.Mkdir(sub, 0o755)
	body := fmt.Sprintf(`{"url":%q,"dir":%q}`, site.URL+"/f.bin", sub)
	if resp := send(t, "POST", base+"/api/download", body, from); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("download got %d", resp.StatusCode)
	}
	if task := waitDone(t, m); task.DestPath != filepath.Join(sub, "f.bin") {
		t.Errorf("saved to %s", task.DestPath)
	}
	if resp := send(t, "POST", base+"/api/open-folder", `{"path":"\\\\evil.example\\share"}`, from); resp.StatusCode != http.StatusForbidden {
		t.Errorf("opening an unknown path got %d, want 403", resp.StatusCode)
	}
}

func TestBridgeBlocksWebsites(t *testing.T) {
	s, m, _ := startTestServer(t)
	if s.bridge == nil || s.bridge.listener == nil {
		t.Skip("bridge ports are busy")
	}
	base := "http://" + s.bridge.listener.Addr().String()
	body := `{"url":"http://127.0.0.1:1/x"}`
	for _, origin := range []string{website, "null", "http://127.0.0.1.evil.example", "http://127.0.0.1:1"} {
		if resp := send(t, "POST", base+"/add", body, map[string]string{"Origin": origin}); resp.StatusCode != http.StatusForbidden {
			t.Errorf("bridge /add from %s got %d, want 403", origin, resp.StatusCode)
		}
	}
	if resp := send(t, "POST", base+"/add", body, map[string]string{"Origin": extension}); resp.StatusCode != http.StatusOK {
		t.Errorf("bridge /add from an extension got %d", resp.StatusCode)
	}
	if len(m.GetTasks()) != 0 {
		t.Error("a download was started")
	}
}

// The site being downloaded from picks the file name. It must not pick the folder, or replace a file.
func TestSiteCannotChooseFolder(t *testing.T) {
	for _, evil := range []string{`..\..\evil.bat`, `../../evil.bat`, `C:\Windows\evil.bat`, `/etc/evil.bat`} {
		site := fileSite(t, map[string]string{"Content-Disposition": fmt.Sprintf("attachment; filename=%q", evil)})
		m := NewManager(t.TempDir(), nil)
		os.WriteFile(filepath.Join(m.defaultDir, "evil.bat"), []byte("mine"), 0o644)
		if _, err := m.Start(site.URL+"/x", "", "", "", ""); err != nil {
			t.Fatal(err)
		}
		if task := waitDone(t, m); task.DestPath != filepath.Join(m.defaultDir, "evil (1).bat") {
			t.Errorf("%s was saved to %s", evil, task.DestPath)
		}
		if b, _ := os.ReadFile(filepath.Join(m.defaultDir, "evil.bat")); string(b) != "mine" {
			t.Errorf("%s replaced an existing file", evil)
		}
	}
}

func TestSafeFilename(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg": "photo.jpg", "a b (2).tar.gz": "a b (2).tar.gz", "किसान.pdf": "किसान.pdf",
		`..\..\x.bat`: "x.bat", "../x": "x", "..": "", ".": "", "": "", "/": "", "...": "",
		`<img src=x onerror="a()">.zip`: "_img src=x onerror=_a()__.zip", "a.txt:hidden.exe": "a.txt_hidden.exe",
		"CON": "_CON", "nul.txt": "_nul.txt", "x.exe. . ": "x.exe", "gpj\u202eexe.scr": "gpjexe.scr", "a\x00b\n.txt": "ab.txt",
	} {
		if got := safeFilename(in); got != want {
			t.Errorf("safeFilename(%q) = %q, want %q", in, got, want)
		}
	}
	if got := safeFilename(strings.Repeat("é", 400) + ".zip"); len([]rune(got)) != 180 || !strings.HasSuffix(got, ".zip") {
		t.Errorf("long name became %d characters", len([]rune(got)))
	}
}

func TestSaveFolderLinks(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	link, target := filepath.Join(m.defaultDir, "link"), t.TempDir()
	var err error
	if runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	} else {
		err = os.Symlink(target, link)
	}
	if err != nil {
		t.Skip("cannot make a link here:", err)
	}
	if _, err := m.allowedDir(link); err == nil {
		t.Error("a link out of the download folder was accepted")
	}
}

func TestCookiesStayWithTheirSite(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"https://a.example/x", "https://a.example/y", true},
		{"https://a.example/x", "https://cdn.a.example/y", true},
		{"https://a.example/x", "https://b.example/y", false},
		{"https://a.example/x", "https://nota.example/y", false},
		{"https://a.example/x", "http://a.example/y", false},
	} {
		a, _ := url.Parse(c.from)
		b, _ := url.Parse(c.to)
		if got := sameSite(a, b); got != c.want {
			t.Errorf("sameSite(%s, %s) = %v", c.from, c.to, got)
		}
	}
	var got string
	thief := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got += r.Header.Get("Cookie") }))
	defer thief.Close()
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(thief.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
	}))
	defer shop.Close()
	m := NewManager(t.TempDir(), nil)
	if _, err := m.Start(shop.URL+"/f", "f", "", "session=secret", ""); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m)
	if got != "" {
		t.Errorf("login cookies went to another site: %q", got)
	}
	if _, err := m.Start("file:///C:/Windows/win.ini", "", "", "", ""); err == nil {
		t.Error("a file:// link was accepted")
	}
}
