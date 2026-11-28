package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/depado/isobump/internal/source"
	"github.com/depado/isobump/internal/store"
	"github.com/depado/isobump/internal/version"
)

type fakeSource struct {
	id  string
	rel source.Release
}

func (f fakeSource) ID() string                                      { return f.id }
func (f fakeSource) Title() string                                   { return f.id }
func (f fakeSource) Resolve(context.Context) (source.Release, error) { return f.rel, nil }
func (f fakeSource) Pattern() *regexp.Regexp {
	return regexp.MustCompile("^" + regexp.QuoteMeta(f.id) + `-([0-9.]+)\.iso$`)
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

	src := fakeSource{id: "fake", rel: source.Release{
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

func TestNothingInstalled(t *testing.T) {
	if !nothingInstalled([]entry{{}, {}}) {
		t.Error("expected empty directory")
	}
	if nothingInstalled([]entry{{}, {hasCur: true}}) {
		t.Error("expected installed")
	}
}

// TestCmdAddSelection checks that the picker result, not the full source list,
// drives what is downloaded.
func TestCmdAddSelection(t *testing.T) {
	files := map[string][]byte{
		"alpha-1.0.iso": bytes.Repeat([]byte("a"), 4096),
		"beta-1.0.iso":  bytes.Repeat([]byte("b"), 4096),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	rel := func(name string) source.Release {
		sum := sha256.Sum256(files[name])
		return source.Release{
			Version: "1.0", File: name, URL: srv.URL + "/" + name,
			Size: int64(len(files[name])), Hash: hex.EncodeToString(sum[:]), HashAlg: "sha256",
		}
	}
	ents := []entry{
		{src: fakeSource{id: "alpha", rel: rel("alpha-1.0.iso")}, rel: rel("alpha-1.0.iso")},
		{src: fakeSource{id: "beta", rel: rel("beta-1.0.iso")}, rel: rel("beta-1.0.iso")},
		{src: fakeSource{id: "gamma", rel: source.Release{Version: "1.0", File: "gamma-1.0.iso"}},
			rel: source.Release{Version: "1.0", File: "gamma-1.0.iso"}, cur: store.Installed{Version: "1.0"}, hasCur: true},
	}

	root := t.TempDir()
	pick := func(e []entry) ([]int, error) {
		if len(e) != len(ents) {
			t.Errorf("picker got %d entries, want %d", len(e), len(ents))
		}
		return []int{0, 2}, nil // alpha only; gamma is already current
	}
	if code := cmdAdd(context.Background(), ents, updateOpts{root: root, asJSON: true}, pick); code != 0 {
		t.Fatalf("cmdAdd returned %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "alpha", "alpha-1.0.iso")); err != nil {
		t.Errorf("alpha was not downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "beta")); !os.IsNotExist(err) {
		t.Error("beta should not have been downloaded")
	}
	if _, err := os.Stat(filepath.Join(root, "gamma")); !os.IsNotExist(err) {
		t.Error("gamma should have been skipped")
	}
}

// TestUpdateIgnoresMissing makes sure `update` refreshes installed images only
// and does not pull every configured source.
func TestUpdateIgnoresMissing(t *testing.T) {
	data := bytes.Repeat([]byte("b"), 4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/beta-1.0.iso" {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "beta-1.0.iso", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	root := t.TempDir()
	sum := sha256.Sum256(data)
	beta := source.Release{
		Version: "1.0", File: "beta-1.0.iso", URL: srv.URL + "/beta-1.0.iso",
		Size: int64(len(data)), Hash: hex.EncodeToString(sum[:]), HashAlg: "sha256",
	}
	alpha := source.Release{Version: "1.0", File: "alpha-1.0.iso", URL: srv.URL + "/alpha-1.0.iso"}
	ents := []entry{
		{src: fakeSource{id: "alpha", rel: alpha}, rel: alpha}, // not installed
		{src: fakeSource{id: "beta", rel: beta}, rel: beta,
			cur: store.Installed{Path: filepath.Join(root, "beta", "beta-0.9.iso"), Version: "0.9"}, hasCur: true},
	}

	if code := cmdUpdate(context.Background(), ents, updateOpts{root: root, asJSON: true}); code != 0 {
		t.Fatalf("cmdUpdate returned %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "beta", "beta-1.0.iso")); err != nil {
		t.Errorf("installed source was not updated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "alpha")); !os.IsNotExist(err) {
		t.Error("missing source must not be downloaded by update")
	}
}

func TestSurveyItems(t *testing.T) {
	ents := []entry{
		{src: fakeSource{id: "new", rel: source.Release{Version: "1.0", Size: 1024}},
			rel: source.Release{Version: "1.0", Size: 1024}},
		{src: fakeSource{id: "old", rel: source.Release{Version: "1.0", Size: 2048}},
			rel: source.Release{Version: "1.0", Size: 2048},
			cur: store.Installed{Version: "0.9"}, hasCur: true},
		{src: fakeSource{id: "current", rel: source.Release{Version: "1.0", Size: 4096}},
			rel: source.Release{Version: "1.0", Size: 4096},
			cur: store.Installed{Version: "1.0"}, hasCur: true},
		{src: fakeSource{id: "broken", rel: source.Release{}}, err: errors.New("boom")},
	}

	items := surveyItems(ents)
	if len(items) != len(ents) {
		t.Fatalf("got %d items, want %d", len(items), len(ents))
	}
	if items[0].Disabled || !strings.Contains(items[0].Description, "1.0") {
		t.Errorf("missing item = %+v", items[0])
	}
	if items[1].Disabled || !strings.Contains(items[1].Description, "0.9 → 1.0") {
		t.Errorf("outdated item = %+v", items[1])
	}
	if items[2].Disabled || !strings.Contains(items[2].Description, "up to date") {
		t.Errorf("current item = %+v", items[2])
	}
	if !items[3].Disabled || items[3].Description != "unavailable" {
		t.Errorf("broken item = %+v", items[3])
	}
}

func TestScanAndInstalledOnly(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "fake")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fake-0.8.iso", "fake-0.9.iso"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srcs := []source.Source{fakeSource{id: "fake"}, fakeSource{id: "missing"}}
	ents := scanAll(srcs, root)
	if len(ents) != len(srcs) {
		t.Fatalf("scanAll returned %d entries, want %d", len(ents), len(srcs))
	}
	if !ents[0].hasCur || ents[0].cur.Version != "0.9" {
		t.Errorf("installed entry = %+v, want version 0.9", ents[0])
	}
	if ents[1].hasCur {
		t.Error("missing source must not be marked installed")
	}

	installed := installedOnly(ents)
	if len(installed) != 1 || installed[0].src.ID() != "fake" {
		t.Errorf("installedOnly = %v, want only the fake source", installed)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	t.Cleanup(func() { os.Stdout = old })

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = old

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestVersionCommand(t *testing.T) {
	oldVersion, oldBuild, oldDate := version.Version, version.Build, version.BuildDate
	t.Cleanup(func() { version.Version, version.Build, version.BuildDate = oldVersion, oldBuild, oldDate })
	version.Version, version.Build, version.BuildDate = "v1.0.0", "abc123", "2026-11-28T10:00:00Z"

	// No --dir needed: version must work outside a mounted stick.
	out := captureStdout(t, func() {
		if code := Run(context.Background(), []string{"version"}); code != 0 {
			t.Errorf("version exit = %d, want 0", code)
		}
	})
	for _, want := range []string{"Build: abc123", "Version: v1.0.0", "Build Date: 2026-11-28T10:00:00Z"} {
		if !strings.Contains(out, want) {
			t.Errorf("version output %q missing %q", out, want)
		}
	}

	out = captureStdout(t, func() {
		if code := Run(context.Background(), []string{"--version"}); code != 0 {
			t.Errorf("--version exit = %d, want 0", code)
		}
	})
	if !strings.Contains(out, "Version: v1.0.0") {
		t.Errorf("--version output = %q", out)
	}

	if code := Run(context.Background(), []string{"version", "x"}); code != 2 {
		t.Errorf("version with args exit = %d, want 2", code)
	}
}

func TestLeadingArgs(t *testing.T) {
	cases := []struct {
		args []string
		dir  string
		cmd  string
		rest []string
	}{
		{nil, "", "", nil},
		{[]string{"list"}, "", "list", nil},
		{[]string{"version"}, "", "version", nil},
		{[]string{"/media/x"}, "/media/x", "", nil},
		{[]string{"/media/x", "check"}, "/media/x", "check", nil},
		{[]string{"/media/x", "update", "debian"}, "/media/x", "update", []string{"debian"}},
		{[]string{"/media/x", "debian"}, "/media/x", "", []string{"debian"}},
		{[]string{"/media/x", "-n", "list"}, "/media/x", "", []string{"-n", "list"}},
		{[]string{"-d", "/x", "list"}, "", "", []string{"-d", "/x", "list"}},
	}
	for _, c := range cases {
		dir, cmd, rest := leadingArgs(c.args)
		if dir != c.dir || cmd != c.cmd || !slices.Equal(rest, c.rest) {
			t.Errorf("leadingArgs(%v) = (%q, %q, %v), want (%q, %q, %v)",
				c.args, dir, cmd, rest, c.dir, c.cmd, c.rest)
		}
	}
}

func TestVersionWithDirectory(t *testing.T) {
	dir := t.TempDir()
	out := captureStdout(t, func() {
		if code := Run(context.Background(), []string{dir, "version"}); code != 0 {
			t.Errorf("version exit = %d, want 0", code)
		}
	})
	if !strings.Contains(out, "Build:") {
		t.Errorf("version output = %q", out)
	}
}

func TestDirectoryConflict(t *testing.T) {
	dir := t.TempDir()
	if code := Run(context.Background(), []string{dir, "list", "-d", dir}); code != 2 {
		t.Errorf("conflicting directories exit = %d, want 2", code)
	}
}
