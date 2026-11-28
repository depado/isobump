package source

import (
	"context"
	"fmt"
	"regexp"
)

// cachyos publishes dated directories and keeps only the last few, so the
// newest directory name is the version.
type cachyos struct {
	hc   *Client
	base string
}

func newCachyOS(hc *Client, base string) *cachyos {
	return &cachyos{hc: hc, base: base}
}

func (c *cachyos) ID() string    { return "cachyos" }
func (c *cachyos) Title() string { return "CachyOS" }

func (c *cachyos) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^cachyos-desktop-linux-([0-9]{6})\.iso$`)
}

var cachyosDirRe = regexp.MustCompile(`href="([0-9]{6})/"`)

func (c *cachyos) Resolve(ctx context.Context) (Release, error) {
	index, err := c.hc.text(ctx, c.base+"/ISO/desktop/")
	if err != nil {
		return Release{}, fmt.Errorf("cachyos: %w", err)
	}

	best := ""
	for _, m := range cachyosDirRe.FindAllStringSubmatch(index, -1) {
		if best == "" || CompareVersions(m[1], best) > 0 {
			best = m[1]
		}
	}
	if best == "" {
		return Release{}, fmt.Errorf("cachyos: no dated directory in mirror listing")
	}

	file := "cachyos-desktop-linux-" + best + ".iso"
	base := c.base + "/ISO/desktop/" + best + "/" + file
	sums, err := c.hc.text(ctx, base+".sha256")
	if err != nil {
		return Release{}, fmt.Errorf("cachyos: %w", err)
	}
	hash := lookupSum(sums, file)
	if hash == "" {
		return Release{}, fmt.Errorf("cachyos: %s missing from .sha256", file)
	}
	return Release{Version: best, File: file, URL: base, Hash: hash, HashAlg: "sha256"}, nil
}
