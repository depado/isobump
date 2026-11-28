package source

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// ubuntu handles both Desktop and Server: same index, different iso suffix.
type ubuntu struct {
	hc     *Client
	base   string
	id     string
	title  string
	flavor string // "desktop" or "live-server"
	series string // pin to e.g. "26.04"; empty = newest LTS
}

func newUbuntu(hc *Client, base, id, title, flavor, series string) *ubuntu {
	return &ubuntu{hc: hc, base: base, id: id, title: title, flavor: flavor, series: series}
}

func (u *ubuntu) ID() string    { return u.id }
func (u *ubuntu) Title() string { return u.title }

func (u *ubuntu) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^ubuntu-([0-9]+\.[0-9]{2}(?:\.[0-9]+)?)-` + regexp.QuoteMeta(u.flavor) + `-amd64\.iso$`)
}

var ubuntuDirRe = regexp.MustCompile(`href="([0-9]{2}\.[0-9]{2}(?:\.[0-9]+)?)/"`)

func (u *ubuntu) Resolve(ctx context.Context) (Release, error) {
	index, err := u.hc.text(ctx, u.base+"/")
	if err != nil {
		return Release{}, fmt.Errorf("ubuntu: %w", err)
	}

	best := ""
	for _, m := range ubuntuDirRe.FindAllStringSubmatch(index, -1) {
		v := m[1]
		switch {
		case u.series != "":
			if v != u.series && !strings.HasPrefix(v, u.series+".") {
				continue
			}
		default:
			// LTS = minor ".04"; the newest point release of that series has
			// its own directory (26.04, 26.04.1, ...) and wins the comparison.
			if p := strings.SplitN(v, ".", 3); len(p) < 2 || p[1] != "04" {
				continue
			}
		}
		if best == "" || CompareVersions(v, best) > 0 {
			best = v
		}
	}
	if best == "" {
		return Release{}, fmt.Errorf("ubuntu: no release matching series %q found", u.series)
	}

	file := "ubuntu-" + best + "-" + u.flavor + "-amd64.iso"
	sums, err := u.hc.text(ctx, u.base+"/"+best+"/SHA256SUMS")
	if err != nil {
		return Release{}, fmt.Errorf("ubuntu: %w", err)
	}
	hash := lookupSum(sums, file)
	if hash == "" {
		return Release{}, fmt.Errorf("ubuntu: %s missing from SHA256SUMS", file)
	}
	return Release{
		Version: best,
		File:    file,
		URL:     u.base + "/" + best + "/" + file,
		Hash:    hash,
		HashAlg: "sha256",
	}, nil
}
