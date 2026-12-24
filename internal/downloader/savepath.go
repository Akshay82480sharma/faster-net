package downloader

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Windows keeps these names for devices, with or without an extension.
var reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// safeFilename turns a name suggested by a web site or a browser into a plain file name: no folders,
// no characters Windows or the dashboard could misread. It returns "" if nothing usable is left.
func safeFilename(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) { // Cf: invisible marks that can disguise the extension
			return -1
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if strings.Trim(name, "._ ") == "" {
		return ""
	}
	if r := []rune(name); len(r) > 180 {
		ext := []rune(filepath.Ext(name))
		if len(ext) > 20 {
			ext = nil
		}
		name = string(r[:180-len(ext)]) + string(ext)
	}
	if reservedName.MatchString(name) {
		name = "_" + name
	}
	return name
}

// createNew makes a new file in dir. It never replaces an existing file: like a browser, it saves
// "name (1).ext" instead.
func createNew(dir, name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		p := filepath.Join(dir, name)
		if i > 0 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
		if err == nil || !errors.Is(err, os.ErrExist) {
			return f, p, err
		}
	}
	return nil, "", fmt.Errorf("too many files called %s", name)
}

// allowedDir checks a folder asked for over HTTP. FasterNet often runs as administrator, so requests
// may only save inside the download folder or one of the extra roots, and not through a link there.
func (m *Manager) allowedDir(dir string, extra ...string) (string, error) {
	if dir == "" {
		return "", nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for _, root := range append([]string{m.defaultDir}, extra...) {
		root, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		p := root
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			p = filepath.Join(p, part)
			if part == "." {
				continue
			}
			if fi, err := os.Lstat(p); err == nil && (!fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0) {
				return "", errors.New("the save folder contains a link")
			}
		}
		return dir, nil
	}
	return "", errors.New("downloads can only be saved in your download folder")
}

// sameSite reports whether cookies meant for from may also be sent to to: the same host or one of its
// subdomains, and never from https down to http.
func sameSite(from, to *url.URL) bool {
	if from.Scheme == "https" && to.Scheme != "https" {
		return false
	}
	a, b := strings.ToLower(from.Hostname()), strings.ToLower(to.Hostname())
	return a == b || strings.HasSuffix(b, "."+a)
}
