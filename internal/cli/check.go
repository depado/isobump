package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/depado/gorich"
	"github.com/depado/gorich/console"
	"github.com/depado/gorich/progress"
	"github.com/depado/gorich/table"
	"github.com/depado/isobump/internal/source"
	"github.com/depado/isobump/internal/store"
)

type entry struct {
	src    source.Source
	rel    source.Release
	err    error
	cur    store.Installed
	hasCur bool
}

func (e entry) outdated() bool {
	return e.err == nil && (!e.hasCur || e.cur.Version != e.rel.Version)
}

func (e entry) status() string {
	switch {
	case e.err != nil:
		return "error"
	case e.outdated():
		return "update"
	default:
		return "up-to-date"
	}
}

// resolveAll fetches metadata for every source concurrently. Downloads stay
// serial: they all write to the same disk.
func resolveAll(ctx context.Context, hc *source.Client, srcs []source.Source, root string) []entry {
	ents := make([]entry, len(srcs))
	for i, s := range srcs {
		ents[i].src = s
	}

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range ents {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ents[i].rel, ents[i].err = ents[i].src.Resolve(ctx)
			if ents[i].err == nil && ents[i].rel.Size == 0 {
				ents[i].rel.Size = hc.Size(ctx, ents[i].rel.URL)
			}
		}(i)
	}
	wg.Wait()

	for i := range ents {
		files, err := store.Scan(root, ents[i].src.Pattern())
		if err != nil {
			ents[i].err = err
			continue
		}
		for _, f := range files {
			if !ents[i].hasCur || source.CompareVersions(f.Version, ents[i].cur.Version) > 0 {
				ents[i].cur, ents[i].hasCur = f, true
			}
		}
	}
	return ents
}

func renderTable(ents []entry) {
	tbl := table.NewTable("OS", "Installed", "Latest", "Size", "Status")
	for _, e := range ents {
		current, latest, size := "-", "-", "-"
		if e.hasCur {
			current = e.cur.Version
		}
		if e.err == nil {
			latest = e.rel.Version
			size = store.HumanSize(e.rel.Size)
		}
		tbl.AddRow("[bold]"+e.src.Title()+"[/]", current, latest, size, statusMarkup(e.status()))
	}
	console.New().Render(tbl)
}

func statusMarkup(status string) string {
	switch status {
	case "update":
		return "[yellow]update available[/]"
	case "up-to-date":
		return "[green]up to date[/]"
	default:
		return "[red]error[/]"
	}
}

func printErrors(ents []entry) {
	for _, e := range ents {
		if e.err != nil {
			gorich.Printf("[red]%s:[/] %v\n", e.src.ID(), e.err)
		}
	}
}

func cmdList(_ context.Context, ents []entry, asJSON bool) int {
	if asJSON {
		printJSON(ents)
	} else {
		renderTable(ents)
		printErrors(ents)
	}
	if anyError(ents) {
		return 1
	}
	return 0
}

func cmdCheck(_ context.Context, ents []entry, asJSON bool) int {
	if asJSON {
		printJSON(ents)
	} else {
		renderTable(ents)
		printErrors(ents)
		n := 0
		for _, e := range ents {
			if e.outdated() {
				n++
			}
		}
		if n > 0 {
			gorich.Printf("\n[yellow]%d update(s) available[/]\n", n)
		} else {
			gorich.Print("\n[green]everything is up to date[/]")
		}
	}
	switch {
	case anyError(ents):
		return 1
	case anyOutdated(ents):
		return 2
	default:
		return 0
	}
}

type updateOpts struct {
	root    string
	yes     bool
	keepOld bool
	dryRun  bool
	asJSON  bool
}

func cmdUpdate(ctx context.Context, ents []entry, o updateOpts) int {
	var pending []entry
	for _, e := range ents {
		if e.outdated() {
			pending = append(pending, e)
		}
	}
	if len(pending) == 0 {
		if o.asJSON {
			printJSON(ents)
		} else {
			renderTable(ents)
			printErrors(ents)
			gorich.Print("\n[green]everything is up to date[/]")
		}
		if anyError(ents) {
			return 1
		}
		return 0
	}

	var total int64
	for _, e := range pending {
		total += e.rel.Size
	}
	if !o.asJSON {
		renderTable(pending)
		printErrors(ents)
		gorich.Printf("\n[bold]%d download(s)[/], [bold]%s[/] to transfer\n", len(pending), store.HumanSize(total))
	}
	if o.dryRun {
		if anyError(ents) {
			return 1
		}
		return 0
	}
	if !o.yes && isTTY() && !confirm("Proceed?") {
		gorich.Print("[dim]aborted[/]")
		return 0
	}

	p := progress.New(
		progress.WithColumns(
			progress.NewSpinnerColumn(),
			progress.DescriptionColumn(),
			progress.NewBarColumn(),
			progress.NewDownloadColumn(false),
			progress.NewTransferSpeedColumn(false),
			progress.NewTimeRemainingColumn(),
		),
		progress.WithDisable(o.asJSON),
	)
	p.Start(ctx)
	defer p.Stop()

	hc := source.NewClient()
	failed := map[string]string{}
	for _, e := range pending {
		// Update in place if the ISO already exists somewhere on the stick,
		// otherwise use the per-source directory.
		dir := filepath.Join(o.root, e.src.ID())
		if e.hasCur {
			dir = filepath.Dir(e.cur.Path)
		}
		if err := store.Download(ctx, hc, e.rel, dir, p); err != nil {
			failed[e.src.ID()] = err.Error()
			if !o.asJSON {
				gorich.Printf("[red]%s:[/] %v\n", e.src.ID(), err)
			}
			continue
		}
		if err := store.Prune(dir, e.src.Pattern(), e.rel.File, o.keepOld); err != nil {
			failed[e.src.ID()] = "cleanup: " + err.Error()
			if !o.asJSON {
				gorich.Printf("[red]%s:[/] cleanup: %v\n", e.src.ID(), err)
			}
		}
	}
	p.Stop()

	if o.asJSON {
		b, _ := json.MarshalIndent(map[string]any{
			"updated": len(pending) - len(failed),
			"failed":  failed,
		}, "", "  ")
		fmt.Println(string(b))
	} else {
		gorich.Print("")
		if len(failed) == 0 {
			gorich.Printf("[green]%d iso(s) updated[/]\n", len(pending))
		} else {
			gorich.Printf("[yellow]%d updated, %d failed[/]\n", len(pending)-len(failed), len(failed))
		}
	}
	if len(failed) > 0 || anyError(ents) {
		return 1
	}
	return 0
}

type jsonRow struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Installed string `json:"installed,omitempty"`
	Latest    string `json:"latest,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

func printJSON(ents []entry) {
	rows := make([]jsonRow, 0, len(ents))
	for _, e := range ents {
		r := jsonRow{ID: e.src.ID(), Title: e.src.Title(), Status: e.status()}
		if e.hasCur {
			r.Installed = e.cur.Version
		}
		if e.err == nil {
			r.Latest, r.Size = e.rel.Version, e.rel.Size
		} else {
			r.Error = e.err.Error()
		}
		rows = append(rows, r)
	}
	b, _ := json.MarshalIndent(rows, "", "  ")
	fmt.Println(string(b))
}

func anyError(ents []entry) bool {
	for _, e := range ents {
		if e.err != nil {
			return true
		}
	}
	return false
}

func anyOutdated(ents []entry) bool {
	for _, e := range ents {
		if e.outdated() {
			return true
		}
	}
	return false
}

func isTTY() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func confirm(question string) bool {
	fmt.Printf("%s [y/N] ", question)
	var answer string
	_, _ = fmt.Scanln(&answer)
	return strings.HasPrefix(strings.ToLower(answer), "y")
}
