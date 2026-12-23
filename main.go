// Command ci-queue-ledger reports queue time, run time, retries and upload step
// conclusions from exported GitHub Actions JSON files. It reads only the files
// named on the command line and never uses the network.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/cristiangirlea/ci-queue-ledger/internal/ledger"
)

// version is the release this source belongs to. CHANGELOG.md has the same one.
const version = "0.2.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the exit code: 0 for a report, 1 for unusable input or a failed
// write, 2 for incorrect usage. Without a command name it writes the original
// ledger report, so v0.1 command lines keep working.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "timing":
			return runTiming(args[1:], stdout, stderr)
		case "compare":
			return runCompare(args[1:], stdout, stderr)
		case "bottlenecks":
			return runBottlenecks(args[1:], stdout, stderr)
		case "version":
			return runVersion(args[1:], stdout, stderr)
		}
	}
	return runLedger(args, stdout, stderr)
}

func runLedger(args []string, stdout, stderr io.Writer) int {
	flags, format := newFlags("ci-queue-ledger", stderr,
		"ci-queue-ledger [flags] FILE.json [FILE.json ...]",
		"ci-queue-ledger timing [flags] FILE.json [FILE.json ...]",
		"ci-queue-ledger compare [flags] -before FILE.json -after FILE.json",
		"ci-queue-ledger bottlenecks [flags] FILE.json [FILE.json ...]",
		"ci-queue-ledger version")
	match := flags.String("upload-match", "upload", "case-insensitive text that identifies an upload step by name")
	if code, ok := parse(flags, args); !ok {
		return code
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return 2
	}
	if *match == "" {
		fmt.Fprintln(stderr, "error: -upload-match must not be empty")
		return 2
	}
	if !validFormat(*format, stderr) {
		return 2
	}
	in, err := readInput(flags.Args())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	report := in.Build(*match)
	return emit(report, *format, len(report.Issues), stdout, stderr)
}

func runTiming(args []string, stdout, stderr io.Writer) int {
	return runExport("timing", func(in *ledger.Input) (report, int) {
		r := in.Timing()
		return r, len(r.Issues)
	}, args, stdout, stderr)
}

func runBottlenecks(args []string, stdout, stderr io.Writer) int {
	return runExport("bottlenecks", func(in *ledger.Input) (report, int) {
		r := in.Bottlenecks()
		return r, len(r.Issues)
	}, args, stdout, stderr)
}

// runExport runs a command that takes one export and no flags of its own. The
// build function returns the report and its number of issues.
func runExport(name string, build func(*ledger.Input) (report, int), args []string, stdout, stderr io.Writer) int {
	flags, format := newFlags("ci-queue-ledger "+name, stderr,
		"ci-queue-ledger "+name+" [flags] FILE.json [FILE.json ...]")
	if code, ok := parse(flags, args); !ok {
		return code
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return 2
	}
	if !validFormat(*format, stderr) {
		return 2
	}
	in, err := readInput(flags.Args())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	r, issues := build(in)
	return emit(r, *format, issues, stdout, stderr)
}

func runCompare(args []string, stdout, stderr io.Writer) int {
	flags, format := newFlags("ci-queue-ledger compare", stderr,
		"ci-queue-ledger compare [flags] -before FILE.json -after FILE.json")
	var before, after []string
	flags.Func("before", "export `file` from before the change; repeat for more files", appendTo(&before))
	flags.Func("after", "export `file` from after the change; repeat for more files", appendTo(&after))
	if code, ok := parse(flags, args); !ok {
		return code
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q; name every file with -before or -after\n", flags.Arg(0))
		return 2
	}
	if len(before) == 0 || len(after) == 0 {
		fmt.Fprintln(stderr, "error: compare needs at least one -before file and one -after file")
		return 2
	}
	if !validFormat(*format, stderr) {
		return 2
	}
	beforeIn, err := readInput(before)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	afterIn, err := readInput(after)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	report := ledger.Compare(beforeIn, afterIn)
	return emit(report, *format, len(report.Before.Issues)+len(report.After.Issues), stdout, stderr)
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: ci-queue-ledger version")
		return 2
	}
	if _, err := fmt.Fprintln(stdout, "ci-queue-ledger", version); err != nil {
		fmt.Fprintf(stderr, "error: writing output: %v\n", err)
		return 1
	}
	return 0
}

func newFlags(name string, stderr io.Writer, usage ...string) (*flag.FlagSet, *string) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		for i, line := range usage {
			prefix := "usage: "
			if i > 0 {
				prefix = "       "
			}
			fmt.Fprintln(stderr, prefix+line)
		}
		flags.PrintDefaults()
	}
	return flags, flags.String("format", "table", "output format: table, json or csv")
}

// parse reports whether to continue, and the exit code if not.
func parse(flags *flag.FlagSet, args []string) (int, bool) {
	err := flags.Parse(args)
	switch {
	case err == nil:
		return 0, true
	case errors.Is(err, flag.ErrHelp):
		return 0, false
	}
	return 2, false
}

func appendTo(list *[]string) func(string) error {
	return func(value string) error {
		if value == "" {
			return errors.New("file name is empty")
		}
		*list = append(*list, value)
		return nil
	}
}

func validFormat(format string, stderr io.Writer) bool {
	switch format {
	case "table", "json", "csv":
		return true
	}
	fmt.Fprintf(stderr, "error: unknown format %q\n", format)
	return false
}

func readInput(paths []string) (*ledger.Input, error) {
	in := &ledger.Input{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := in.Add(data); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return in, nil
}

type report interface {
	WriteTable(io.Writer) error
	WriteJSON(io.Writer) error
	WriteCSV(io.Writer) error
}

func emit(r report, format string, issues int, stdout, stderr io.Writer) int {
	write := r.WriteTable
	switch format {
	case "json":
		write = r.WriteJSON
	case "csv":
		write = r.WriteCSV
	}
	if err := write(stdout); err != nil {
		fmt.Fprintf(stderr, "error: writing output: %v\n", err)
		return 1
	}
	if issues > 0 && format == "csv" {
		fmt.Fprintf(stderr, "note: %d metadata issue(s) not shown in CSV; use -format json or table\n", issues)
	}
	return 0
}
