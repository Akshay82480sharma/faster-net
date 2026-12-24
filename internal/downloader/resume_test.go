package downloader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"faster-net/internal/nics"
)

// site is a file server that can misbehave.
type site struct {
	*httptest.Server
	mu    sync.Mutex
	data  []byte
	etag  string
	delay time.Duration // per block
	hook  func(w http.ResponseWriter, r *http.Request) bool
	bytes atomic.Int64 // sent in blocks
}

func (s *site) set(change func()) { s.mu.Lock(); change(); s.mu.Unlock() }

type counter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c counter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return c.ResponseWriter.Write(p)
}

func newSite(t *testing.T, size int) *site {
	t.Helper()
	s := &site{data: make([]byte, size), etag: `"v1"`}
	rand.New(rand.NewSource(1)).Read(s.data)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		data, etag, delay, hook := s.data, s.etag, s.delay, s.hook
		s.mu.Unlock()
		if hook != nil && hook(w, r) {
			return
		}
		w.Header().Set("ETag", etag)
		if r.Header.Get("Range") != "bytes=0-0" {
			time.Sleep(delay)
		}
		http.ServeContent(counter{w, &s.bytes}, r, "file.bin", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(s.Close)
	return s
}

func waitFor(t *testing.T, m *Manager, id string, ok func(*Task) bool) *Task {
	t.Helper()
	for range 1500 {
		if task := m.GetTask(id); ok(task) {
			return task
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("still waiting: %+v", m.GetTask(id))
	return nil
}

func ended(t *Task) bool { return !t.Active() }

func start(t *testing.T, m *Manager, url string) string {
	t.Helper()
	task, err := m.Start(url, "out.bin", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return task.ID
}

func check(t *testing.T, task *Task, want []byte) {
	t.Helper()
	if task.Status != "completed" {
		t.Fatalf("status %s: %s", task.Status, task.Error)
	}
	got, err := os.ReadFile(task.DestPath)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the saved file is wrong: %d bytes, %v", len(got), err)
	}
	if task.DoneBytes != int64(len(want)) {
		t.Errorf("counted %d bytes of %d", task.DoneBytes, len(want))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(task.DestPath), "*"+partSuffix)); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Closing FasterNet in the middle, and starting it again, must not lose what is there.
func TestResumeAfterRestart(t *testing.T) {
	s := newSite(t, 10<<20)
	s.delay = 250 * time.Millisecond
	dir, saved := t.TempDir(), t.TempDir()
	m := NewManager(dir, nil)
	m.concurrency = 1
	m.KeepIn(saved)
	id := start(t, m, s.URL+"/f")
	waitFor(t, m, id, func(t *Task) bool { return t.DoneBlocks >= 2 })
	if !m.Pause(id) {
		t.Fatal("not paused")
	}
	before := waitFor(t, m, id, ended)
	if before.Status != "paused" || !before.Resumable || before.DoneBlocks == 0 || before.DoneBlocks == before.TotalBlocks {
		t.Fatalf("after Pause: %+v", before)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.bin")); err == nil {
		t.Error("an unfinished file has the name of a finished one")
	}
	if b, _ := os.ReadFile(filepath.Join(saved, id+".json")); !bytes.Contains(b, []byte(`"finished":[`)) {
		t.Fatalf("saved state: %s", b)
	}

	m2 := NewManager(dir, nil) // the next start
	m2.KeepIn(saved)
	if got := m2.GetTask(id); got == nil || got.Status != "paused" || got.DoneBlocks != before.DoneBlocks {
		t.Fatalf("after a restart: %+v", got)
	}
	time.Sleep(2 * s.delay) // answers still on their way to the paused run
	s.bytes.Store(0)
	if !m2.Resume(id) {
		t.Fatal("not resumed")
	}
	check(t, waitFor(t, m2, id, ended), s.data)
	if again := s.bytes.Load(); again > int64(len(s.data))-int64(before.DoneBlocks)*before.BlockSize+1 {
		t.Errorf("downloaded %d bytes again", again)
	}
	if left, _ := filepath.Glob(filepath.Join(saved, "*")); len(left) != 0 {
		t.Errorf("state left behind: %v", left)
	}
}

// A new version of the file on the server must not be mixed with pieces of the old one.
func TestChangedFileStartsAgain(t *testing.T) {
	s := newSite(t, 5<<20)
	s.delay = 250 * time.Millisecond
	m := NewManager(t.TempDir(), nil)
	m.concurrency = 1
	id := start(t, m, s.URL+"/f")
	waitFor(t, m, id, func(t *Task) bool { return t.DoneBlocks >= 1 })
	m.Pause(id)
	fresh := bytes.Repeat([]byte("new "), len(s.data)/4)
	s.set(func() { s.data, s.etag = fresh, `"v2"` })
	m.Resume(id)
	check(t, waitFor(t, m, id, ended), fresh)

	// While it runs, the download stops with a reason.
	s.set(func() { s.delay = 250 * time.Millisecond })
	id = start(t, m, s.URL+"/f")
	waitFor(t, m, id, func(t *Task) bool { return t.DoneBlocks >= 1 })
	s.set(func() { s.etag = `"v3"` })
	if got := waitFor(t, m, id, ended); got.Status != "error" || !strings.Contains(got.Error, "changed") {
		t.Fatalf("got %s: %s", got.Status, got.Error)
	}
}

// Some servers answer a request for one part with the whole file, or with another part. Saving that
// in the part's place would ruin the file without a word.
func TestWrongPartIsNeverSaved(t *testing.T) {
	for name, wrong := range map[string]func(w http.ResponseWriter, data []byte){
		"whole file": func(w http.ResponseWriter, data []byte) { w.Write(data) },
		"other part": func(w http.ResponseWriter, data []byte) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-99/%d", len(data)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[:100])
		},
		"too short": func(w http.ResponseWriter, data []byte) {
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusServiceUnavailable)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, 2<<20)
			var seen atomic.Int32
			s.hook = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Range") == "bytes=0-0" || seen.Add(1)%3 != 0 { // every third answer is wrong
					return false
				}
				wrong(w, s.data)
				return true
			}
			m := NewManager(t.TempDir(), nil)
			check(t, waitFor(t, m, start(t, m, s.URL+"/f"), ended), s.data)
		})
	}
}

func TestServerWithoutParts(t *testing.T) {
	s := newSite(t, 1<<20)
	s.hook = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Accept-Ranges", "bytes") // an empty promise
		w.Write(s.data)
		return true
	}
	m := NewManager(t.TempDir(), nil)
	check(t, waitFor(t, m, start(t, m, s.URL+"/f"), ended), s.data)

	s.hook = func(w http.ResponseWriter, r *http.Request) bool { // breaks off half way
		w.Header().Set("Content-Length", fmt.Sprint(len(s.data)))
		w.Write(s.data[:len(s.data)/2])
		return true
	}
	if got := waitFor(t, m, start(t, m, s.URL+"/f"), ended); got.Status != "error" {
		t.Fatalf("half a file was reported as %s", got.Status)
	}
}

func TestCancelDeletesThePart(t *testing.T) {
	s := newSite(t, 4<<20)
	s.delay = 100 * time.Millisecond
	dir := t.TempDir()
	m := NewManager(dir, nil)
	m.concurrency = 1
	id := start(t, m, s.URL+"/f")
	waitFor(t, m, id, func(t *Task) bool { return t.DoneBlocks >= 1 })
	m.CancelTask(id)
	if got := m.GetTask(id); got.Status != "cancelled" || got.Resumable || m.Resume(id) {
		t.Fatalf("after Cancel: %+v", got)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A link that no longer works must be reported, not tried for minutes.
func TestExpiredLink(t *testing.T) {
	s := newSite(t, 2<<20)
	s.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Range") == "bytes=0-0" {
			return false
		}
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	m := NewManager(t.TempDir(), nil)
	began := time.Now()
	got := waitFor(t, m, start(t, m, s.URL+"/f"), ended)
	if got.Status != "error" || !strings.Contains(got.Error, "expired") || time.Since(began) > 6*time.Second {
		t.Fatalf("after %v: %s %s", time.Since(began), got.Status, got.Error)
	}
}

// One dead adapter must not spoil a download that the others can finish.
func TestDeadAdapter(t *testing.T) {
	s := newSite(t, 8<<20)
	s.delay = 30 * time.Millisecond
	m := NewManager(t.TempDir(), func() []nics.Nic {
		return []nics.Nic{{Name: "good"}, {Name: "dead", IP: net.ParseIP("203.0.113.7")}} // not an address of this computer
	})
	got := waitFor(t, m, start(t, m, s.URL+"/f"), ended)
	check(t, got, s.data)
	if got.AdapterStats["dead"] != 0 {
		t.Errorf("bytes over an adapter that is not there: %v", got.AdapterStats)
	}
}

// Another connection takes over a silent one, whose late failure must not disturb the block.
func TestTakeOver(t *testing.T) {
	bp := newBlockPool(100, 100, nil)
	first := bp.Pop(t.Context(), 1, "a")
	bp.Progress(first, 60)
	bp.mu.Lock()
	first.lastByteAt = time.Now().Add(-time.Minute)
	bp.mu.Unlock()
	second := bp.Pop(t.Context(), 2, "b")
	if first.ctx.Err() == nil {
		t.Fatal("the silent connection goes on")
	}
	if _, held := bp.Failed(first, true); held || bp.Done(first) || len(bp.pending) != 0 {
		t.Fatal("the old lease still counts")
	}
	bp.Progress(second, 100)
	if n, _ := bp.Count(); n != 100 {
		t.Fatalf("%d of 100 bytes", n)
	}
	if !bp.Done(second) || !bp.Complete() {
		t.Fatal("not complete")
	}
}

// The saved state can be written by any program of this user, while FasterNet may be administrator.
func TestSavedStateCannotLeaveTheFolder(t *testing.T) {
	dir, saved, outside := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(outside, "x.fnpart"), make([]byte, 10), 0o644)
	os.WriteFile(filepath.Join(dir, "x.txt"), make([]byte, 10), 0o644)
	os.WriteFile(filepath.Join(dir, "ok.fnpart"), make([]byte, 10), 0o644)
	good := savedJob{ID: "dl_1", URL: "http://127.0.0.1:1/", Filename: "x", Dir: dir, Part: "ok.fnpart", Remote: remoteFile{Size: 10}}
	for i, change := range []func(*savedJob){
		func(s *savedJob) {},
		func(s *savedJob) { s.Dir, s.Part = outside, "x.fnpart" },
		func(s *savedJob) { s.Part = `..\` + filepath.Base(outside) + `\x.fnpart` },
		func(s *savedJob) { s.Part = "x.txt" },
		func(s *savedJob) { s.Filename = `..\..\evil.exe` },
		func(s *savedJob) { s.Remote.Size = 1 << 60 },
		func(s *savedJob) { s.ID = `dl_1/../../x` },
	} {
		s := good
		change(&s)
		b, _ := json.Marshal(s)
		os.WriteFile(filepath.Join(saved, "dl_1.json"), b, 0o644)
		m := NewManager(dir, nil)
		m.KeepIn(saved)
		if n := len(m.GetTasks()); (n == 1) != (i == 0) {
			t.Errorf("case %d: %d downloads accepted", i, n)
		}
	}
}

// A server that allows only a few connections at once must still give the whole file.
func TestServerLimitsConnections(t *testing.T) {
	s := newSite(t, 12<<20)
	s.delay = 40 * time.Millisecond
	var open, refused atomic.Int32
	s.Server.Config.Handler = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer open.Add(-1)
			if open.Add(1) > 2 {
				refused.Add(1)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}(s.Server.Config.Handler)
	m := NewManager(t.TempDir(), func() []nics.Nic { return []nics.Nic{{Name: "a"}, {Name: "b"}, {Name: "c"}} })
	check(t, waitFor(t, m, start(t, m, s.URL+"/f"), ended), s.data)
	if n := refused.Load(); n == 0 || n > 60 {
		t.Errorf("the server had to refuse %d times", n)
	}
}

func TestParseContentRange(t *testing.T) {
	for in, want := range map[string]string{
		"bytes 0-0/1234": "0 0 1234 true", "bytes 5-9/*": "5 9 -1 true", "bytes 9-5/20": "9 5 20 false",
		"": "0 0 0 false", "bytes */1234": "0 0 0 false", "items 0-1/2": "0 0 0 false",
	} {
		a, b, c, ok := parseContentRange(in)
		if got := fmt.Sprint(a, b, c, ok); got != want {
			t.Errorf("%q = %s, want %s", in, got, want)
		}
	}
	if n := (int64(1)<<62 + 1) / computeBlockSize(1<<62); n > 70000 {
		t.Errorf("%d blocks", n)
	}
}

// Go wraps the system's answer several times; a VPN's refusal must still be recognised.
func TestVPNRefusalIsRecognised(t *testing.T) {
	err := fmt.Errorf("get: %w", &net.OpError{Op: "dial", Err: os.NewSyscallError("connectex", syscall.Errno(10013))})
	if !notAllowed(err) || notAllowed(io.ErrUnexpectedEOF) {
		t.Fatal("wrong answer")
	}
}
