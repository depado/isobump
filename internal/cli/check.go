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
	"golang.org/x/term"
)

type entry struct {
	src    source.Source
	rel    source.Release
	err    error
	cur    store.Installed
	hasCur bool
}

// outdated means an installed image has a newer release. Missing sources are
// not updates: only `add` brings them in.
func (e entry) outdated() bool {
	return e.err == nil && e.hasCur && e.cur.Version != e.rel.Version
}

func (e entry) missing() bool {
	return e.err == nil && !e.hasCur
}

func (e entry) status() string {
	switch {
	case e.err != nil:
		return "error"
	case e.missing():
		return "missing"
	case e.outdated():
		return "update"
	default:
		return "up-to-date"
	}
}

// scanAll finds installed files for every source without touching the network.
func scanAll(srcs []source.Source, root string) []entry {
	ents := make([]entry, len(srcs))
	for i, s := range srcs {
		ents[i].src = s
		files, err := store.Scan(root, s.Pattern())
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

// resolveAll fetches metadata for the given entries concurrently. Downloads
// stay serial: they all write to the same disk.
func resolveAll(ctx context.Context, hc *source.Client, ents []entry) []entry {
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range ents {
		if ents[i].err != nil {
			continue // scan error, keep it
		}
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
	return ents
}

// installedOnly drops sources with no ISO on disk.
func installedOnly(ents []entry) []entry {
	out := make([]entry, 0, len(ents))
	for _, e := range ents {
		if e.hasCur || e.err != nil {
			out = append(out, e)
		}
	}
	return out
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
	case "missing":
		return "[dim]not installed[/]"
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
	if len(ents) == 0 {
		if asJSON {
			printJSON(ents)
		} else {
			gorich.Println("[dim]no ISOs installed, run `isobump add`[/]")
		}
		return 0
	}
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
			gorich.Println("\n[green]everything is up to date[/]")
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
			if nothingInstalled(ents) {
				gorich.Println("\n[dim]no ISOs installed, run `isobump add`[/]")
			} else {
				gorich.Println("\n[green]everything is up to date[/]")
			}
		}
		if anyError(ents) {
			return 1
		}
		return 0
	}

	if !o.asJSON {
		renderTable(pending)
		printErrors(ents)
		total := totalSize(pending)
		gorich.Printf("\n[bold]%d download(s)[/], [bold]%s[/] to transfer\n", len(pending), store.HumanSize(total))
	}
	if o.dryRun {
		if anyError(ents) {
			return 1
		}
		return 0
	}
	if !o.yes && isTTY() && !confirm("Proceed?") {
		gorich.Println("[dim]aborted[/]")
		return 0
	}
	if code := downloadAll(ctx, pending, o); code != 0 {
		return code
	}
	if anyError(ents) {
		return 1
	}
	return 0
}

// cmdAdd downloads a user-selected subset of the sources. pick is nil when the
// selection was already made with source IDs or --only.
func cmdAdd(ctx context.Context, ents []entry, o updateOpts, pick func([]entry) ([]int, error)) int {
	selected := ents
	if pick != nil {
		idx, err := pick(ents)
		if err != nil {
			gorich.Printf("[red]%v[/]\n", err)
			return 1
		}
		if len(idx) == 0 {
			gorich.Println("[dim]cancelled[/]")
			return 0
		}
		selected = make([]entry, 0, len(idx))
		for _, i := range idx {
			if i >= 0 && i < len(ents) {
				selected = append(selected, ents[i])
			}
		}
	}

	var pending []entry
	failed := map[string]string{}
	for _, e := range selected {
		switch {
		case e.err != nil:
			failed[e.src.ID()] = e.err.Error()
			if !o.asJSON {
				gorich.Printf("[red]%s:[/] %v\n", e.src.ID(), e.err)
			}
		case e.missing() || e.outdated():
			pending = append(pending, e)
		default:
			if !o.asJSON {
				gorich.Printf("[green]%s[/] is already up to date (%s)\n", e.src.Title(), e.cur.Version)
			}
		}
	}
	if len(pending) == 0 {
		if o.asJSON {
			printResult(0, failed)
		} else {
			gorich.Println("\n[green]nothing to download[/]")
		}
		if len(failed) > 0 {
			return 1
		}
		return 0
	}

	if !o.asJSON {
		renderTable(pending)
		gorich.Printf("\n[bold]%d download(s)[/], [bold]%s[/] to transfer\n", len(pending), store.HumanSize(totalSize(pending)))
	}
	if o.dryRun {
		if len(failed) > 0 {
			return 1
		}
		return 0
	}
	return downloadAll(ctx, pending, o)
}

func downloadAll(ctx context.Context, pending []entry, o updateOpts) int {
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
	var messages []string
	for _, e := range pending {
		// Update in place if the ISO already exists somewhere on the disk,
		// otherwise use the per-source directory.
		dir := filepath.Join(o.root, e.src.ID())
		if e.hasCur {
			dir = filepath.Dir(e.cur.Path)
		}
		if err := store.Download(ctx, hc, e.rel, dir, p); err != nil {
			failed[e.src.ID()] = err.Error()
			if !o.asJSON {
				messages = append(messages, fmt.Sprintf("[red]%s:[/] %v", e.src.ID(), err))
			}
			continue
		}
		if err := store.Prune(dir, e.src.Pattern(), e.rel.File, o.keepOld); err != nil {
			failed[e.src.ID()] = "cleanup: " + err.Error()
			if !o.asJSON {
				messages = append(messages, fmt.Sprintf("[red]%s:[/] cleanup: %v", e.src.ID(), err))
			}
		}
	}
	p.Stop()

	for _, msg := range messages {
		gorich.Println(msg)
	}

	if o.asJSON {
		printResult(len(pending)-len(failed), failed)
	} else {
		if len(failed) == 0 {
			gorich.Printf("[green]%d iso(s) updated[/]\n", len(pending))
		} else {
			gorich.Printf("[yellow]%d updated, %d failed[/]\n", len(pending)-len(failed), len(failed))
		}
	}
	if len(failed) > 0 {
		return 1
	}
	return 0
}

func printResult(updated int, failed map[string]string) {
	b, _ := json.MarshalIndent(map[string]any{
		"updated": updated,
		"failed":  failed,
	}, "", "  ")
	fmt.Println(string(b))
}

func totalSize(ents []entry) int64 {
	var total int64
	for _, e := range ents {
		total += e.rel.Size
	}
	return total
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

func nothingInstalled(ents []entry) bool {
	for _, e := range ents {
		if e.hasCur {
			return false
		}
	}
	return true
}

func isTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func confirm(question string) bool {
	fmt.Printf("%s [y/N] ", question)
	var answer string
	_, _ = fmt.Scanln(&answer)
	return strings.HasPrefix(strings.ToLower(answer), "y")
}
