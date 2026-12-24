// Package downloader fetches one file over several connections and network adapters at once.
package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"faster-net/internal/logx"
	"faster-net/internal/nics"
	"faster-net/internal/state"
)

// Task describes a download. The Manager hands out copies, so a Task can be read at any time.
type Task struct {
	ID           string           `json:"id"`
	URL          string           `json:"url"`
	Filename     string           `json:"filename"`
	DestPath     string           `json:"dest_path"` // where the finished file is; until then, where it is meant to go
	TotalBytes   int64            `json:"total_bytes"`
	DoneBytes    int64            `json:"done_bytes"`
	SpeedBps     float64          `json:"speed_bps"`
	SpeedMBs     float64          `json:"speed_mbs"`
	Progress     float64          `json:"progress"` // 0.0 - 100.0
	Status       string           `json:"status"`   // "probing", "downloading", "completed", "error", "paused", "cancelled"
	Error        string           `json:"error,omitempty"`
	Resumable    bool             `json:"resumable"` // paused or failed, it goes on where it stopped
	Chunks       []ChunkInfo      `json:"chunks"`
	Workers      []WorkerSlot     `json:"workers"`
	TotalBlocks  int              `json:"total_blocks"`
	DoneBlocks   int              `json:"done_blocks"`
	BlockSize    int64            `json:"block_size"`
	AdapterStats map[string]int64 `json:"adapter_stats"` // adapter name -> bytes downloaded
	CreatedAt    time.Time        `json:"created_at"`
	ETASeconds   int              `json:"eta_seconds"`
}

// Active reports whether the download is running.
func (t *Task) Active() bool { return t.Status == "probing" || t.Status == "downloading" }

// ChunkInfo describes what one connection is fetching.
type ChunkInfo struct {
	Index       int    `json:"index"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	Current     int64  `json:"current"`
	AdapterName string `json:"adapter"`
	Done        bool   `json:"done"`
}

// WorkerSlot describes one connection.
type WorkerSlot struct {
	ID           int    `json:"id"`
	AdapterName  string `json:"adapter"`
	CurrentBlock int    `json:"current_block"`
	BlocksDone   int    `json:"blocks_done"`
	BytesDone    int64  `json:"bytes_done"`
	Status       string `json:"status"` // "idle", "downloading", "done"
}

// partSuffix marks a file that is not complete yet.
const partSuffix = ".fnpart"

// job is a Task with everything needed to run it.
type job struct {
	mu   sync.Mutex
	task Task

	dir       string // folder to save in
	wantName  string // name asked for, may be empty
	referrer  string
	cookies   string // only kept in memory
	temporary bool   // a speed test: deleted afterwards and never saved for later

	part     string // the unfinished file, "" if there is none
	remote   remoteFile
	finished []int // blocks that are done, while the job is not running

	cancel  context.CancelFunc
	stopAs  string        // what a cancelled run becomes: "paused" or "cancelled"
	stopped chan struct{} // closed when the run has ended
}

// remoteFile is what the server says about the file. It must stay the same for the pieces to fit.
type remoteFile struct {
	Size         int64  `json:"size"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

// sameAs reports whether two answers can be about the same file. Some CDNs give the same file
// different ETags on different servers, so an equal date and size also count (seen in Prism, #201).
func (r remoteFile) sameAs(o remoteFile) bool {
	if r.Size != o.Size {
		return false
	}
	if r.LastModified != "" && r.LastModified == o.LastModified {
		return true
	}
	if a, b := strongETag(r.ETag), strongETag(o.ETag); a != "" && b != "" {
		return a == b
	}
	return r.LastModified == "" || o.LastModified == ""
}

func strongETag(e string) string {
	if strings.HasPrefix(e, `"`) {
		return e
	}
	return ""
}

// snapshot copies the task. The caller holds j.mu.
func (j *job) snapshot() *Task {
	t := j.task
	t.Chunks, t.Workers, t.AdapterStats = slices.Clone(t.Chunks), slices.Clone(t.Workers), maps.Clone(t.AdapterStats)
	return &t
}

func (j *job) update(change func(t *Task)) {
	j.mu.Lock()
	change(&j.task)
	j.mu.Unlock()
}

// Manager runs downloads.
type Manager struct {
	mu          sync.RWMutex
	jobs        map[string]*job
	defaultDir  string
	saveDir     string // where unfinished downloads are remembered, "" = not at all
	nicProvider func() []nics.Nic
	onProgress  func(t *Task)
	concurrency int // connections per adapter
}

// NewManager creates a download manager.
func NewManager(defaultDir string, nicProvider func() []nics.Nic) *Manager {
	if defaultDir == "" {
		defaultDir = DefaultDownloadDir()
	}
	os.MkdirAll(defaultDir, 0o755)
	return &Manager{jobs: map[string]*job{}, defaultDir: defaultDir, nicProvider: nicProvider, concurrency: 4}
}

// SetOnProgress sets the callback fired when progress updates.
func (m *Manager) SetOnProgress(cb func(t *Task)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onProgress = cb
}

func (m *Manager) report(j *job) {
	m.mu.RLock()
	cb := m.onProgress
	m.mu.RUnlock()
	if cb != nil {
		j.mu.Lock()
		t := j.snapshot()
		j.mu.Unlock()
		cb(t)
	}
}

// DefaultDownloadDir returns the user's Downloads folder.
func DefaultDownloadDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		downloads := filepath.Join(home, "Downloads")
		if _, err := os.Stat(downloads); err == nil {
			return downloads
		}
	}
	return "."
}

// Start begins a download.
func (m *Manager) Start(rawURL, customFilename, customDir, cookies, referrer string) (*Task, error) {
	return m.start(rawURL, customFilename, customDir, cookies, referrer, false)
}

func (m *Manager) start(rawURL, name, dir, cookies, referrer string, temporary bool) (*Task, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("only http and https links can be downloaded")
	}
	if dir == "" {
		dir = m.defaultDir
	}
	j := &job{
		task: Task{ID: fmt.Sprintf("dl_%d", time.Now().UnixNano()), URL: rawURL, AdapterStats: map[string]int64{}, CreatedAt: time.Now()},
		dir:  dir, wantName: safeFilename(name), cookies: cookies, referrer: referrer, temporary: temporary,
	}
	m.mu.Lock()
	for m.jobs[j.task.ID] != nil { // the clock can stand still between two calls
		j.task.ID += "x"
	}
	m.jobs[j.task.ID] = j
	m.mu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	m.launch(j)
	return j.snapshot(), nil
}

// launch starts a run. The caller holds j.mu.
func (m *Manager) launch(j *job) {
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel, j.stopAs, j.stopped = cancel, "", make(chan struct{})
	j.task.Status, j.task.Error = "probing", ""
	go func(stopped chan struct{}) {
		defer close(stopped)
		defer cancel()
		m.finish(j, m.run(ctx, j))
	}(j.stopped)
}

// finish settles a run that ended with err.
func (m *Manager) finish(j *job, err error) {
	j.mu.Lock()
	t := &j.task
	t.SpeedBps, t.SpeedMBs, t.ETASeconds = 0, 0, 0
	for i := range t.Workers {
		t.Workers[i].Status = "done"
	}
	drop := ""
	switch {
	case err == nil:
		t.Status, t.Progress, t.DoneBlocks = "completed", 100, t.TotalBlocks
		j.part, j.finished = "", nil
		logx.Printf("[downloader] saved %s (%d bytes)\n", t.DestPath, t.DoneBytes)
	case j.stopAs == "cancelled":
		t.Status = "cancelled"
		drop, j.part, j.finished = j.part, "", nil
	case j.stopAs == "paused":
		t.Status = "paused"
	default:
		t.Status, t.Error = "error", err.Error()
		logx.Printf("[downloader] %s: %v\n", t.Filename, err)
	}
	t.Resumable = !j.temporary && (t.Status == "paused" || t.Status == "error")
	if j.temporary && t.Status == "error" {
		drop, j.part = j.part, ""
	}
	j.mu.Unlock()
	if drop != "" {
		os.Remove(drop)
	}
	m.save(j)
	m.report(j)
}

// Pause stops a running download and keeps what is there.
func (m *Manager) Pause(id string) bool { return m.stop(id, "paused") }

// PauseAll pauses every running download, before another copy of FasterNet takes over.
func (m *Manager) PauseAll() {
	for _, t := range m.GetTasks() {
		if t.Active() {
			m.Pause(t.ID)
		}
	}
}

// Busy reports whether a download is running.
func (m *Manager) Busy() bool { return slices.ContainsFunc(m.GetTasks(), (*Task).Active) }

// CancelTask stops a download and deletes what is there of it.
func (m *Manager) CancelTask(id string) bool { return m.stop(id, "cancelled") }

func (m *Manager) stop(id, as string) bool {
	j := m.job(id)
	if j == nil {
		return false
	}
	j.mu.Lock()
	if j.task.Active() {
		j.stopAs = as
		j.cancel()
		stopped := j.stopped
		j.mu.Unlock()
		select { // so the caller sees the new state
		case <-stopped:
		case <-time.After(3 * time.Second):
		}
		return true
	}
	if as != "cancelled" || (j.task.Status != "paused" && j.task.Status != "error") {
		j.mu.Unlock()
		return false
	}
	part := j.part
	j.part, j.finished, j.task.Status, j.task.Resumable = "", nil, "cancelled", false
	j.mu.Unlock()
	if part != "" {
		os.Remove(part)
	}
	m.save(j)
	return true
}

// Resume continues a paused or failed download. If the file on the server has changed since, or the
// server can't continue one, it starts from the beginning.
func (m *Manager) Resume(id string) bool {
	j := m.job(id)
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.task.Resumable {
		return false
	}
	j.task.Resumable = false
	m.launch(j)
	return true
}

// Remove forgets a download that is not running. A finished file stays; an unfinished one goes.
func (m *Manager) Remove(id string) bool {
	j := m.job(id)
	if j == nil {
		return false
	}
	j.mu.Lock()
	active := j.task.Active()
	j.mu.Unlock()
	if active {
		return false
	}
	m.stop(id, "cancelled")
	m.mu.Lock()
	delete(m.jobs, id)
	m.mu.Unlock()
	return true
}

func (m *Manager) job(id string) *job {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.jobs[id]
}

// GetTask returns a download by its ID, or nil.
func (m *Manager) GetTask(id string) *Task {
	j := m.job(id)
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snapshot()
}

// GetTasks returns all downloads, oldest first.
func (m *Manager) GetTasks() []*Task {
	m.mu.RLock()
	jobs := slices.Collect(maps.Values(m.jobs))
	m.mu.RUnlock()
	list := make([]*Task, 0, len(jobs))
	for _, j := range jobs {
		j.mu.Lock()
		list = append(list, j.snapshot())
		j.mu.Unlock()
	}
	slices.SortFunc(list, func(a, b *Task) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list
}

// isDownloadedFile reports whether path is a file one of the downloads saved.
func (m *Manager) isDownloadedFile(path string) bool {
	return path != "" && slices.ContainsFunc(m.GetTasks(), func(t *Task) bool {
		return t.Status == "completed" && t.DestPath == path
	})
}

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"

func newRequest(ctx context.Context, link, cookies, referrer, byteRange string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Encoding", "identity") // a compressed answer has another size
	if byteRange != "" {
		req.Header.Set("Range", "bytes="+byteRange)
	}
	if cookies != "" {
		req.Header.Set("Cookie", cookies)
	}
	if referrer != "" {
		req.Header.Set("Referer", referrer)
	}
	return req, nil
}

// probed is what the first request found out.
type probed struct {
	remoteFile
	ranges bool // the server sends pieces, so several connections can share the work
	url    *url.URL
	name   string
}

// probe asks for the first byte only. A 206 answer proves that the server sends pieces and gives
// the size; a promise in Accept-Ranges proves nothing.
func probe(ctx context.Context, link, cookies, referrer string) (*probed, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	var resp *http.Response
	for try := 0; ; try++ {
		req, err := newRequest(ctx, link, cookies, referrer, "0-0")
		if err != nil {
			return nil, err
		}
		if resp, err = client.Do(req); err == nil {
			break
		}
		if try == 2 || ctx.Err() != nil {
			return nil, fmt.Errorf("the server can't be reached: %w", err)
		}
		if !sleep(ctx, time.Duration(try+1)*500*time.Millisecond) {
			return nil, ctx.Err()
		}
	}
	defer resp.Body.Close()
	p := &probed{url: resp.Request.URL}
	p.ETag, p.LastModified = resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	switch resp.StatusCode {
	case http.StatusPartialContent:
		start, _, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		p.Size = total
		p.ranges = ok && start == 0 && total > 0
	case http.StatusOK:
		p.Size = resp.ContentLength
	case http.StatusRequestedRangeNotSatisfiable: // an empty file has no first byte
		p.Size = -1
	default:
		return nil, statusError(resp.StatusCode)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			p.name = safeFilename(params["filename"])
		}
	}
	return p, nil
}

type statusError int

func (e statusError) Error() string {
	switch int(e) {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("the server refused the download (%d); the link may have expired, or needs you to be signed in", int(e))
	case http.StatusNotFound, http.StatusGone:
		return fmt.Sprintf("the file is not there any more (%d)", int(e))
	}
	return fmt.Sprintf("the server answered with status %d", int(e))
}

// final reports whether asking again is pointless.
func (e statusError) final() bool {
	return e >= 400 && e < 500 && e != http.StatusRequestTimeout && e != http.StatusTooManyRequests && e != http.StatusTooEarly
}

// busy reports whether the server asked to be left alone for a while.
func (e statusError) busy() bool {
	return e == http.StatusTooManyRequests || e == http.StatusServiceUnavailable
}

// parseContentRange reads "bytes 0-99/1234". total is -1 if the server doesn't know it.
func parseContentRange(s string) (start, end, total int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(s), "bytes ")
	span, size, found2 := strings.Cut(rest, "/")
	a, b, found3 := strings.Cut(span, "-")
	if !found || !found2 || !found3 {
		return 0, 0, 0, false
	}
	start, err1 := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	end, err2 := strconv.ParseInt(strings.TrimSpace(b), 10, 64)
	total = -1
	var err3 error
	if size = strings.TrimSpace(size); size != "*" {
		total, err3 = strconv.ParseInt(size, 10, 64)
	}
	return start, end, total, err1 == nil && err2 == nil && err3 == nil && start >= 0 && end >= start
}

// errChanged ends a download whose pieces would not fit together.
var errChanged = errors.New("the file on the server changed during the download; press Resume to fetch the new one")

// diskError is a problem with saving, which another connection can't solve.
type diskError struct{ error }

func (e diskError) Unwrap() error { return e.error }

// run downloads the file, from where the last run stopped if that is possible.
func (m *Manager) run(ctx context.Context, j *job) error {
	j.mu.Lock()
	link, cookies, referrer := j.task.URL, j.cookies, j.referrer
	part, before, have := j.part, j.remote, j.finished
	j.mu.Unlock()

	p, err := probe(ctx, link, cookies, referrer)
	if err != nil {
		return err
	}
	if from, err := url.Parse(link); err != nil || !sameSite(from, p.url) {
		cookies = "" // the site sent us somewhere else: don't hand its login cookies to a stranger
	}

	var f *os.File
	if part != "" && p.ranges && before.sameAs(p.remoteFile) {
		if f, err = openPart(part, p.Size); err != nil {
			logx.Printf("[downloader] starting again: %v\n", err)
		}
	}
	if f == nil {
		if part != "" {
			os.Remove(part)
		}
		have = nil
		if f, err = m.newPart(j, p); err != nil {
			return diskError{fmt.Errorf("the file can't be saved: %w", err)}
		}
	}
	defer f.Close()
	j.mu.Lock()
	j.remote, j.finished = p.remoteFile, have
	j.task.Status, j.task.TotalBytes = "downloading", p.Size
	j.mu.Unlock()

	if p.ranges {
		err = m.fetchBlocks(ctx, j, p, f, have, cookies, referrer)
	} else {
		err = m.fetchStream(ctx, j, p, f, cookies, referrer)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return m.publish(j)
}

// newPart creates the unfinished file for a fresh start.
func (m *Manager) newPart(j *job, p *probed) (*os.File, error) {
	name := j.wantName
	if name == "" {
		name = p.name
	}
	if name == "" {
		name = safeFilename(p.url.Path)
	}
	if u, err := url.Parse(j.task.URL); name == "" && err == nil {
		name = safeFilename(u.Path)
	}
	if name == "" {
		name = fmt.Sprintf("download_%d.bin", time.Now().Unix())
	}
	f, path, err := createNew(j.dir, name+partSuffix)
	if err != nil {
		return nil, err
	}
	if p.ranges {
		makeSparse(f)
		if err := f.Truncate(p.Size); err != nil {
			f.Close()
			os.Remove(path)
			return nil, err
		}
	}
	j.mu.Lock()
	j.part, j.finished = path, nil
	j.task.Filename, j.task.DestPath = name, filepath.Join(j.dir, name)
	j.task.DoneBytes, j.task.DoneBlocks, j.task.TotalBlocks, j.task.Progress = 0, 0, 0, 0
	j.task.AdapterStats = map[string]int64{}
	j.mu.Unlock()
	return f, nil
}

// openPart opens the unfinished file of an earlier run, and only if it is what that run left.
func openPart(path string, size int64) (*os.File, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() != size {
		return nil, fmt.Errorf("%s was changed", filepath.Base(path))
	}
	return os.OpenFile(path, os.O_RDWR, 0)
}

// publish gives the complete file its real name. It never replaces an existing file.
func (m *Manager) publish(j *job) error {
	j.mu.Lock()
	part, name := j.part, j.task.Filename
	j.mu.Unlock()
	free, path, err := createNew(j.dir, name) // holds the name; our own empty file is what gets replaced
	if err != nil {
		return diskError{err}
	}
	free.Close()
	if err := state.ReplaceFile(part, path); err != nil {
		os.Remove(path)
		return diskError{err}
	}
	j.update(func(t *Task) { t.DestPath, t.Filename = path, filepath.Base(path) })
	return nil
}

// usableNics is the adapters to download over. Without any, the system picks the way.
func (m *Manager) usableNics() []nics.Nic {
	var out []nics.Nic
	if m.nicProvider != nil {
		for _, n := range m.nicProvider() {
			if n.IP == nil || (n.IP.To4() != nil && !n.IP.IsLoopback()) {
				out = append(out, n)
			}
		}
	}
	if len(out) == 0 {
		out = []nics.Nic{{Name: "Default"}}
	}
	return out
}

func clientFor(n nics.Nic) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if ip := n.IP.To4(); ip != nil {
		d.LocalAddr = &net.TCPAddr{IP: ip}
		// Without this the connection goes through FasterNet's own virtual adapter while merging, and
		// may come out of another adapter than this one.
		d.Control = nics.ForceEgress(n.Index, false)
	}
	return &http.Client{Transport: &http.Transport{
		DialContext:           d.DialContext,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}}
}

// blockRun is one run of a download in blocks.
type blockRun struct {
	m                 *Manager
	j                 *job
	pool              *BlockPool
	f                 *os.File
	link              string
	remote            remoteFile
	cookies, referrer string

	mu      sync.Mutex
	worked  map[string]bool // adapters that completed a block
	fail    context.CancelCauseFunc
	running map[string]int // connections still at work, by adapter

	remaining int // connections that did not leave because the server was busy
	lastBytes int64
	lastAt    time.Time
}

func (m *Manager) fetchBlocks(ctx context.Context, j *job, p *probed, f *os.File, have []int, cookies, referrer string) error {
	adapters := m.usableNics()
	perNic := m.concurrency
	if len(adapters) == 1 {
		perNic *= 2
	}
	blockSize := computeBlockSize(p.Size)
	pool := newBlockPool(p.Size, blockSize, have)
	n := min(len(adapters)*perNic, max(len(adapters), len(pool.pending)))

	j.mu.Lock()
	t := &j.task
	t.BlockSize, t.TotalBlocks = blockSize, len(pool.blocks)
	t.Workers, t.Chunks = make([]WorkerSlot, n), make([]ChunkInfo, n)
	for i := range n {
		name := adapters[i%len(adapters)].Name
		t.Workers[i] = WorkerSlot{ID: i, AdapterName: name, Status: "idle"}
		t.Chunks[i] = ChunkInfo{Index: i, AdapterName: name}
	}
	name := t.Filename
	j.mu.Unlock()
	logx.Printf("[downloader] %s: %d bytes, %d connections over %d adapter(s), %d of %d blocks already there\n",
		name, p.Size, n, len(adapters), len(have), len(pool.blocks))

	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	r := &blockRun{m: m, j: j, pool: pool, f: f, link: p.url.String(), remote: p.remoteFile, cookies: cookies, referrer: referrer,
		worked: map[string]bool{}, running: map[string]int{}, fail: fail, remaining: n}
	for i := range n {
		r.running[adapters[i%len(adapters)].Name]++
	}

	stopMonitor, monitorDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(monitorDone)
		r.monitor(stopMonitor)
	}()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { r.worker(ctx, i, adapters[i%len(adapters)]) })
	}
	wg.Wait()
	close(stopMonitor)
	<-monitorDone

	bytes, blocks := pool.Count()
	j.mu.Lock()
	j.finished = pool.Finished()
	t.DoneBytes, t.DoneBlocks = bytes, blocks
	t.Progress = 100 * float64(bytes) / float64(p.Size)
	j.mu.Unlock()
	if pool.Complete() {
		return nil
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return errors.New("every connection failed; press Resume to try again")
}

// monitor updates speed and progress, and saves the state every few seconds so that a crash or a
// power cut loses little.
func (r *blockRun) monitor(stop chan struct{}) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	last, _ := r.pool.Count()
	lastTime, lastSave, saved := time.Now(), time.Now(), -1
	var speed float64
	for {
		select {
		case <-stop:
			return
		case now := <-tick.C:
			bytes, blocks := r.pool.Count()
			if dt := now.Sub(lastTime).Seconds(); dt > 0 {
				s := max(0, float64(bytes-last)/dt)
				if speed == 0 {
					speed = s
				} else {
					speed += (s - speed) * 0.3 // steady enough to read
				}
			}
			last, lastTime = bytes, now
			finished := r.pool.Finished()
			r.j.mu.Lock()
			t := &r.j.task
			t.DoneBytes, t.DoneBlocks, t.SpeedBps, t.SpeedMBs = bytes, blocks, speed, speed/(1<<20)
			t.Progress, t.ETASeconds = 100*float64(bytes)/float64(r.remote.Size), 0
			if speed > 1 {
				t.ETASeconds = int(float64(r.remote.Size-bytes) / speed)
			}
			r.j.finished = finished
			r.j.mu.Unlock()
			if blocks != saved && now.Sub(lastSave) > 2*time.Second {
				// The blocks must be on the disk before a file says they are.
				if r.f.Sync() == nil {
					r.m.save(r.j)
				}
				saved, lastSave = blocks, now
			}
			r.m.report(r.j)
		}
	}
}

// busyLimit is how long a server may answer nothing but "too busy" before the download stops.
const busyLimit = 90 * time.Second

// sinceProgress is how long ago the last byte arrived.
func (r *blockRun) sinceProgress() time.Duration {
	bytes, _ := r.pool.Count()
	r.mu.Lock()
	defer r.mu.Unlock()
	if bytes != r.lastBytes || r.lastAt.IsZero() {
		r.lastBytes, r.lastAt = bytes, time.Now()
	}
	return time.Since(r.lastAt)
}

// leaveIfNotLast reports whether this connection may stop because others remain.
func (r *blockRun) leaveIfNotLast() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.remaining <= 1 {
		return false
	}
	r.remaining--
	return true
}

const (
	maxBlockAttempts  = 10
	maxWorkerFailures = 4
)

// worker downloads blocks over one connection until none are left.
func (r *blockRun) worker(ctx context.Context, id int, nic nics.Nic) {
	client, adapter := clientFor(nic), nic.Name
	defer func() { client.CloseIdleConnections() }()
	defer r.leave(nic.Name)
	status := func(s string) { r.j.update(func(t *Task) { t.Workers[id].Status = s }) }
	defer status("done")
	failures, throttled := 0, 0
	for {
		l := r.pool.Pop(ctx, id, nic.Name)
		if l == nil {
			return
		}
		r.j.update(func(t *Task) {
			t.Workers[id].Status, t.Workers[id].CurrentBlock = "downloading", l.block.Index
			t.Chunks[id] = ChunkInfo{Index: id, Start: l.block.Start, End: l.block.End, Current: l.block.Start, AdapterName: nic.Name}
		})
		wait, err := r.fetch(l, client, id, adapter)
		if err == nil {
			failures, throttled = 0, 0
			if r.pool.Done(l) {
				r.mu.Lock()
				r.worked[nic.Name] = true
				r.mu.Unlock()
				r.j.update(func(t *Task) { t.Workers[id].BlocksDone++; t.Chunks[id].Done = true })
			}
			continue
		}
		var code statusError
		busy := errors.As(err, &code) && code.busy()
		tries, held := r.pool.Failed(l, !busy)
		if ctx.Err() != nil {
			return
		}
		if !held { // another connection took the block over
			continue
		}
		if adapter != systemRoute && notAllowed(err) {
			logx.Printf("[downloader] connection %d may not use %s directly (%v); a VPN may be on, so it goes the way the system picks\n", id, nic.Name, err)
			client, adapter = clientFor(nics.Nic{}), systemRoute
			r.j.update(func(t *Task) { t.Workers[id].AdapterName = adapter })
			continue
		}
		if busy {
			// Too many connections for this server. The ones it does serve go on; the rest wait longer
			// each time, and leave if there are others, so the download settles on what it allows.
			status("idle")
			throttled++
			if r.sinceProgress() > busyLimit {
				r.fail(fmt.Errorf("the server is too busy: %w", err))
				return
			}
			if throttled > 2 && r.leaveIfNotLast() {
				return
			}
			if !sleep(ctx, max(wait, min(time.Second<<min(throttled-1, 4), 10*time.Second))) {
				return
			}
			continue
		}
		var disk diskError
		switch {
		case errors.Is(err, errChanged), errors.As(err, &disk):
			r.fail(err)
			return
		case errors.As(err, &code) && code.final() && tries > 2:
			r.fail(err)
			return
		case tries >= maxBlockAttempts:
			r.fail(fmt.Errorf("a part of the file failed %d times: %w", tries, err))
			return
		}
		logx.Printf("[downloader] connection %d (%s), block %d, try %d: %v\n", id, nic.Name, l.block.Index, tries, err)
		status("idle")
		if failures++; failures >= maxWorkerFailures && r.othersWork(nic.Name) {
			logx.Printf("[downloader] connection %d (%s) gives up; other adapters go on\n", id, nic.Name)
			return
		}
		if !sleep(ctx, max(wait, time.Duration(failures)*300*time.Millisecond)) {
			return
		}
	}
}

// systemRoute is what a connection is listed under when it can't be tied to an adapter.
const systemRoute = "System route"

// notAllowed reports whether the system refused to use an adapter directly. VPN apps such as
// Cloudflare WARP block everything that would go around them.
func notAllowed(err error) bool {
	const wsaeAccess syscall.Errno = 10013
	return errors.Is(err, wsaeAccess) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// othersWork reports whether another adapter downloads well, so this one is not needed.
func (r *blockRun) othersWork(adapter string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range r.worked {
		if name != adapter && r.running[name] > 0 {
			return true
		}
	}
	return false
}

func (r *blockRun) leave(adapter string) {
	r.mu.Lock()
	r.running[adapter]--
	r.mu.Unlock()
}

// fetch downloads one block to its place in the file. wait is how long the server asked to be left alone.
func (r *blockRun) fetch(l *lease, client *http.Client, id int, adapter string) (wait time.Duration, err error) {
	b := l.block
	req, err := newRequest(l.ctx, r.link, r.cookies, r.referrer, fmt.Sprintf("%d-%d", b.Start, b.End))
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusOK: // the whole file, from its start: writing that at b.Start would ruin the download
		return time.Second, errors.New("the server sent the whole file instead of one part")
	default:
		return retryAfter(resp.Header.Get("Retry-After")), statusError(resp.StatusCode)
	}
	start, _, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
	if !ok || start != b.Start {
		return 0, errors.New("the server sent another part than the one asked for")
	}
	now := remoteFile{Size: total, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}
	if total < 0 {
		now.Size = r.remote.Size
	}
	if !r.remote.sameAs(now) {
		return 0, errChanged
	}
	buf := make([]byte, 64<<10)
	body := io.LimitReader(resp.Body, b.size())
	for offset := b.Start; ; {
		n, rerr := body.Read(buf)
		if n > 0 {
			if l.ctx.Err() != nil { // paused, or another connection has the block now
				return 0, l.ctx.Err()
			}
			if _, err := r.f.WriteAt(buf[:n], offset); err != nil {
				return 0, diskError{fmt.Errorf("the file can't be saved: %w", err)}
			}
			offset += int64(n)
			r.pool.Progress(l, int64(n))
			r.j.update(func(t *Task) {
				t.Workers[id].BytesDone += int64(n)
				t.Chunks[id].Current = offset
				t.AdapterStats[adapter] += int64(n)
			})
		}
		switch {
		case offset > b.End:
			return 0, nil
		case rerr == io.EOF:
			return 0, io.ErrUnexpectedEOF
		case rerr != nil:
			return 0, rerr
		}
	}
}

// retryAfter reads the header of that name, in seconds. Nobody waits longer than half a minute.
func retryAfter(s string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(min(n, 30)) * time.Second
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// fetchStream downloads over one connection, for servers that only send whole files.
func (m *Manager) fetchStream(ctx context.Context, j *job, p *probed, f *os.File, cookies, referrer string) error {
	req, err := newRequest(ctx, p.url.String(), cookies, referrer, "")
	if err != nil {
		return err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode)
	}
	size := resp.ContentLength
	j.update(func(t *Task) { t.TotalBytes = size })
	var done, lastBytes int64
	last := time.Now()
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return diskError{fmt.Errorf("the file can't be saved: %w", err)}
			}
			done += int64(n)
			if dt := time.Since(last).Seconds(); dt >= 0.25 {
				speed := float64(done-lastBytes) / dt
				lastBytes, last = done, time.Now()
				j.update(func(t *Task) {
					t.DoneBytes, t.SpeedBps, t.SpeedMBs = done, speed, speed/(1<<20)
					if size > 0 {
						t.Progress = 100 * float64(done) / float64(size)
						t.ETASeconds = int(float64(size-done) / max(speed, 1))
					}
				})
				m.report(j)
			}
		}
		if rerr == io.EOF { // net/http reports a short answer as an error, so this is the real end
			j.update(func(t *Task) { t.DoneBytes, t.TotalBytes = done, done })
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}
