package downloader

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"faster-net/internal/logx"
	"faster-net/internal/state"
)

// savedJob is an unfinished download on disk. Login cookies are never written, so a download that
// needs them has to be started again from the browser after FasterNet was closed.
type savedJob struct {
	ID        string     `json:"id"`
	URL       string     `json:"url"`
	Filename  string     `json:"filename"`
	Dir       string     `json:"dir"`
	Part      string     `json:"part"` // file name inside Dir
	Referrer  string     `json:"referrer,omitempty"`
	Remote    remoteFile `json:"remote"`
	Finished  []int      `json:"finished"`
	CreatedAt time.Time  `json:"created_at"`
}

var validID = regexp.MustCompile(`^dl_[0-9]+x*$`)

// KeepIn remembers unfinished downloads in dir, and lists the ones already there as paused.
// extraDirs are folders besides the download folder that they may be saved in.
func (m *Manager) KeepIn(dir string, extraDirs ...string) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		logx.Printf("[downloader] unfinished downloads can't be remembered: %v\n", err)
		return
	}
	files, _ := filepath.Glob(filepath.Join(dir, "dl_*.json"))
	for _, path := range files {
		if j := m.load(path, extraDirs); j != nil {
			m.mu.Lock()
			if m.jobs[j.task.ID] == nil {
				m.jobs[j.task.ID] = j
			}
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	m.saveDir = dir
	m.mu.Unlock()
}

// load reads one saved download. FasterNet often runs as administrator and other programs can write
// this file, so nothing in it may point outside the folders downloads are allowed in.
func (m *Manager) load(path string, extraDirs []string) *job {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var s savedJob
	if json.NewDecoder(io.LimitReader(f, 8<<20)).Decode(&s) != nil || !validID.MatchString(s.ID) || s.ID+".json" != filepath.Base(path) {
		return nil
	}
	if s.Dir == "" || s.Remote.Size <= 0 || safeFilename(s.Filename) != s.Filename || s.Filename == "" ||
		strings.ContainsAny(s.Part, `/\:`) || !strings.HasSuffix(s.Part, partSuffix) {
		return nil
	}
	dir, err := m.allowedDir(s.Dir, extraDirs...)
	if err != nil {
		return nil
	}
	fi, err := os.Lstat(filepath.Join(dir, s.Part))
	if os.IsNotExist(err) {
		f.Close()
		os.Remove(path) // the user deleted the unfinished file: nothing to resume
		return nil
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != s.Remote.Size {
		return nil
	}
	pool := newBlockPool(s.Remote.Size, computeBlockSize(s.Remote.Size), s.Finished)
	bytes, blocks := pool.Count()
	return &job{
		task: Task{
			ID: s.ID, URL: s.URL, Filename: s.Filename, DestPath: filepath.Join(dir, s.Filename), Status: "paused", Resumable: true,
			TotalBytes: s.Remote.Size, DoneBytes: bytes, Progress: 100 * float64(bytes) / float64(s.Remote.Size),
			TotalBlocks: len(pool.blocks), DoneBlocks: blocks, BlockSize: computeBlockSize(s.Remote.Size),
			AdapterStats: map[string]int64{}, CreatedAt: s.CreatedAt,
		},
		dir: dir, wantName: s.Filename, referrer: s.Referrer,
		part: filepath.Join(dir, s.Part), remote: s.Remote, finished: pool.Finished(),
	}
}

// save writes an unfinished download to disk, or removes it once there is nothing left to resume.
func (m *Manager) save(j *job) {
	m.mu.RLock()
	dir := m.saveDir
	m.mu.RUnlock()
	if dir == "" || j.temporary {
		return
	}
	j.mu.Lock()
	path := filepath.Join(dir, j.task.ID+".json")
	s := savedJob{ID: j.task.ID, URL: j.task.URL, Filename: j.task.Filename, Dir: j.dir, Part: filepath.Base(j.part),
		Referrer: j.referrer, Remote: j.remote, Finished: j.finished, CreatedAt: j.task.CreatedAt}
	keep := j.part != "" && j.remote.Size > 0 && j.task.Status != "completed" && j.task.Status != "cancelled"
	j.mu.Unlock()
	if !keep {
		os.Remove(path)
		return
	}
	b, err := json.Marshal(s)
	if err == nil {
		err = writeFile(dir, path, b)
	}
	if err != nil {
		logx.Printf("[downloader] the state of %s was not saved: %v\n", s.Filename, err)
	}
}

func writeFile(dir, path string, b []byte) error {
	tmp, err := os.CreateTemp(dir, "tmp-*") // readable by this user only: links can contain secrets
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return state.ReplaceFile(tmp.Name(), path)
}
