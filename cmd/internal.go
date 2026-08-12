package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/certinfo"
	"github.com/import-shiburin/taloswitch/internal/probe"
	"github.com/import-shiburin/taloswitch/internal/session"
	"github.com/import-shiburin/taloswitch/internal/source"
)

// the pane redraws on every keystroke
const probeTimeout = 700 * time.Millisecond

var previewContext string

var previewCmd = &cobra.Command{
	Use:    "_preview <ctx|node> <value>",
	Hidden: true,
	Args:   cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		// fzf pipes preview output but renders it with --ansi
		colorEnabled = os.Getenv("NO_COLOR") == ""

		merged, err := source.Load()
		if err != nil {
			return err
		}

		switch args[0] {
		case "ctx":
			return previewCtx(cmd.OutOrStdout(), merged, args[1])
		case "node":
			return previewNode(cmd.OutOrStdout(), merged, previewContext, args[1])
		default:
			return fmt.Errorf("unknown preview kind %q", args[0])
		}
	},
}

var completeCmd = &cobra.Command{
	Use:    "_complete <contexts|nodes>",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		merged, err := source.Load()
		if err != nil {
			// a diagnostic here would land in the user's command line
			return nil //nolint:nilerr
		}

		out := cmd.OutOrStdout()

		switch args[0] {
		case "contexts":
			for _, n := range merged.Names() {
				fmt.Fprintln(out, n)
			}

		case "nodes":
			context := merged.Config.Context
			if sess, err := session.Current(); err == nil && sess.Meta.Context != "" {
				context = sess.Meta.Context
			}

			if ctx := merged.Context(context); ctx != nil {
				for _, n := range ctx.Nodes {
					fmt.Fprintln(out, n)
				}
			}

			fmt.Fprintln(out, "all")
		}

		return nil
	},
}

var cleanupCmd = &cobra.Command{
	Use:    "_cleanup",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		sess, err := session.Current()
		if err != nil {
			if errors.Is(err, session.ErrNoShell) {
				return nil
			}

			return err
		}

		return sess.Remove()
	},
}

func init() {
	previewCmd.Flags().StringVar(&previewContext, "context", "", "context the node belongs to")
	rootCmd.AddCommand(previewCmd, completeCmd, cleanupCmd)
}

func previewCtx(out io.Writer, merged *source.Merged, name string) error {
	ctx := merged.Context(name)
	if ctx == nil {
		fmt.Fprintf(out, "%s\n", paint(red, "context no longer exists"))

		return nil
	}

	fmt.Fprintf(out, "%s\n\n", paint(bold+cyan, name))

	origin := merged.Origins[name]
	if origin.Renamed() {
		fmt.Fprintf(out, "%s %s\n", field("named"), paint(yellow, origin.Original+" in its source file"))
	}

	src := "primary talosconfig"
	if !origin.Primary {
		src = origin.Path
	}

	fmt.Fprintf(out, "%s %s\n", field("source"), paint(dim, src))

	if ctx.Cluster != "" {
		fmt.Fprintf(out, "%s %s\n", field("cluster"), ctx.Cluster)
	}

	switch {
	case ctx.Auth.SideroV1 != nil:
		fmt.Fprintf(out, "%s SideroV1 as %s\n", field("auth"), ctx.Auth.SideroV1.Identity)
	case ctx.Auth.Basic != nil:
		fmt.Fprintf(out, "%s basic as %s\n", field("auth"), ctx.Auth.Basic.Username)
	}

	fmt.Fprintf(out, "\n%s\n", paint(bold, "certificate"))

	info, err := certinfo.Parse(ctx.Crt)

	switch {
	case errors.Is(err, certinfo.ErrNoCertificate):
		fmt.Fprintf(out, "  %s\n", paint(dim, "none (token or proxy auth)"))
	case err != nil:
		fmt.Fprintf(out, "  %s %v\n", paint(red, "unreadable:"), err)
	default:
		text := info.ExpiryText(now())

		switch {
		case info.Expired(now()):
			text = paint(red, text)
		case info.Remaining(now()) < expiryWarning:
			text = paint(yellow, text)
		default:
			text = paint(green, text)
		}

		fmt.Fprintf(out, "  %s\n", text)

		if len(info.Roles) > 0 {
			fmt.Fprintf(out, "  %s %s\n", field("roles"), strings.Join(info.Roles, ", "))
		}

		if info.CommonName != "" {
			fmt.Fprintf(out, "  %s %s\n", field("subject"), info.CommonName)
		}
	}

	fmt.Fprintf(out, "\n%s\n", paint(bold, "endpoints"))

	if len(ctx.Endpoints) == 0 {
		fmt.Fprintf(out, "  %s\n", paint(red, "none configured"))
	}

	for i, res := range probe.DialAll(ctx.Endpoints, probeTimeout) {
		if res.OK() {
			fmt.Fprintf(out, "  %s %s %s\n",
				paint(green, "reachable"),
				ctx.Endpoints[i],
				paint(dim, fmt.Sprintf("(%s, %dms)", res.Address, res.Latency.Milliseconds())),
			)

			continue
		}

		fmt.Fprintf(out, "  %s %s %s\n",
			paint(red, "no answer "),
			ctx.Endpoints[i],
			paint(dim, "("+res.Address+")"),
		)
	}

	fmt.Fprintf(out, "\n%s %s\n", paint(bold, "nodes"), paint(dim, fmt.Sprintf("(%d)", len(ctx.Nodes))))

	for _, n := range ctx.Nodes {
		fmt.Fprintf(out, "  %s\n", n)
	}

	if len(ctx.Nodes) == 0 {
		fmt.Fprintf(out, "  %s\n", paint(dim, "none; talosctl will need -n"))
	}

	return nil
}

func previewNode(out io.Writer, merged *source.Merged, contextName, node string) error {
	if contextName == "" {
		contextName = merged.Config.Context
	}

	fmt.Fprintf(out, "%s\n\n", paint(bold+cyan, node))

	ctx := merged.Context(contextName)
	if ctx == nil {
		return nil
	}

	fmt.Fprintf(out, "%s %s\n", field("context"), contextName)

	if !slices.Contains(ctx.Nodes, node) {
		fmt.Fprintf(out, "%s %s\n", field("listed"), paint(yellow, "not in this context's node list"))
	}

	res := probe.Dial(node, probeTimeout)
	if res.OK() {
		fmt.Fprintf(out, "%s %s %s\n",
			field("apid"),
			paint(green, "reachable"),
			paint(dim, fmt.Sprintf("(%s, %dms)", res.Address, res.Latency.Milliseconds())),
		)
	} else {
		fmt.Fprintf(out, "%s %s %s\n", field("apid"), paint(red, "no answer"), paint(dim, "("+res.Address+")"))
	}

	fmt.Fprintf(out, "\n%s\n", paint(dim, "TAB selects several nodes; ENTER confirms."))

	return nil
}

func field(name string) string {
	return paint(dim, fmt.Sprintf("%-9s", name))
}
