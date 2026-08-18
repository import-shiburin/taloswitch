// Package picker presents an interactive selection list.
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

// Action closes the picker to do something to the highlighted item instead of
// choosing it.
type Action struct {
	Key string // fzf binding, e.g. "ctrl-x"
	// typed before the number in the numbered prompt
	Word  string
	Label string
}

type Options struct {
	Prompt string
	Header string
	// fzf command for the highlighted row; {1} is the item's Value
	Preview string
	Multi   bool
	Query   string
	Actions []Action
}

type Selection struct {
	Values []string
	// Action.Key that closed the picker; empty when it was ENTER
	Action string
	Query  string
}

func Available() bool {
	_, err := exec.LookPath("fzf")

	return err == nil
}

func Pick(items []Item, opts Options) (Selection, error) {
	if len(items) == 0 {
		return Selection{}, errors.New("nothing to choose from")
	}

	if Available() {
		return pickFzf(items, opts)
	}

	return pickFallback(items, opts)
}

// Confirm asks a yes/no question, defaulting to no.
func Confirm(question string) (bool, error) {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false, fmt.Errorf("no terminal available to confirm on: %w", err)
	}

	defer tty.Close() //nolint:errcheck

	fmt.Fprintf(os.Stderr, "%s [y/N] ", question)

	line, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil && line == "" {
		// EOF leaves the cursor on the prompt
		fmt.Fprintln(os.Stderr)

		return false, nil
	}

	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func pickFzf(items []Item, opts Options) (Selection, error) {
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

	if head := header(opts, func(a Action) string { return a.Key }); head != "" {
		args = append(args, "--header="+head)
	}

	if opts.Query != "" {
		args = append(args, "--query="+opts.Query)
	}

	if len(opts.Actions) > 0 {
		keys := make([]string, 0, len(opts.Actions))
		for _, a := range opts.Actions {
			keys = append(keys, a.Key)
		}

		args = append(args, "--expect="+strings.Join(keys, ","), "--print-query")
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
			return Selection{}, ErrAborted
		}

		return Selection{}, fmt.Errorf("running fzf: %w", err)
	}

	return parseFzf(string(out), len(opts.Actions) > 0)
}

// with --print-query fzf prints the query first and, with --expect, the key
// after it; the key line is empty when ENTER closed the picker
func parseFzf(out string, expect bool) (Selection, error) {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")

	var sel Selection

	if expect {
		if len(lines) < 2 {
			return Selection{}, ErrAborted
		}

		sel.Query, sel.Action, lines = lines[0], lines[1], lines[2:]
	}

	for _, line := range lines {
		if line == "" {
			continue
		}

		value, _, _ := strings.Cut(line, "\t")
		sel.Values = append(sel.Values, value)
	}

	// an action taken on a query that matches nothing has no item to act on
	if len(sel.Values) == 0 {
		return Selection{}, ErrAborted
	}

	return sel, nil
}

func pickFallback(items []Item, opts Options) (Selection, error) {
	// not stdin; it may be a pipe
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return Selection{}, fmt.Errorf("fzf not found and no terminal available: %w", err)
	}

	defer tty.Close() //nolint:errcheck

	if head := header(opts, func(a Action) string { return a.Word + " <n>" }); head != "" {
		fmt.Fprintf(os.Stderr, "%s\n", head)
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
		return Selection{}, ErrAborted
	}

	fields := strings.Fields(line)
	if len(fields) == 0 {
		return Selection{}, ErrAborted
	}

	var sel Selection

	// "d 3" asks for the action rather than the selection
	for _, a := range opts.Actions {
		if !strings.EqualFold(fields[0], a.Word) {
			continue
		}

		sel, fields = Selection{Action: a.Key}, fields[1:]

		if len(fields) == 0 {
			return Selection{}, fmt.Errorf("%s which one? %s takes an item number, as in %q",
				a.Label, a.Word, a.Word+" 1")
		}

		if len(fields) > 1 {
			return Selection{}, fmt.Errorf("%s takes one item at a time", a.Label)
		}

		break
	}

	if sel.Action == "" && !opts.Multi && len(fields) > 1 {
		return Selection{}, errors.New("only one selection allowed")
	}

	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(items) {
			return Selection{}, fmt.Errorf("invalid selection %q", f)
		}

		sel.Values = append(sel.Values, items[n-1].Value)
	}

	return sel, nil
}

// reach renders how an action is triggered, which differs per picker
func header(opts Options, reach func(Action) string) string {
	if len(opts.Actions) == 0 {
		return opts.Header
	}

	hints := make([]string, 0, len(opts.Actions))
	for _, a := range opts.Actions {
		hints = append(hints, fmt.Sprintf("%s to %s", reach(a), a.Label))
	}

	hint := strings.Join(hints, ", ")
	if opts.Header == "" {
		return hint
	}

	return opts.Header + " — " + hint
}
