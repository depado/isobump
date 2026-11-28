package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// fixtureServer serves the captured upstream responses under per-source paths.
func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	files := map[string]string{
		"/ubuntu/":                   "ubuntu-index.html",
		"/ubuntu/26.04.1/SHA256SUMS": "ubuntu-sums.txt",
		"/debian/iso-cd/SHA256SUMS":  "debian-sums.txt",
		"/debian/iso-dvd/SHA256SUMS": "debian-dvd-sums.txt",
		"/proxmox/iso/SHA256SUMS":    "proxmox-sums.txt",
		"/projects/clonezilla/rss":   "clonezilla.rss",
		"/products/download/x86":     "manjaro.html",
		"/ISO/desktop/":              "cachyos-index.html",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gnome/26.1.0/manjaro-gnome-26.1.0-260812-linux71.iso.sha256":
			http.ServeFile(w, r, filepath.Join("testdata", "manjaro.sha256"))
			return
		case "/kde/26.1.0/manjaro-kde-26.1.0-260812-linux71.iso.sha256":
			http.ServeFile(w, r, filepath.Join("testdata", "manjaro-kde.sha256"))
			return
		case "/xfce/26.1.0/manjaro-xfce-26.1.0-260812-linux71.iso.sha256":
			http.ServeFile(w, r, filepath.Join("testdata", "manjaro-xfce.sha256"))
			return
		case "/ISO/desktop/261123/cachyos-desktop-linux-261123.iso.sha256":
			http.ServeFile(w, r, filepath.Join("testdata", "cachyos.sha256"))
			return
		}
		name, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join("testdata", name))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestResolve(t *testing.T) {
	srv := fixtureServer(t)
	hc := NewClient()
	ctx := context.Background()

	cases := []struct {
		name    string
		src     Source
		version string
		file    string
		size    int64
		hash    string
		alg     string
		urlPath string
	}{
		{
			name: "ubuntu-desktop",
			src:  newUbuntu(hc, srv.URL+"/ubuntu", "ubuntu-desktop", "Ubuntu Desktop", "desktop", ""),
			// 26.10 is filtered out (not LTS), 26.04.1 beats 26.04.
			version: "26.04.1", file: "ubuntu-26.04.1-desktop-amd64.iso",
			hash: "601e30fbf5d97759367c632e2c33630665039b7e2158fd068403da3ccf1bda1f", alg: "sha256",
			urlPath: "/ubuntu/26.04.1/ubuntu-26.04.1-desktop-amd64.iso",
		},
		{
			name:    "ubuntu-server",
			src:     newUbuntu(hc, srv.URL+"/ubuntu", "ubuntu-server", "Ubuntu Server", "live-server", ""),
			version: "26.04.1", file: "ubuntu-26.04.1-live-server-amd64.iso",
			hash: "cc8a95cde20f6ced61a322420de00f10cc3c90ced545daa46cb9c1a117f1d927", alg: "sha256",
			urlPath: "/ubuntu/26.04.1/ubuntu-26.04.1-live-server-amd64.iso",
		},
		{
			name:    "debian-netinst",
			src:     newDebian(hc, srv.URL+"/debian", "debian", "Debian (netinst)", "netinst"),
			version: "13.8.0", file: "debian-13.8.0-amd64-netinst.iso",
			hash: "3770c7a54890f7574a68a8b402e553806a81d6bccfb379554caad3a9a857931e", alg: "sha256",
			urlPath: "/debian/iso-cd/debian-13.8.0-amd64-netinst.iso",
		},
		{
			name:    "debian-dvd",
			src:     newDebian(hc, srv.URL+"/debian", "debian-dvd", "Debian (DVD-1)", "dvd"),
			version: "13.8.0", file: "debian-13.8.0-amd64-DVD-1.iso",
			hash: "971a58f2dc7468bbefda667074d18703f7437e92ac375e5f2047d2fbed1c41a0", alg: "sha256",
			urlPath: "/debian/iso-dvd/debian-13.8.0-amd64-DVD-1.iso",
		},
		{
			name:    "proxmox-ve",
			src:     newProxmox(hc, srv.URL+"/proxmox", "proxmox-ve", "Proxmox VE", "proxmox-ve_"),
			version: "9.3-1", file: "proxmox-ve_9.3-1.iso",
			hash: "cc4fc97b9ac3a5712ad5b665195753571923a18e11f5c2ebb113fdc29a50bd36", alg: "sha256",
			urlPath: "/proxmox/iso/proxmox-ve_9.3-1.iso",
		},
		{
			name:    "proxmox-backup-server",
			src:     newProxmox(hc, srv.URL+"/proxmox", "proxmox-backup-server", "Proxmox Backup Server", "proxmox-backup-server_"),
			version: "4.2-1", file: "proxmox-backup-server_4.2-1.iso",
			hash: "2fb299deac3929253712c9c3dfc9237edbe70af83c8848467616b771a1d5453e", alg: "sha256",
			urlPath: "/proxmox/iso/proxmox-backup-server_4.2-1.iso",
		},
		{
			name:    "clonezilla",
			src:     newClonezilla(hc, srv.URL),
			version: "3.3.5-3", file: "clonezilla-live-3.3.5-3-amd64.iso",
			size: 523239424,
			hash: "5e72947d95fb0e7106c5b1067fb65e9b", alg: "md5",
			urlPath: "/projects/clonezilla/files/clonezilla_live_stable/3.3.5-3/clonezilla-live-3.3.5-3-amd64.iso/download?use_mirror=autoselect",
		},
		{
			name:    "manjaro-gnome",
			src:     newManjaro(hc, srv.URL, srv.URL, "gnome", "manjaro-gnome", "Manjaro (GNOME)"),
			version: "26.1.0", file: "manjaro-gnome-26.1.0-260812-linux71.iso",
			hash: "b4c94d45c0da1992dfa9c7f3fbfd1bd5ebbdebaaa61f994660e0304357eb029f", alg: "sha256",
			urlPath: "/gnome/26.1.0/manjaro-gnome-26.1.0-260812-linux71.iso",
		},
		{
			name:    "manjaro-kde",
			src:     newManjaro(hc, srv.URL, srv.URL, "kde", "manjaro-kde", "Manjaro (KDE)"),
			version: "26.1.0", file: "manjaro-kde-26.1.0-260812-linux71.iso",
			hash: "711b64362abe0b45348dc33bd4a2c654641e069b50ae9ae37c01771da880aa99", alg: "sha256",
			urlPath: "/kde/26.1.0/manjaro-kde-26.1.0-260812-linux71.iso",
		},
		{
			name:    "manjaro-xfce",
			src:     newManjaro(hc, srv.URL, srv.URL, "xfce", "manjaro-xfce", "Manjaro (XFCE)"),
			version: "26.1.0", file: "manjaro-xfce-26.1.0-260812-linux71.iso",
			hash: "eb8e3d3f455475c06b508f0115e2247e8764562e36176203a2315552c84afc98", alg: "sha256",
			urlPath: "/xfce/26.1.0/manjaro-xfce-26.1.0-260812-linux71.iso",
		},
		{
			name:    "cachyos",
			src:     newCachyOS(hc, srv.URL),
			version: "261123", file: "cachyos-desktop-linux-261123.iso",
			hash: "bb9d4c4091ef6445e78f1a67052d9d3f22bdff2608f3b2e226bac99bb0b708ec", alg: "sha256",
			urlPath: "/ISO/desktop/261123/cachyos-desktop-linux-261123.iso",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rel, err := tc.src.Resolve(ctx)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if rel.Version != tc.version || rel.File != tc.file {
				t.Errorf("got %s/%s, want %s/%s", rel.Version, rel.File, tc.version, tc.file)
			}
			if rel.Hash != tc.hash || rel.HashAlg != tc.alg {
				t.Errorf("got hash %s (%s)", rel.Hash, rel.HashAlg)
			}
			if tc.size != 0 && rel.Size != tc.size {
				t.Errorf("got size %d, want %d", rel.Size, tc.size)
			}
			if want := srv.URL + tc.urlPath; rel.URL != want {
				t.Errorf("got url %s, want %s", rel.URL, want)
			}
			if m := tc.src.Pattern().FindStringSubmatch(rel.File); m == nil || m[1] != rel.Version {
				t.Errorf("pattern does not match %s", rel.File)
			}
		})
	}
}

func TestUbuntuPinnedSeries(t *testing.T) {
	srv := fixtureServer(t)
	u := newUbuntu(NewClient(), srv.URL+"/ubuntu", "ubuntu-desktop", "x", "desktop", "26.04")
	rel, err := u.Resolve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "26.04.1" {
		t.Errorf("got %s, want 26.04.1", rel.Version)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"9.3-1", "9.10-1", -1},
		{"3.3.5-10", "3.3.5-3", 1},
		{"26.04", "26.04.1", -1},
		{"26.04.1", "26.04.1", 0},
		{"261123", "261124", -1},
		{"13.8.0", "13.10.0", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAllSources(t *testing.T) {
	srcs := All(NewClient(), Options{})
	seen := map[string]bool{}
	for _, s := range srcs {
		if seen[s.ID()] {
			t.Errorf("duplicate id %q", s.ID())
		}
		seen[s.ID()] = true
		if s.Title() == "" {
			t.Errorf("%s has no title", s.ID())
		}
		if s.Pattern() == nil {
			t.Errorf("%s has no pattern", s.ID())
		}
	}
	for _, id := range []string{"debian", "debian-dvd", "manjaro-gnome", "manjaro-kde", "manjaro-xfce"} {
		if !seen[id] {
			t.Errorf("missing source %q", id)
		}
	}
}
