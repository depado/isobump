package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/depado/isobump/internal/source"
	"github.com/depado/isobump/internal/version"
)

const usage = `isobump - keep a directory of bootable ISOs current

Usage:
  isobump <command> <directory> [flags] [source...]
  isobump version

Commands:
  list     show installed and latest versions
  check    same as list, exit 2 when an update is available
  add      pick images to download from all sources
  update   download and replace outdated ISOs
  version  print build, version and build date

Flags:
      --only a,b        restrict to these source IDs
      --skip a,b        exclude these source IDs
      --ubuntu-series S pin Ubuntu to a series, e.g. 26.04 (default: newest LTS)
  -y, --yes             do not ask for confirmation
      --keep-old        keep the previous ISO instead of deleting it
  -n, --dry-run         resolve and report, download nothing
      --json            machine-readable output

Examples:
  isobump list /media/you/VENTOY
  isobump update /media/you/VENTOY -y
  isobump add /media/you/VENTOY
  isobump version

Sources: %s
`

// Run parses arguments and executes one command. It returns the process exit code.
func Run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("isobump", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, sourceIDs()) }

	var (
		srcOpts      source.Options
		only, skip   string
		yes, keepOld bool
		dryRun, json bool
	)
	fs.StringVar(&srcOpts.UbuntuSeries, "ubuntu-series", "", "pin Ubuntu to a series")
	fs.StringVar(&only, "only", "", "restrict to these source IDs")
	fs.StringVar(&skip, "skip", "", "exclude these source IDs")
	fs.BoolVar(&yes, "y", false, "do not ask for confirmation")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.BoolVar(&keepOld, "keep-old", false, "keep the previous ISO")
	fs.BoolVar(&dryRun, "dry-run", false, "change nothing")
	fs.BoolVar(&dryRun, "n", false, "change nothing")
	fs.BoolVar(&json, "json", false, "machine-readable output")

	// Every command is `isobump <command> <directory> [flags] [source...]`;
	// version is the only one without a directory.
	if len(args) == 0 {
		fs.Usage()
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		fs.Usage()
		return 0
	}
	cmd := args[0]
	if !isCommand(cmd) {
		fmt.Fprintf(os.Stderr, "error: unknown command %q\n\n", cmd)
		fs.Usage()
		return 2
	}
	args = args[1:]
	if cmd == "version" {
		if len(args) > 0 {
			fmt.Fprintln(os.Stderr, "error: version takes no arguments")
			return 2
		}
		fmt.Println(version.String())
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "error: %s needs a directory\n\n", cmd)
		fs.Usage()
		return 2
	}
	dir := args[0]
	if strings.HasPrefix(dir, "-") {
		fmt.Fprintf(os.Stderr, "error: directory must follow the command (got %q)\n\n", dir)
		fs.Usage()
		return 2
	}
	args = args[1:]

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := fs.Args()

	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "error: %s is not a directory\n", dir)
		return 2
	}
	hc := source.NewClient()
	srcs, err := selectSources(source.All(hc, srcOpts), splitList(only), splitList(skip), rest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	opts := updateOpts{root: dir, yes: yes, keepOld: keepOld, dryRun: dryRun, asJSON: json}
	pick := func(e []entry) ([]int, error) { return pickImages(ctx, e) }
	scanned := scanAll(srcs, dir)

	switch cmd {
	case "list":
		return cmdList(ctx, resolveAll(ctx, hc, scanned), json)
	case "check":
		// Only images that are actually on disk are checked; missing sources
		// are not network calls and not table rows.
		return cmdCheck(ctx, resolveAll(ctx, hc, installedOnly(scanned)), json)
	case "add":
		ents := resolveAll(ctx, hc, scanned)
		if len(rest) > 0 || only != "" {
			return cmdAdd(ctx, ents, opts, nil)
		}
		if !isTTY() {
			fmt.Fprintln(os.Stderr, "error: `add` needs a terminal; pass source IDs or --only")
			return 2
		}
		return cmdAdd(ctx, ents, opts, pick)
	case "update":
		// `update` only refreshes what is already there; a fresh directory goes
		// through the picker instead of bulk-downloading every source.
		if nothingInstalled(scanned) {
			if len(rest) > 0 || only != "" {
				fmt.Fprintln(os.Stderr, "error: nothing installed; use `isobump add` to download sources")
				return 2
			}
			if !isTTY() || yes {
				fmt.Fprintln(os.Stderr, "error: no ISOs installed; run `isobump add` in a terminal")
				return 2
			}
			return cmdAdd(ctx, resolveAll(ctx, hc, scanned), opts, pick)
		}
		return cmdUpdate(ctx, resolveAll(ctx, hc, installedOnly(scanned)), opts)
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q\n", cmd)
		return 2
	}
}

func isCommand(s string) bool {
	switch s {
	case "list", "check", "add", "update", "version":
		return true
	}
	return false
}

func sourceIDs() string {
	var ids []string
	for _, s := range source.All(source.NewClient(), source.Options{}) {
		ids = append(ids, s.ID())
	}
	return strings.Join(ids, ", ")
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func selectSources(srcs []source.Source, only, skip, names []string) ([]source.Source, error) {
	known := map[string]bool{}
	for _, s := range srcs {
		known[s.ID()] = true
	}
	wanted := map[string]bool{}
	for _, n := range names {
		if !known[n] {
			return nil, fmt.Errorf("unknown source %q (known: %s)", n, strings.Join(keys(known), ", "))
		}
		wanted[n] = true
	}
	for _, list := range [][]string{only, skip} {
		for _, n := range list {
			if !known[n] {
				return nil, fmt.Errorf("unknown source %q (known: %s)", n, strings.Join(keys(known), ", "))
			}
		}
	}

	var out []source.Source
	for _, s := range srcs {
		id := s.ID()
		if len(wanted) > 0 && !wanted[id] {
			continue
		}
		if len(only) > 0 && !slicesContains(only, id) {
			continue
		}
		if slicesContains(skip, id) {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, errors.New("no sources selected")
	}
	return out, nil
}

func slicesContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
