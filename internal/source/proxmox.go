package source

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// proxmox covers Proxmox VE and Proxmox Backup Server: both are published in
// one SHA256SUMS file, next to arm64 builds and other Proxmox products.
type proxmox struct {
	hc     *Client
	base   string
	id     string
	title  string
	prefix string // "proxmox-ve_" or "proxmox-backup-server_"
}

func newProxmox(hc *Client, base, id, title, prefix string) *proxmox {
	return &proxmox{hc: hc, base: base, id: id, title: title, prefix: prefix}
}

func (p *proxmox) ID() string    { return p.id }
func (p *proxmox) Title() string { return p.title }

func (p *proxmox) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(p.prefix) + `([0-9.]+-[0-9]+)\.iso$`)
}

var proxmoxSumRe = regexp.MustCompile(`^([0-9a-fA-F]{64})\s+(\S+)$`)

func (p *proxmox) Resolve(ctx context.Context) (Release, error) {
	sums, err := p.hc.text(ctx, p.base+"/iso/SHA256SUMS")
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", p.id, err)
	}

	re := p.Pattern()
	best := Release{HashAlg: "sha256"}
	for line := range strings.SplitSeq(sums, "\n") {
		m := proxmoxSumRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name := m[2]
		nm := re.FindStringSubmatch(name)
		if nm == nil {
			continue // arm64 variant or another product
		}
		if best.Version == "" || CompareVersions(nm[1], best.Version) > 0 {
			best = Release{
				Version: nm[1],
				File:    name,
				URL:     p.base + "/iso/" + name,
				Hash:    strings.ToLower(m[1]),
				HashAlg: "sha256",
			}
		}
	}
	if best.Version == "" {
		return Release{}, fmt.Errorf("%s: no iso found in SHA256SUMS", p.id)
	}
	return best, nil
}
