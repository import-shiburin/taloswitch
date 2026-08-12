package cmd

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/certinfo"
	"github.com/import-shiburin/taloswitch/internal/picker"
	"github.com/import-shiburin/taloswitch/internal/session"
	"github.com/import-shiburin/taloswitch/internal/source"
)

var ctxCmd = &cobra.Command{
	Use:   "ctx [context|-]",
	Short: "Switch the Talos context for this shell",
	Long: `Switch the Talos context for this shell.

With no argument an interactive picker opens. A bare "-" returns to the
previously selected context.

Invoked through the tsw function installed by ` + "`taloswitch init`" + `; the raw
subcommand prints shell code rather than switching anything.`,
	Args:    cobra.MaximumNArgs(1),
	Aliases: []string{"context"},
	RunE:    runCtx,
}

func init() {
	rootCmd.AddCommand(ctxCmd)
}

func runCtx(cmd *cobra.Command, args []string) error {
	if err := guardStdout(cmd); err != nil {
		return err
	}

	sess, err := resolveSession()
	if err != nil {
		return err
	}

	merged, err := source.Load()
	if err != nil {
		return err
	}

	// seeds prev, so the first `tsw -` has a target
	currentContext(merged, sess.Meta)

	target, err := chooseContext(merged, sess.Meta, args)
	if err != nil {
		return err
	}

	sess.Meta.SetContext(target)

	cfg := buildSessionConfig(merged, sess.Meta, target)

	if err := sess.Save(cfg); err != nil {
		return err
	}

	emitExport(cmd.OutOrStdout(), sess.ConfigPath)
	reportContext(merged, sess.Meta, target)

	return nil
}

func chooseContext(merged *source.Merged, meta *session.Meta, args []string) (string, error) {
	names := merged.Names()

	if len(args) == 0 {
		return pickContext(merged, meta)
	}

	switch arg := args[0]; arg {
	case "-":
		if meta.PrevContext == "" {
			return "", errors.New("no previous context in this shell")
		}

		if !slices.Contains(names, meta.PrevContext) {
			return "", fmt.Errorf("previous context %q no longer exists", meta.PrevContext)
		}

		return meta.PrevContext, nil

	default:
		if slices.Contains(names, arg) {
			return arg, nil
		}

		var matches []string

		for _, n := range names {
			if strings.Contains(strings.ToLower(n), strings.ToLower(arg)) {
				matches = append(matches, n)
			}
		}

		if len(matches) == 1 {
			return matches[0], nil
		}

		if len(matches) > 1 {
			return "", fmt.Errorf("%q matches several contexts: %s", arg, strings.Join(matches, ", "))
		}

		return "", fmt.Errorf("no such context %q (available: %s)", arg, strings.Join(names, ", "))
	}
}

func pickContext(merged *source.Merged, meta *session.Meta) (string, error) {
	current := currentContext(merged, meta)

	items := make([]picker.Item, 0, len(merged.Config.Contexts))

	for _, name := range merged.Names() {
		items = append(items, picker.Item{
			Value:   name,
			Display: contextRow(merged, name, current, meta.PrevContext),
		})
	}

	self, err := os.Executable()
	if err != nil {
		return "", err
	}

	selected, err := picker.Pick(items, picker.Options{
		Prompt:  "talos ctx > ",
		Header:  fmt.Sprintf("current: %s", current),
		Preview: fmt.Sprintf("%s _preview ctx {1}", quotePOSIX(self)),
	})
	if err != nil {
		return "", err
	}

	return selected[0], nil
}

func contextRow(merged *source.Merged, name, current, prev string) string {
	marker := " "

	switch name {
	case current:
		marker = paint(green, "*")
	case prev:
		marker = paint(dim, "-")
	}

	ctx := merged.Context(name)

	// pad before coloring: %-Ns counts ANSI escape bytes as visible
	label := fmt.Sprintf("%-28s", name)
	if name == current {
		label = paint(bold+green, label)
	}

	endpoint := "no endpoint"
	if len(ctx.Endpoints) > 0 {
		endpoint = ctx.Endpoints[0]

		if extra := len(ctx.Endpoints) - 1; extra > 0 {
			endpoint += fmt.Sprintf(" +%d", extra)
		}
	}

	summary := fmt.Sprintf("%s  %d nodes", endpoint, len(ctx.Nodes))

	if info, err := certinfo.Parse(ctx.Crt); err == nil && info.Expired(now()) {
		summary += "  " + paint(red, "CERT EXPIRED")
	} else if err == nil && info.Remaining(now()) < expiryWarning {
		summary += "  " + paint(yellow, "cert expiring")
	}

	if origin, ok := merged.Origins[name]; ok && !origin.Primary {
		summary += "  " + paint(dim, "["+origin.Path+"]")
	}

	return fmt.Sprintf("%s %s %s", marker, label, paint(dim, summary))
}

func reportContext(merged *source.Merged, meta *session.Meta, name string) {
	ctx := merged.Context(name)

	fmt.Fprintf(os.Stderr, "%s %s\n", paint(green, "context"), paint(bold, name))

	if len(ctx.Endpoints) > 0 {
		fmt.Fprintf(os.Stderr, "  %s %s\n", paint(dim, "endpoints"), strings.Join(ctx.Endpoints, ", "))
	}

	nodes := ctx.Nodes
	if selected, ok := meta.Nodes[name]; ok && len(selected) > 0 {
		nodes = selected
	}

	if len(nodes) > 0 {
		fmt.Fprintf(os.Stderr, "  %s %s\n", paint(dim, "nodes    "), summariseNodes(nodes))
	}

	if info, err := certinfo.Parse(ctx.Crt); err == nil {
		text := info.ExpiryText(now())

		switch {
		case info.Expired(now()):
			text = paint(red, text)
		case info.Remaining(now()) < expiryWarning:
			text = paint(yellow, text)
		default:
			text = paint(dim, text)
		}

		fmt.Fprintf(os.Stderr, "  %s %s\n", paint(dim, "cert     "), text)
	}
}

func summariseNodes(nodes []string) string {
	const maxShown = 4

	if len(nodes) <= maxShown {
		return strings.Join(nodes, ", ")
	}

	return fmt.Sprintf("%s and %d more", strings.Join(nodes[:maxShown], ", "), len(nodes)-maxShown)
}
