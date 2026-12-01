package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrUsage reports that the command line was not valid. main can map it to
// a different exit code than runtime failures.
var ErrUsage = errors.New("usage error")

// ErrFindings reports that the run finished and found something. main maps
// it to its own exit code and prints nothing, because the report is already
// on stdout.
var ErrFindings = errors.New("findings reported")

// Run executes specter with the given arguments (without the program name).
// It takes its context and writers explicitly so tests can drive it without
// starting a process.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if len(args) == 0 {
		usage(stderr)
		return ErrUsage
	}

	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return nil
	case "plan":
		return planCmd(ctx, args[1:], stdout, stderr)
	case "run":
		return runCmd(ctx, args[1:], stdout, stderr)
	case "version", "--version":
		return versionCmd(stdout)
	default:
		fmt.Fprintf(stderr, "specter: unknown command %q\n", args[0])
		if s := suggest(args[0]); s != "" {
			fmt.Fprintf(stderr, "did you mean %q?\n", s)
		}
		fmt.Fprintln(stderr)
		usage(stderr)
		return ErrUsage
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: specter <command> [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  plan    read an OpenAPI spec and write a fuzz plan")
	fmt.Fprintln(w, "  run     execute a plan against a target (not implemented yet)")
	fmt.Fprintln(w, "  version show the specter version")
	fmt.Fprintln(w, "  help    show this message")
}
