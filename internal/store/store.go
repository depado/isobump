package store

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/depado/gorich/progress"
	"github.com/depado/isobump/internal/source"
)

type Installed struct {
	Path    string
	Version string
}

// Scan walks root and returns every file matching a source pattern. ISOs can
// live in any subdirectory, so a flat isos/ layout works too.
func Scan(root string, re *regexp.Regexp) ([]Installed, error) {
	var out []Installed
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		m := re.FindStringSubmatch(d.Name())
		if m == nil {
			return nil
		}
		out = append(out, Installed{Path: path, Version: m[1]})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return out, err
}

// Download fetches rel into dir, resuming an interrupted .part file when the
// server honours Range, and only renames it into place after hash verification.
func Download(ctx context.Context, c *source.Client, rel source.Release, dir string, p *progress.Progress) (err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	final := filepath.Join(dir, rel.File)
	part := final + ".part"

	var off int64
	if st, err := os.Stat(part); err == nil {
		off = st.Size()
	}

	if rel.Size > 0 {
		if free, err := freeSpace(dir); err == nil && free < rel.Size-off {
			return fmt.Errorf("%s: need %s free, %s available", rel.File, HumanSize(rel.Size-off), HumanSize(free))
		}
	}

	total := float64(rel.Size)
	task := p.AddTask("[bold]"+rel.File+"[/]", nil)
	defer func() {
		if err != nil {
			p.Fail(task)
		}
	}()
	if rel.Size > 0 {
		p.Update(task, progress.TaskUpdateConfig{Total: &total})
	}
	if off > 0 {
		done := float64(off)
		p.Update(task, progress.TaskUpdateConfig{Completed: &done})
	}

	h := newHasher(rel.HashAlg)
	if off > 0 {
		f, err := os.Open(part)
		if err != nil {
			return err
		}
		if _, err := io.Copy(h, f); err != nil {
			_ = f.Close()
			return err
		}
		_ = f.Close()
	}

	// A 416 means the .part is not a prefix of the remote file: drop it and retry once.
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.URL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", source.UserAgent)
		req.Header.Set("Accept-Encoding", "identity")
		if off > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", off))
		}
		resp, err = c.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && attempt == 0 {
			_ = resp.Body.Close()
			off = 0
			h = newHasher(rel.HashAlg)
			_ = os.Remove(part)
			continue
		}
		break
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusOK:
		if off > 0 { // mirror ignored Range (SourceForge does): start over
			off = 0
			h = newHasher(rel.HashAlg)
			zero := 0.0
			p.Update(task, progress.TaskUpdateConfig{Completed: &zero})
		}
	case http.StatusRequestedRangeNotSatisfiable:
		return fmt.Errorf("%s: server rejected resume range", rel.File)
	default:
		return fmt.Errorf("%s: %s", rel.URL, resp.Status)
	}

	if rel.Size == 0 && resp.ContentLength > 0 {
		t := float64(off + resp.ContentLength)
		p.Update(task, progress.TaskUpdateConfig{Total: &t})
	}

	flags := os.O_CREATE | os.O_WRONLY
	if off > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(io.MultiWriter(f, h), progress.NewReader(resp.Body, p, task))
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("%s: %w", rel.File, err) // .part stays for the next run
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	if rel.Size > 0 && off+n != rel.Size {
		return fmt.Errorf("%s: incomplete download (%d of %d bytes)", rel.File, off+n, rel.Size)
	}
	if rel.Hash != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, rel.Hash) {
			_ = os.Remove(part)
			return fmt.Errorf("%s: checksum mismatch (got %s, want %s)", rel.File, got, rel.Hash)
		}
	}
	if err := os.Rename(part, final); err != nil {
		return err
	}
	p.Done(task, "[green]"+rel.File+"[/]")
	return nil
}

func newHasher(algo string) hash.Hash {
	if algo == "md5" {
		return md5.New()
	}
	return sha256.New()
}

// Prune deletes superseded files owned by a source. Files that do not match the
// source pattern are never touched, and stale .part files always go.
func Prune(dir string, re *regexp.Regexp, keep string, keepOld bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == keep {
			continue
		}
		isPart := strings.HasSuffix(name, ".part")
		if !re.MatchString(strings.TrimSuffix(name, ".part")) {
			continue
		}
		if keepOld && !isPart {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// HumanSize formats a byte count for display; 0 means unknown.
func HumanSize(n int64) string {
	if n <= 0 {
		return "-"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	f, i := float64(n), 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
