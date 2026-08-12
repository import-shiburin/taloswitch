package cmd

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/certinfo"
	"github.com/import-shiburin/taloswitch/internal/session"
	"github.com/import-shiburin/taloswitch/internal/source"
)

// talos issues certs for ~1y by default
const expiryWarning = 30 * 24 * time.Hour

var now = time.Now

var listCmd = &cobra.Command{
	Use:     "list",
	Short:   "List every discovered context",
	Aliases: []string{"ls"},
	Args:    cobra.NoArgs,
	RunE:    runList,
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show this shell's context, nodes and session file",
	Args:  cobra.NoArgs,
	RunE:  runStatus,
}

var gcCmd = &cobra.Command{
	Use:   "gc",
	Short: "Remove session files left behind by exited shells",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		n, err := session.GC("")
		if err != nil {
			return err
		}

		fmt.Fprintf(cmd.OutOrStdout(), "reclaimed %d session(s)\n", n)

		return nil
	},
}

func init() {
	rootCmd.AddCommand(listCmd, statusCmd, gcCmd)
}

func runList(cmd *cobra.Command, args []string) error {
	merged, err := source.Load()
	if err != nil {
		return err
	}

	current := merged.Config.Context

	if sess, err := session.Current(); err == nil && sess.Meta.Context != "" {
		current = sess.Meta.Context
	}

	out := cmd.OutOrStdout()
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	fmt.Fprintln(w, "\tCONTEXT\tENDPOINT\tNODES\tCERT\tSOURCE")

	for _, name := range merged.Names() {
		ctx := merged.Context(name)

		marker := ""
		if name == current {
			marker = paint(green, "*")
		}

		endpoint := "-"
		if len(ctx.Endpoints) > 0 {
			endpoint = ctx.Endpoints[0]

			if extra := len(ctx.Endpoints) - 1; extra > 0 {
				endpoint += fmt.Sprintf(" +%d", extra)
			}
		}

		origin := merged.Origins[name]

		src := "primary"
		if !origin.Primary {
			src = origin.Path
		}

		if origin.Renamed() {
			src += fmt.Sprintf(" (as %s)", origin.Original)
		}

		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n",
			marker, name, endpoint, len(ctx.Nodes), certColumn(ctx.Crt), src)
	}

	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Fprintf(out, "\n%d context(s) from %d file(s)\n", len(merged.Config.Contexts), len(merged.Paths))

	return nil
}

func certColumn(crt string) string {
	info, err := certinfo.Parse(crt)
	if err != nil {
		if errors.Is(err, certinfo.ErrNoCertificate) {
			return "-"
		}

		return paint(red, "invalid")
	}

	remaining := info.Remaining(now())

	switch {
	case remaining <= 0:
		return paint(red, "EXPIRED")
	case remaining < expiryWarning:
		return paint(yellow, info.NotAfter.Format("2006-01-02"))
	default:
		return info.NotAfter.Format("2006-01-02")
	}
}

func runStatus(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()

	sess, err := session.Current()
	if err != nil {
		if errors.Is(err, session.ErrNoShell) {
			fmt.Fprintf(out, "shell integration: %s\n", paint(yellow, "not installed"))
			fmt.Fprint(out, noShellHelp())

			return nil
		}

		return err
	}

	fmt.Fprintf(out, "shell integration: %s (pid %d)\n", paint(green, "active"), sess.Meta.ShellPID)

	if !sess.Bound() {
		fmt.Fprintf(out, "session:           %s\n", paint(yellow, "no context selected yet in this shell"))

		return nil
	}

	fmt.Fprintf(out, "session:           %s\n", sess.ConfigPath)
	fmt.Fprintf(out, "context:           %s\n", paint(bold, sess.Meta.Context))

	if sess.Meta.PrevContext != "" {
		fmt.Fprintf(out, "previous:          %s\n", sess.Meta.PrevContext)
	}

	cfg, err := sess.Config()
	if err != nil {
		return fmt.Errorf("reading session config: %w", err)
	}

	ctx, ok := cfg.Contexts[cfg.Context]
	if !ok {
		return nil
	}

	if len(ctx.Endpoints) > 0 {
		fmt.Fprintf(out, "endpoints:         %s\n", strings.Join(ctx.Endpoints, ", "))
	}

	all := sess.Meta.AllNodes[cfg.Context]

	nodeLine := strings.Join(ctx.Nodes, ", ")
	if len(all) > 0 && len(ctx.Nodes) < len(all) {
		nodeLine += fmt.Sprintf("  (%d of %d)", len(ctx.Nodes), len(all))
	}

	if nodeLine != "" {
		fmt.Fprintf(out, "nodes:             %s\n", nodeLine)
	}

	if info, err := certinfo.Parse(ctx.Crt); err == nil {
		fmt.Fprintf(out, "cert:              %s\n", info.ExpiryText(now()))

		if len(info.Roles) > 0 {
			fmt.Fprintf(out, "roles:             %s\n", strings.Join(info.Roles, ", "))
		}
	}

	return nil
}
