package source

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// clonezilla reads SourceForge's RSS feed for the stable live branch. The
// "best_release" API is stale and points at a ZIP, so it is not used.
type clonezilla struct {
	hc      *Client
	feedURL string
	dlBase  string
}

func newClonezilla(hc *Client, base string) *clonezilla {
	return &clonezilla{
		hc:      hc,
		dlBase:  base,
		feedURL: base + "/projects/clonezilla/rss?path=/clonezilla_live_stable",
	}
}

func (c *clonezilla) ID() string    { return "clonezilla" }
func (c *clonezilla) Title() string { return "CloneZilla" }

func (c *clonezilla) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^clonezilla-live-([0-9.]+-[0-9]+)-amd64\.iso$`)
}

type czFeed struct {
	Items []struct {
		Link  string `xml:"link"`
		Media struct {
			FileSize int64 `xml:"filesize,attr"`
			Hash     struct {
				Algo string `xml:"algo,attr"`
				Sum  string `xml:",chardata"`
			} `xml:"hash"`
		} `xml:"content"`
	} `xml:"channel>item"`
}

var czNameRe = regexp.MustCompile(`^clonezilla-live-([0-9.]+-[0-9]+)-amd64\.iso$`)

func (c *clonezilla) Resolve(ctx context.Context) (Release, error) {
	body, err := c.hc.text(ctx, c.feedURL)
	if err != nil {
		return Release{}, fmt.Errorf("clonezilla: %w", err)
	}
	var feed czFeed
	if err := xml.Unmarshal([]byte(body), &feed); err != nil {
		return Release{}, fmt.Errorf("clonezilla: %w", err)
	}

	best := Release{}
	for _, item := range feed.Items {
		u, err := url.Parse(item.Link)
		if err != nil {
			continue
		}
		name := path.Base(strings.TrimSuffix(u.Path, "/download"))
		m := czNameRe.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		if best.Version == "" || CompareVersions(m[1], best.Version) > 0 {
			best = Release{
				Version: m[1],
				File:    name,
				URL:     c.dlBase + u.Path + "?use_mirror=autoselect",
				Size:    item.Media.FileSize,
				Hash:    strings.ToLower(strings.TrimSpace(item.Media.Hash.Sum)),
				HashAlg: strings.ToLower(item.Media.Hash.Algo),
			}
		}
	}
	if best.Version == "" {
		return Release{}, fmt.Errorf("clonezilla: no amd64 iso in feed")
	}
	if best.HashAlg == "" {
		best.HashAlg = "md5"
	}
	return best, nil
}
