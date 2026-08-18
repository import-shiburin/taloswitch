package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/picker"
	"github.com/import-shiburin/taloswitch/internal/session"
	"github.com/import-shiburin/taloswitch/internal/source"
)

var nodeCmd = &cobra.Command{
	Use:   "node [node...|all|-]",
	Short: "Select the target nodes for this shell",
	Long: `Select which nodes talosctl targets by default in this shell.

talosctl takes -n on almost every command, so this is the node-level companion
to context switching: the chosen nodes are written to the active context of this
shell's talosconfig, and a bare ` + "`talosctl dmesg`" + ` then targets them.

With no argument an interactive multi-select opens; "all" restores every node the
context declares, and "-" returns to the previous selection. Arbitrary addresses
are accepted, so a node absent from the config can still be targeted.

Invoked through the tsn function installed by ` + "`taloswitch init`" + `.`,
	Aliases: []string{"nodes"},
	RunE:    runNode,
}

func init() {
	rootCmd.AddCommand(nodeCmd)
}

func runNode(cmd *cobra.Command, args []string) error {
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

	context := currentContext(merged, sess.Meta)

	if merged.Context(context) == nil {
		return fmt.Errorf("context %q no longer exists; switch with tsw first", context)
	}

	// refreshes AllNodes, picking up nodes added since the last switch
	cfg := buildSessionConfig(merged, sess.Meta, context)

	selection, err := chooseNodes(sess.Meta, context, args)
	if err != nil {
		return err
	}

	sess.Meta.SetNodes(context, selection)

	cfg.Contexts[context].Nodes = selection

	if err := sess.Save(cfg); err != nil {
		return err
	}

	emitExport(cmd.OutOrStdout(), sess.ConfigPath)

	fmt.Fprintf(os.Stderr, "%s %s\n", paint(cyan, "nodes"), paint(bold, strings.Join(selection, ", ")))
	fmt.Fprintf(os.Stderr, "  %s %s\n", paint(dim, "context"), context)

	return nil
}

func chooseNodes(meta *session.Meta, context string, args []string) ([]string, error) {
	all := meta.AllNodes[context]

	if len(args) == 0 {
		return pickNodes(meta, context, all)
	}

	if len(args) == 1 {
		switch args[0] {
		case "all":
			if len(all) == 0 {
				return nil, fmt.Errorf("context %q declares no nodes", context)
			}

			return append([]string(nil), all...), nil

		case "-":
			prev := meta.PrevNodes[context]
			if len(prev) == 0 {
				return nil, fmt.Errorf("no previous node selection for %q in this shell", context)
			}

			return append([]string(nil), prev...), nil
		}
	}

	return args, nil
}

func pickNodes(meta *session.Meta, context string, all []string) ([]string, error) {
	if len(all) == 0 {
		return nil, fmt.Errorf("context %q declares no nodes to choose from; pass addresses explicitly", context)
	}

	selected := map[string]bool{}
	for _, n := range meta.Nodes[context] {
		selected[n] = true
	}

	items := make([]picker.Item, 0, len(all))

	for _, node := range all {
		marker := " "
		if selected[node] {
			marker = paint(green, "*")
		}

		items = append(items, picker.Item{
			Value:   node,
			Display: fmt.Sprintf("%s %s", marker, node),
		})
	}

	self, err := os.Executable()
	if err != nil {
		return nil, err
	}

	chosen, err := picker.Pick(items, picker.Options{
		Prompt: "talos node > ",
		Header: fmt.Sprintf("%s — TAB to select several, ENTER to confirm", context),
		Preview: fmt.Sprintf("%s _preview node {1} --context %s",
			quotePOSIX(self), quotePOSIX(context)),
		Multi: true,
	})
	if err != nil {
		return nil, err
	}

	if len(chosen.Values) == 0 {
		return nil, errors.New("no nodes selected")
	}

	return chosen.Values, nil
}
