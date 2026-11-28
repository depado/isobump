package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/depado/gorich"
	"github.com/depado/gorich/console"
	"github.com/depado/gorich/table"
	"github.com/depado/isobump/internal/store"
)

// pickNumbered shows the sources with a 1-based index and reads a selection.
// An empty answer cancels.
func pickNumbered(ents []entry) ([]int, error) {
	renderSelectable(ents)
	in := bufio.NewReader(os.Stdin)
	for {
		gorich.Print("\n[bold]Select images[/] [dim](e.g. 1,3,5 or all, empty to cancel)[/]")
		fmt.Print("> ")
		line, err := in.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			if err == io.EOF {
				return nil, nil
			}
			return nil, err
		}
		idx, perr := parseSelection(line, len(ents))
		if perr == nil {
			return idx, nil
		}
		gorich.Printf("[red]%v[/]\n", perr)
	}
}

func parseSelection(s string, n int) ([]int, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return nil, nil
	}
	if s == "all" {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		v, err := strconv.Atoi(p)
		if err != nil || v < 1 || v > n {
			return nil, fmt.Errorf("invalid selection %q, expected 1-%d", p, n)
		}
		if !seen[v-1] {
			seen[v-1] = true
			out = append(out, v-1)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no selection")
	}
	return out, nil
}

func renderSelectable(ents []entry) {
	tbl := table.NewTable("#", "OS", "Installed", "Latest", "Size")
	for i, e := range ents {
		current, latest, size := "-", "-", "-"
		if e.hasCur {
			current = e.cur.Version
		}
		if e.err == nil {
			latest = e.rel.Version
			size = store.HumanSize(e.rel.Size)
		}
		tbl.AddRow(fmt.Sprintf("[bold]%d[/]", i+1), "[bold]"+e.src.Title()+"[/]", current, latest, size)
	}
	console.New().Render(tbl)
}
