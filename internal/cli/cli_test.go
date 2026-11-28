package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/depado/isobump/internal/source"
	"github.com/depado/isobump/internal/store"
)

type fakeSource struct{ rel source.Release }

func (f fakeSource) ID() string                                      { return "fake" }
func (f fakeSource) Title() string                                   { return "Fake" }
func (f fakeSource) Resolve(context.Context) (source.Release, error) { return f.rel, nil }
func (f fakeSource) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^fake-([0-9.]+)\.iso$`)
}

func TestSelectSources(t *testing.T) {
	srcs := source.All(source.NewClient(), source.Options{})
	if _, err := selectSources(srcs, nil, nil, []string{"nope"}); err == nil {
		t.Error("unknown source should fail")
	}
	got, err := selectSources(srcs, nil, []string{"debian"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(srcs)-1 {
		t.Errorf("got %d sources, want %d", len(got), len(srcs)-1)
	}
	if _, err := selectSources(srcs, []string{"debian"}, []string{"debian"}, nil); err == nil {
		t.Error("empty selection should fail")
	}
}

// TestUpdateEndToEnd walks the real update path (table, download, verify, prune)
// against a local server.
func TestUpdateEndToEnd(t *testing.T) {
	data := make([]byte, 32<<10)
	for i := range data {
		data[i] = byte(i)
	}
	sum := sha256.Sum256(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "fake-1.0.iso", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	root := t.TempDir()
	dir := filepath.Join(root, "isos")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"fake-0.9.iso": "old", "keep-me.txt": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	src := fakeSource{rel: source.Release{
		Version: "1.0", File: "fake-1.0.iso", URL: srv.URL + "/fake-1.0.iso",
		Size: int64(len(data)), Hash: hex.EncodeToString(sum[:]), HashAlg: "sha256",
	}}
	ents := []entry{{src: src, rel: src.rel, cur: store.Installed{Path: filepath.Join(dir, "fake-0.9.iso"), Version: "0.9"}, hasCur: true}}

	if code := cmdUpdate(context.Background(), ents, updateOpts{root: root, yes: true, asJSON: true}); code != 0 {
		t.Fatalf("cmdUpdate returned %d", code)
	}
	got, err := os.ReadFile(filepath.Join(dir, "fake-1.0.iso"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Error("content differs")
	}
	for _, name := range []string{"fake-0.9.iso", "fake-1.0.iso.part"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should be gone", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "keep-me.txt")); err != nil {
		t.Error("unrelated file was removed")
	}
	if _, err := os.Stat(filepath.Join(root, "fake")); !os.IsNotExist(err) {
		t.Error("update should happen in place, not in a new source directory")
	}
}
