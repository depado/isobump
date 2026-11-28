package source

import (
	"context"
	"regexp"
	"strings"
)

// Release is the current build of one OS.
type Release struct {
	Version string // "26.04.1", "9.3-1", "3.3.5-3", "261123"
	File    string // canonical filename on disk
	URL     string
	Size    int64  // 0 = unknown
	Hash    string // hex, lowercase; empty = not published
	HashAlg string // "sha256" or "md5"
}

// Source resolves the latest release of one OS.
type Source interface {
	ID() string    // on-disk directory name
	Title() string // human label
	// Pattern matches files this source owns; capture group 1 is the version.
	Pattern() *regexp.Regexp
	Resolve(ctx context.Context) (Release, error)
}

// Options tunes the sources that have more than one track.
type Options struct {
	UbuntuSeries string
}

// All returns the supported sources in display order.
func All(c *Client, o Options) []Source {
	const debianBase = "https://cdimage.debian.org/debian-cd/current/amd64"
	return []Source{
		newUbuntu(c, "https://releases.ubuntu.com", "ubuntu-desktop", "Ubuntu Desktop", "desktop", o.UbuntuSeries),
		newUbuntu(c, "https://releases.ubuntu.com", "ubuntu-server", "Ubuntu Server", "live-server", o.UbuntuSeries),
		newDebian(c, debianBase, "debian", "Debian (netinst)", "netinst"),
		newDebian(c, debianBase, "debian-dvd", "Debian (DVD-1)", "dvd"),
		newProxmox(c, "https://download.proxmox.com", "proxmox-ve", "Proxmox VE", "proxmox-ve_"),
		newProxmox(c, "https://download.proxmox.com", "proxmox-backup-server", "Proxmox Backup Server", "proxmox-backup-server_"),
		newClonezilla(c, "https://sourceforge.net"),
		newManjaro(c, "https://manjaro.org", "https://download.manjaro.org", "gnome", "manjaro-gnome", "Manjaro (GNOME)"),
		newManjaro(c, "https://manjaro.org", "https://download.manjaro.org", "kde", "manjaro-kde", "Manjaro (KDE)"),
		newManjaro(c, "https://manjaro.org", "https://download.manjaro.org", "xfce", "manjaro-xfce", "Manjaro (XFCE)"),
		newCachyOS(c, "https://mirror.cachyos.org"),
	}
}

// lookupSum finds the digest for file in a checksum document. Handles both
// "hash  file" and "hash *file" formats.
func lookupSum(body, file string) string {
	for line := range strings.SplitSeq(body, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == file {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// CompareVersions compares dot/dash separated numeric versions, e.g. "9.10-1" > "9.9-1".
func CompareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := range max(len(pa), len(pb)) {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return 0
}

func versionParts(s string) []int {
	var out []int
	cur, inNum := 0, false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			cur = cur*10 + int(r-'0')
			inNum = true
		} else if inNum {
			out = append(out, cur)
			cur, inNum = 0, false
		}
	}
	if inNum {
		out = append(out, cur)
	}
	return out
}
