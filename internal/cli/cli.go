package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/depado/isobump/internal/source"
)

const usage = `isobump - keep a directory of bootable ISOs current

Usage:
  isobump <list|check|update> [flags] [source...]

Commands:
  list     show installed and latest versions
  check    same as list, exit 2 when an update is available
  update   download and replace outdated ISOs

Flags:
  -d, --dir PATH        directory holding the ISOs (default $ISOBUMP_DIR)
      --only a,b        restrict to these source IDs
      --skip a,b        exclude these source IDs
      --ubuntu-series S pin Ubuntu to a series, e.g. 26.04 (default: newest LTS)
      --debian-flavor F netinst (default) or dvd
  -y, --yes             do not ask for confirmation
      --keep-old        keep the previous ISO instead of deleting it
  -n, --dry-run         resolve and report, download nothing
      --json            machine-readable output

Sources: %s
`

type options struct {
	dir string
	source.Options
}

// Run parses arguments and executes one command. It returns the process exit code.
func Run(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("isobump", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, sourceIDs()) }

	var (
		o            options
		only, skip   string
		yes, keepOld bool
		dryRun, json bool
	)
	fs.StringVar(&o.dir, "d", "", "directory holding the ISOs")
	fs.StringVar(&o.dir, "dir", "", "directory holding the ISOs")
	fs.StringVar(&o.UbuntuSeries, "ubuntu-series", "", "pin Ubuntu to a series")
	fs.StringVar(&o.DebianFlavor, "debian-flavor", "netinst", "netinst or dvd")
	fs.StringVar(&only, "only", "", "restrict to these source IDs")
	fs.StringVar(&skip, "skip", "", "exclude these source IDs")
	fs.BoolVar(&yes, "y", false, "do not ask for confirmation")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.BoolVar(&keepOld, "keep-old", false, "keep the previous ISO")
	fs.BoolVar(&dryRun, "dry-run", false, "change nothing")
	fs.BoolVar(&dryRun, "n", false, "change nothing")
	fs.BoolVar(&json, "json", false, "machine-readable output")

	// A command may come before or after the flags.
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if cmd == "" {
		if len(rest) == 0 {
			fs.Usage()
			return 2
		}
		cmd, rest = rest[0], rest[1:]
	}

	if o.dir == "" {
		o.dir = os.Getenv("ISOBUMP_DIR")
	}
	if o.dir == "" {
		fmt.Fprintln(os.Stderr, "error: --dir is required (or set ISOBUMP_DIR)")
		return 2
	}
	if st, err := os.Stat(o.dir); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "error: %s is not a directory\n", o.dir)
		return 2
	}
	if o.DebianFlavor != "netinst" && o.DebianFlavor != "dvd" {
		fmt.Fprintf(os.Stderr, "error: --debian-flavor must be netinst or dvd\n")
		return 2
	}

	hc := source.NewClient()
	srcs, err := selectSources(source.All(hc, o.Options), splitList(only), splitList(skip), rest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	ents := resolveAll(ctx, hc, srcs, o.dir)

	switch cmd {
	case "list":
		return cmdList(ctx, ents, json)
	case "check":
		return cmdCheck(ctx, ents, json)
	case "update":
		return cmdUpdate(ctx, ents, updateOpts{
			root: o.dir, yes: yes, keepOld: keepOld, dryRun: dryRun, asJSON: json,
		})
	default:
		fmt.Fprintf(os.Stderr, "error: unknown command %q\n", cmd)
		return 2
	}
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
