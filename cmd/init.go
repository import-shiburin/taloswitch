package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/import-shiburin/taloswitch/internal/shellinit"
)

var initCmd = &cobra.Command{
	Use:       "init <" + strings.Join(shellinit.Supported, "|") + ">",
	Short:     "Print the shell integration",
	ValidArgs: shellinit.Supported,
	Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
	Long: `Print the shell integration to stdout.

The wrapper functions are unavoidable: switching has to set TALOSCONFIG in the
calling shell, and no child process can do that to its parent. The functions run
taloswitch and eval what it prints.

    # ~/.zshrc
    eval "$(taloswitch init zsh)"

    # ~/.bashrc
    eval "$(taloswitch init bash)"

    # ~/.config/fish/config.fish
    taloswitch init fish | source

They define tsw (context), tsn (nodes), completions for both, and an exit hook
that removes this shell's session file.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// baked in: PATH may differ between login and interactive shells
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("locating taloswitch binary: %w", err)
		}

		script, err := shellinit.Render(args[0], self)
		if err != nil {
			return err
		}

		fmt.Fprint(cmd.OutOrStdout(), script)

		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}
