// Package picker presents an interactive selection list.
//
// fzf when available: its preview pane is what makes the context list worth
// reading. a numbered prompt covers a bare machine.
//
// nothing here may print to stdout, which carries shell code the caller evals.
// fzf is usable only because it draws on /dev/tty.
package picker

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

var ErrAborted = errors.New("selection aborted")

type Item struct {
	Value   string
	Display string
}

type Options struct {
	Prompt string
	Header string
	// fzf command for the highlighted row; {1} is the item's Value
	Preview string
	Multi   bool
	Query   string
}

func Available() bool {
	_, err := exec.LookPath("fzf")

	return err == nil
}

func Pick(items []Item, opts Options) ([]string, error) {
	if len(items) == 0 {
		return nil, errors.New("nothing to choose from")
	}

	if Available() {
		return pickFzf(items, opts)
	}

	return pickFallback(items, opts)
}

func pickFzf(items []Item, opts Options) ([]string, error) {
	// tab-split: the preview gets the bare value, the user the decorated row
	var input strings.Builder

	for _, it := range items {
		fmt.Fprintf(&input, "%s\t%s\n", it.Value, it.Display)
	}

	args := []string{
		"--ansi",
		"--delimiter=\t",
		"--with-nth=2..",
		"--height=60%",
		"--layout=reverse",
		"--border",
		"--cycle",
		"--no-sort",
		"--prompt=" + opts.Prompt,
	}

	if opts.Header != "" {
		args = append(args, "--header="+opts.Header)
	}

	if opts.Query != "" {
		args = append(args, "--query="+opts.Query)
	}

	if opts.Preview != "" {
		args = append(args,
			"--preview="+opts.Preview,
			"--preview-window=right:58%:wrap",
		)
	}

	if opts.Multi {
		args = append(args, "--multi", "--marker=+")
	} else {
		args = append(args, "--no-multi")
	}

	cmd := exec.Command("fzf", args...)
	cmd.Stdin = strings.NewReader(input.String())
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		// fzf exits 130 on Ctrl-C/Esc and 1 when nothing matched.
		if errors.As(err, &exitErr) && (exitErr.ExitCode() == 130 || exitErr.ExitCode() == 1) {
			return nil, ErrAborted
		}

		return nil, fmt.Errorf("running fzf: %w", err)
	}

	var selected []string

	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}

		value, _, _ := strings.Cut(line, "\t")
		selected = append(selected, value)
	}

	if len(selected) == 0 {
		return nil, ErrAborted
	}

	return selected, nil
}

func pickFallback(items []Item, opts Options) ([]string, error) {
	// not stdin; it may be a pipe
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return nil, fmt.Errorf("fzf not found and no terminal available: %w", err)
	}

	defer tty.Close() //nolint:errcheck

	if opts.Header != "" {
		fmt.Fprintf(os.Stderr, "%s\n", opts.Header)
	}

	for i, it := range items {
		fmt.Fprintf(os.Stderr, "  %2d) %s\n", i+1, it.Display)
	}

	hint := "number"
	if opts.Multi {
		hint = "numbers, space-separated"
	}

	fmt.Fprintf(os.Stderr, "%s[%s, empty to cancel] ", opts.Prompt, hint)

	line, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil && line == "" {
		return nil, ErrAborted
	}

	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil, ErrAborted
	}

	if !opts.Multi && len(fields) > 1 {
		return nil, errors.New("only one selection allowed")
	}

	var selected []string

	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(items) {
			return nil, fmt.Errorf("invalid selection %q", f)
		}

		selected = append(selected, items[n-1].Value)
	}

	return selected, nil
}
