package source

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

type debian struct {
	hc     *Client
	base   string
	id     string
	title  string
	flavor string // "netinst" or "dvd"
}

func newDebian(hc *Client, base, id, title, flavor string) *debian {
	if flavor != "dvd" {
		flavor = "netinst"
	}
	return &debian{hc: hc, base: base, id: id, title: title, flavor: flavor}
}

func (d *debian) ID() string    { return d.id }
func (d *debian) Title() string { return d.title }

// isoName returns the directory and filename part for the configured flavour.
func (d *debian) isoName() (dir, suffix string) {
	if d.flavor == "dvd" {
		return "iso-dvd", "DVD-1"
	}
	return "iso-cd", "netinst"
}

func (d *debian) Pattern() *regexp.Regexp {
	_, suffix := d.isoName()
	return regexp.MustCompile(`^debian-([0-9]+\.[0-9]+\.[0-9]+)-amd64-` + regexp.QuoteMeta(suffix) + `\.iso$`)
}

func (d *debian) Resolve(ctx context.Context) (Release, error) {
	dir, _ := d.isoName()
	sums, err := d.hc.text(ctx, d.base+"/"+dir+"/SHA256SUMS")
	if err != nil {
		return Release{}, fmt.Errorf("debian: %w", err)
	}

	re := d.Pattern()
	for line := range strings.SplitSeq(sums, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		name := strings.TrimPrefix(f[1], "*")
		m := re.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		return Release{
			Version: m[1],
			File:    name,
			URL:     d.base + "/" + dir + "/" + name,
			Hash:    strings.ToLower(f[0]),
			HashAlg: "sha256",
		}, nil
	}
	return Release{}, fmt.Errorf("debian: %s iso not found in SHA256SUMS", d.flavor)
}
