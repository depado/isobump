package source

import (
	"context"
	"fmt"
	"regexp"
)

// manjaro is the only source without a machine-readable endpoint: the download
// host has no directory listing and no "latest" alias, so the ISO links are
// read from the download page itself.
type manjaro struct {
	hc      *Client
	page    string
	dlBase  string
	edition string // "gnome", "kde" or "xfce"
	id      string
	title   string
}

func newManjaro(hc *Client, pageBase, dlBase, edition, id, title string) *manjaro {
	return &manjaro{
		hc:      hc,
		page:    pageBase + "/products/download/x86",
		dlBase:  dlBase,
		edition: edition,
		id:      id,
		title:   title,
	}
}

func (m *manjaro) ID() string    { return m.id }
func (m *manjaro) Title() string { return m.title }

func (m *manjaro) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^manjaro-` + regexp.QuoteMeta(m.edition) +
		`-([0-9.]+)-[0-9]{6}-linux[0-9.]+\.iso$`)
}

func (m *manjaro) linkRe() *regexp.Regexp {
	e := regexp.QuoteMeta(m.edition)
	return regexp.MustCompile(`download\.manjaro\.org/` + e +
		`/([0-9.]+)/(manjaro-` + e + `-[A-Za-z0-9._-]+\.iso)`)
}

func (m *manjaro) Resolve(ctx context.Context) (Release, error) {
	body, err := m.hc.text(ctx, m.page)
	if err != nil {
		return Release{}, fmt.Errorf("manjaro: %w", err)
	}

	ver, file := "", ""
	for _, match := range m.linkRe().FindAllStringSubmatch(body, -1) {
		if ver == "" || CompareVersions(match[1], ver) > 0 {
			ver, file = match[1], match[2]
		}
	}
	if ver == "" {
		return Release{}, fmt.Errorf("manjaro: %s download page layout changed, update internal/source/manjaro.go", m.edition)
	}

	iso := m.dlBase + "/" + m.edition + "/" + ver + "/" + file
	sums, err := m.hc.text(ctx, iso+".sha256")
	if err != nil {
		return Release{}, fmt.Errorf("manjaro: %w", err)
	}
	hash := lookupSum(sums, file)
	if hash == "" {
		return Release{}, fmt.Errorf("manjaro: %s missing from .sha256", file)
	}
	return Release{Version: ver, File: file, URL: iso, Hash: hash, HashAlg: "sha256"}, nil
}
