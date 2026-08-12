// Package cmd implements the taloswitch command line.
//
// the caller evals stdout of ctx/node, so those two keep it for shell code and
// send anything human to stderr.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	taloscfg "github.com/siderolabs/talos/pkg/machinery/client/config"
	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/picker"
	"github.com/import-shiburin/taloswitch/internal/session"
	"github.com/import-shiburin/taloswitch/internal/source"
)

var version = "dev"

var rootCmd = &cobra.Command{
	Use:   "taloswitch",
	Short: "Per-shell Talos context and node switching",
	Long: `taloswitch gives every terminal its own Talos context and node selection.

Switching writes a private talosconfig for the current shell and points
TALOSCONFIG at it, so a switch in one terminal leaves the others untouched and
~/.talos/config is never modified.

This requires the shell integration:

    # ~/.zshrc
    eval "$(taloswitch init zsh)"

which defines tsw (context) and tsn (nodes).`,
	SilenceUsage:  true,
	SilenceErrors: true,
	Version:       version,
}

func Execute() int {
	if err := rootCmd.Execute(); err != nil {
		// picker dismissed, not a failure; 130 = interrupted
		if errors.Is(err, picker.ErrAborted) {
			return 130
		}

		fmt.Fprintf(os.Stderr, "%s %v\n", paint(red, "taloswitch:"), err)

		if errors.Is(err, session.ErrNoShell) {
			fmt.Fprint(os.Stderr, noShellHelp())
		}

		return 1
	}

	return 0
}

func noShellHelp() string {
	return `
Switching TALOSCONFIG requires a shell function, because a child process cannot
change its parent's environment. Add one of these to your shell startup file:

    # ~/.zshrc
    eval "$(taloswitch init zsh)"

    # ~/.bashrc
    eval "$(taloswitch init bash)"

    # ~/.config/fish/config.fish
    taloswitch init fish | source

then restart the shell and use tsw / tsn.
`
}

// sweep before resolve: a recycled PID must not find a dead shell's files
func resolveSession() (*session.Session, error) {
	sess, err := session.Current()
	if err != nil {
		return nil, err
	}

	if _, err := session.GC(sess.ConfigPath); err != nil {
		fmt.Fprintf(os.Stderr, "%s could not clean stale sessions: %v\n", paint(yellow, "warning:"), err)
	}

	return sess, nil
}

func currentContext(merged *source.Merged, meta *session.Meta) string {
	if meta.Context == "" {
		meta.Context = merged.Config.Context
	}

	return meta.Context
}

func buildSessionConfig(merged *source.Merged, meta *session.Meta, context string) *taloscfg.Config {
	cfg := &taloscfg.Config{
		Context:  context,
		Contexts: make(map[string]*taloscfg.Context, len(merged.Config.Contexts)),
	}

	if meta.AllNodes == nil {
		meta.AllNodes = map[string][]string{}
	}

	for name, ctx := range merged.Config.Contexts {
		clone := *ctx

		if len(ctx.Nodes) > 0 {
			meta.AllNodes[name] = append([]string(nil), ctx.Nodes...)
		}

		if selected, ok := meta.Nodes[name]; ok && len(selected) > 0 {
			clone.Nodes = append([]string(nil), selected...)
		} else {
			clone.Nodes = append([]string(nil), ctx.Nodes...)
		}

		cfg.Contexts[name] = &clone
	}

	return cfg
}

func emitExport(w io.Writer, path string) {
	if isFish() {
		fmt.Fprintf(w, "set -gx %s %s\n", session.EnvTalos, quoteFish(path))

		return
	}

	fmt.Fprintf(w, "export %s=%s\n", session.EnvTalos, quotePOSIX(path))
}

func isFish() bool { return os.Getenv("TALOSWITCH_SHELL") == "fish" }

func quotePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// fish escapes backslash inside single quotes, POSIX does not
func quoteFish(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)

	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}

func guardStdout(cmd *cobra.Command) error {
	if !session.Active() {
		return session.ErrNoShell
	}

	if st, err := os.Stdout.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
		return fmt.Errorf(
			"refusing to print shell code to a terminal; use the tsw/tsn functions from `taloswitch init`, not `taloswitch %s`",
			cmd.Name(),
		)
	}

	return nil
}

const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	blue   = "\033[34m"
	cyan   = "\033[36m"
)

var colorEnabled = func() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}

	st, err := os.Stderr.Stat()

	return err == nil && st.Mode()&os.ModeCharDevice != 0
}()

func paint(color, s string) string {
	if !colorEnabled {
		return s
	}

	return color + s + reset
}
