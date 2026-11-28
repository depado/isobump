package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/depado/gorich/progress"
	"github.com/depado/isobump/internal/source"
)

func testData(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(1)).Read(b)
	return b
}

func testRelease(url string, data []byte) source.Release {
	sum := sha256.Sum256(data)
	return source.Release{
		Version: "1.0",
		File:    "test.iso",
		URL:     url,
		Size:    int64(len(data)),
		Hash:    hex.EncodeToString(sum[:]),
		HashAlg: "sha256",
	}
}

func TestDownloadResume(t *testing.T) {
	data := testData(256 << 10)
	var gotRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		http.ServeContent(w, r, "test.iso", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test.iso.part"), data[:4096], 0o644); err != nil {
		t.Fatal(err)
	}

	rel := testRelease(srv.URL+"/test.iso", data)
	if err := Download(context.Background(), source.NewClient(), rel, dir, progress.New()); err != nil {
		t.Fatalf("download: %v", err)
	}
	if gotRange != "bytes=4096-" {
		t.Errorf("server saw range %q", gotRange)
	}
	got, err := os.ReadFile(filepath.Join(dir, "test.iso"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Error("downloaded content differs")
	}
	if _, err := os.Stat(filepath.Join(dir, "test.iso.part")); !os.IsNotExist(err) {
		t.Error(".part should be gone")
	}
}

func TestDownloadIgnoresRange(t *testing.T) {
	data := testData(64 << 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "65536")
		w.WriteHeader(http.StatusOK) // deliberately no Range support
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test.iso.part"), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}

	rel := testRelease(srv.URL+"/test.iso", data)
	if err := Download(context.Background(), source.NewClient(), rel, dir, progress.New()); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "test.iso"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Error("downloaded content differs")
	}
}

func TestDownloadChecksumMismatch(t *testing.T) {
	data := testData(16 << 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	rel := testRelease(srv.URL+"/test.iso", data)
	rel.Hash = strings.Repeat("0", 64)

	err := Download(context.Background(), source.NewClient(), rel, dir, progress.New())
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("got err %v, want checksum mismatch", err)
	}
	for _, name := range []string{"test.iso", "test.iso.part"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should not exist", name)
		}
	}
}

func TestScan(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "isos", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"isos/test-1.2.iso", "isos/nested/test-2.0.iso", "other.iso"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Scan(root, regexp.MustCompile(`^test-([0-9.]+)\.iso$`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d files, want 2: %+v", len(got), got)
	}

	none, err := Scan(filepath.Join(root, "missing"), regexp.MustCompile(`\.iso$`))
	if err != nil || none != nil {
		t.Errorf("missing root: got %v, %v", none, err)
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"ubuntu-26.04-desktop-amd64.iso",
		"ubuntu-26.04.1-desktop-amd64.iso",
		"ubuntu-24.04-desktop-amd64.iso.part",
		"notes.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	re := regexp.MustCompile(`^ubuntu-([0-9.]+)-desktop-amd64\.iso$`)

	if err := Prune(dir, re, "ubuntu-26.04.1-desktop-amd64.iso", false); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if len(names) != 2 || names[0] != "notes.txt" || names[1] != "ubuntu-26.04.1-desktop-amd64.iso" {
		t.Errorf("unexpected files left: %v", names)
	}
}
