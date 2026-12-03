package openapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/console"
)

// generate is the openapi:generate command. It implements Laravel's
// Command, and the flags that Flags declares are its only state.
//
// The flags are read in this order of precedence: --strict fails before
// anything is written, --undocumented then --stdout write no file, and
// --check compares the file where a plain run would write it.
type generate struct {
	pkg *Package

	// output is --output: the file to write or check, in place of
	// Options.Output. A relative path is relative to the application's
	// root.
	output string
	// stdout is --stdout: the document is printed and no file is written.
	stdout bool
	// check is --check: nothing is written, and the command fails unless
	// the file on disk is byte for byte the generated document.
	check bool
	// strict is --strict: the command fails when the report has warnings.
	// Notes, the generator's advisory warnings, don't count.
	strict bool

	// undocumented is --undocumented: the handlers without a summary are
	// listed on standard error and no file is written.
	undocumented bool
}

// Name returns the name the command is run by.
func (cmd *generate) Name() string { return "openapi:generate" }

// Description returns the line that the application's command list shows.
func (cmd *generate) Description() string {
	return "Write the API's OpenAPI document from its routes and handlers"
}

// Flags declares the command's flags, each false or empty by default.
func (cmd *generate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.output, "output", "", "Write the document to this `path` instead of the package's Output")
	flags.BoolVar(&cmd.stdout, "stdout", false, "Print the document instead of writing it")
	flags.BoolVar(&cmd.check, "check", false, "Write nothing, and fail if the document on disk is out of date")
	flags.BoolVar(&cmd.strict, "strict", false, "Fail if any part of the API couldn't be read from the source")
	flags.BoolVar(&cmd.undocumented, "undocumented", false, "List the handlers that have no summary, and write nothing")
}

// Run generates the document from the source in the application's root
// and writes it to Options.Output, or does what the flags ask instead.
//
// The warnings, the notes, and the count of operations without a summary
// go to standard error, so that --stdout prints the document alone. Run
// returns an error, which makes the command exit 1, when the source can't
// be read, when --strict is set and there are warnings, when --check is
// set and the file is missing or out of date, or when the file can't be
// written. What --strict and --check refuse is an answer and not a fault:
// that error is a [console.ExitError], which Laravel prints and doesn't
// report.
func (cmd *generate) Run(ctx context.Context, c *console.Console) error {
	root, err := filepath.Abs(config.From(ctx).App.BasePath)
	if err != nil {
		return fmt.Errorf("openapi: finding the application's root: %w", err)
	}
	settings := cmd.pkg.settings.Load()
	if settings == nil {
		return errNotInstalled
	}

	report, err := cmd.pkg.Report(root)
	if err != nil {
		return err
	}
	document, warnings := report.Document, report.Warnings
	for _, warning := range warnings {
		c.Warn(warning)
	}
	for _, note := range report.notes {
		c.Warn(note)
	}
	// The count goes to standard error, so that --stdout prints the
	// document alone.
	if missing := report.Operations - report.Summarized; missing > 0 {
		hint := ": --undocumented lists their handlers"
		if cmd.undocumented {
			hint = ":"
		}
		fmt.Fprintf(c.Stderr(), "%d of %d operations have no summary%s\n", missing, report.Operations, hint)
		if cmd.undocumented {
			for _, handler := range report.Undocumented {
				fmt.Fprintf(c.Stderr(), "  %s\n", handler)
			}
		}
	} else if cmd.undocumented {
		fmt.Fprintf(c.Stderr(), "All %d operations have a summary.\n", report.Operations)
	}
	if cmd.strict && len(warnings) > 0 {
		parts := "parts"
		if len(warnings) == 1 {
			parts = "part"
		}

		return refusal("openapi: %d %s of the API couldn't be read from the source, and --strict allows none", len(warnings), parts)
	}

	// --undocumented is a report on the source: it leaves the document
	// alone.
	if cmd.undocumented {
		return nil
	}

	if cmd.stdout {
		_, err := c.Stdout().Write(document)

		return err
	}

	path := cmd.output
	if path == "" {
		path = settings.Output
	}
	shown := path
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}

	if cmd.check {
		current, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return refusal("openapi: %s doesn't exist: run openapi:generate and commit it", shown)
		}
		if err != nil {
			return fmt.Errorf("openapi: reading %s: %w", shown, err)
		}
		if bytes.Equal(current, document) {
			c.Successf("%s is up to date.", shown)

			return nil
		}
		c.Line(firstDifference(current, document))

		return refusal("openapi: %s is out of date: run openapi:generate and commit it", shown)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("openapi: creating the directory of %s: %w", shown, err)
	}
	if err := replaceFile(path, document); err != nil {
		return fmt.Errorf("openapi: writing %s: %w", shown, err)
	}
	c.Successf("Wrote %s.", shown)

	return nil
}

// replaceFile makes content the whole of the file at path, in one step:
// it writes a file beside it and renames that over it. A write that fails
// leaves the file that was there, where writing in place would have
// emptied it first, and a request for the document never reads half of
// one.
//
// The file keeps its mode, and a new one is 0644 less the umask. A path
// that is a link stays one, and the file it points to is replaced.
func replaceFile(path string, content []byte) (err error) {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	previous, statErr := os.Stat(path)

	// The name is one that nothing else has, and it starts with a dot, so
	// that a file left by a run that was killed isn't taken for a
	// document.
	beside := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"."+rand.Text()+".tmp")
	file, err := os.OpenFile(beside, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = os.Remove(beside)
		}
	}()

	if statErr == nil {
		if err := file.Chmod(previous.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err := file.Write(content); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	return os.Rename(beside, path)
}

// refusal returns the error of a run that did its work and found the
// answer to be no, as --check does for a stale document. Laravel prints
// the message and exits 1, as it does for any error, and doesn't log it
// or send it to the application's Errors.Report as a failure.
func refusal(format string, args ...any) error {
	return &console.ExitError{Code: 1, Err: fmt.Errorf(format, args...)}
}

// firstDifference shows where the document on disk first differs from the
// generated one: the number of the first line that differs, the two lines
// before it, and up to three lines of each from there, marked - for the
// file's and + for the generated ones. It is a pointer to what changed in
// the source and not a full diff.
func firstDifference(current, generated []byte) string {
	old, updated := strings.Split(string(current), "\n"), strings.Split(string(generated), "\n")
	at := 0
	for at < len(old) && at < len(updated) && old[at] == updated[at] {
		at++
	}

	var out strings.Builder
	fmt.Fprintf(&out, "The first difference is at line %d:\n", at+1)
	for i := max(at-2, 0); i < at; i++ {
		fmt.Fprintf(&out, "  %s\n", old[i])
	}
	for i := at; i < min(at+3, len(old)); i++ {
		fmt.Fprintf(&out, "- %s\n", old[i])
	}
	for i := at; i < min(at+3, len(updated)); i++ {
		fmt.Fprintf(&out, "+ %s\n", updated[i])
	}

	return strings.TrimRight(out.String(), "\n")
}
