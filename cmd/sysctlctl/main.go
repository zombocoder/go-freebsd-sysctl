// Command sysctlctl is a diagnostic client of go-freebsd-sysctl. It is a
// thin layer over the library's public API: every subcommand maps to one
// call, and --json prints the library's own JSON forms.
//
//	sysctlctl get [--json] NAME...
//	sysctlctl describe [--json] NAME...
//	sysctlctl list [--json] [--skipped] [--nodes] [PREFIX]
//	sysctlctl snapshot --names FILE|-
//	sysctlctl apply --file FILE|- (--dry-run | --apply) [--verify] [--rollback]
//	                [--allow-opaque] [--allow-non-reversible]
//	sysctlctl export NAME...
//
// apply reads a JSON array of changes:
//
//	[{"name": "kern.maxfiles", "value": {"kind": "int", "int": 200000}}]
//
// and does nothing unless --dry-run or --apply is given.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/zombocoder/go-freebsd-sysctl"
)

const usage = `usage:
  sysctlctl get [--json] NAME...
  sysctlctl describe [--json] NAME...
  sysctlctl list [--json] [--skipped] [--nodes] [PREFIX]
  sysctlctl snapshot --names FILE|-
  sysctlctl apply --file FILE|- (--dry-run | --apply) [--verify] [--rollback]
                  [--allow-opaque] [--allow-non-reversible]
  sysctlctl export NAME...
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sysctlctl:", err)
		if errors.Is(err, errUsage) {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errUsage = errors.New("bad usage")

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	c, err := sysctl.New()
	if err != nil {
		return err
	}
	defer c.Close()
	return dispatch(ctx, c, args, stdin, stdout)
}

func dispatch(ctx context.Context, c *sysctl.Client, args []string, stdin io.Reader, stdout io.Writer) error {
	cmd, rest := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "print JSON")
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")

	switch cmd {
	case "get":
		if err := fs.Parse(rest); err != nil || fs.NArg() == 0 {
			return errUsage
		}
		type item struct {
			Name  string       `json:"name"`
			Value sysctl.Value `json:"value"`
		}
		var items []item
		var firstErr error
		for _, name := range fs.Args() {
			v, err := c.Get(ctx, name)
			if err != nil {
				fmt.Fprintln(os.Stderr, "sysctlctl:", err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if *asJSON {
				items = append(items, item{name, v})
			} else {
				fmt.Fprintf(stdout, "%s: %s\n", name, v)
			}
		}
		if *asJSON {
			if err := enc.Encode(items); err != nil {
				return err
			}
		}
		return firstErr

	case "describe":
		if err := fs.Parse(rest); err != nil || fs.NArg() == 0 {
			return errUsage
		}
		var mds []sysctl.Metadata
		var firstErr error
		for _, name := range fs.Args() {
			md, err := c.Describe(ctx, name)
			if err != nil {
				fmt.Fprintln(os.Stderr, "sysctlctl:", err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			mds = append(mds, md)
		}
		if *asJSON {
			if err := enc.Encode(mds); err != nil {
				return err
			}
			return firstErr
		}
		for _, md := range mds {
			fmt.Fprintf(stdout, "%s\n  kind: %s  format: %s  mib: %v\n  flags: %s\n  description: %s\n",
				md.Name, md.Kind, md.Format, md.MIB, flagWords(md.Flags), md.Description)
		}
		return firstErr

	case "list":
		skipped := fs.Bool("skipped", false, "include CTLFLAG_SKIP nodes")
		nodes := fs.Bool("nodes", false, "include interior nodes")
		if err := fs.Parse(rest); err != nil || fs.NArg() > 1 {
			return errUsage
		}
		mds, err := c.ListWith(ctx, fs.Arg(0), sysctl.ListOptions{IncludeSkipped: *skipped, IncludeNodes: *nodes})
		if *asJSON {
			if jerr := enc.Encode(mds); jerr != nil {
				return jerr
			}
		} else {
			for _, md := range mds {
				fmt.Fprintf(stdout, "%-50s %-7s %s\n", md.Name, md.Kind, flagWords(md.Flags))
			}
		}
		return err

	case "snapshot":
		namesFile := fs.String("names", "", "JSON array of names, or - for stdin")
		if err := fs.Parse(rest); err != nil || *namesFile == "" || fs.NArg() != 0 {
			return errUsage
		}
		var names []string
		if err := readJSON(*namesFile, stdin, &names); err != nil {
			return err
		}
		s, err := c.Snapshot(ctx, names)
		if err != nil {
			return err
		}
		return enc.Encode(s)

	case "apply":
		file := fs.String("file", "", "JSON array of changes, or - for stdin")
		dry := fs.Bool("dry-run", false, "validate and show the plan; write nothing")
		apply := fs.Bool("apply", false, "write the changes")
		verify := fs.Bool("verify", false, "read each value back after writing")
		rollback := fs.Bool("rollback", false, "restore written values if a later change fails")
		opaque := fs.Bool("allow-opaque", false, "allow writes to opaque nodes")
		nonrev := fs.Bool("allow-non-reversible", false, "allow action/additive writes")
		if err := fs.Parse(rest); err != nil || *file == "" || fs.NArg() != 0 || *dry == *apply {
			return errUsage
		}
		var changes []sysctl.Change
		if err := readJSON(*file, stdin, &changes); err != nil {
			return err
		}
		res, err := c.Apply(ctx, changes, sysctl.ApplyOptions{
			DryRun: *dry, Verify: *verify, RollbackOnError: *rollback,
			AllowOpaqueWrite: *opaque, AllowNonReversible: *nonrev,
		})
		if jerr := enc.Encode(res); jerr != nil {
			return jerr
		}
		return err

	case "export":
		if err := fs.Parse(rest); err != nil || fs.NArg() == 0 {
			return errUsage
		}
		out, skips, err := c.ExportConf(ctx, fs.Args())
		if err != nil {
			return err
		}
		if _, err := stdout.Write(out); err != nil {
			return err
		}
		for _, s := range skips {
			fmt.Fprintf(os.Stderr, "# skipped %s: %s\n", s.Name, s.Reason)
		}
		return nil
	}
	return errUsage
}

func readJSON(path string, stdin io.Reader, v any) error {
	var r io.Reader = stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	dec := json.NewDecoder(io.LimitReader(r, 16<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func flagWords(f sysctl.Flags) string {
	var w []string
	if f.Readable() {
		w = append(w, "rd")
	}
	if f.Writable() {
		w = append(w, "wr")
	}
	if f.Tunable() {
		w = append(w, "tun")
	}
	if f&sysctl.FlagSkip != 0 {
		w = append(w, "skip")
	}
	if f&sysctl.FlagVnet != 0 {
		w = append(w, "vnet")
	}
	if f&sysctl.FlagStats != 0 {
		w = append(w, "stats")
	}
	if f&sysctl.FlagDynamic != 0 {
		w = append(w, "dyn")
	}
	if lvl, ok := f.SecureLevel(); ok {
		w = append(w, fmt.Sprintf("secure>%d", lvl))
	}
	return strings.Join(w, ",")
}
