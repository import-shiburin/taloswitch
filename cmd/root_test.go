package cmd

import (
	"os/exec"
	"strings"
	"testing"
)

// a badly quoted path becomes code in the user's shell
func TestQuotingRoundTripsThroughRealShells(t *testing.T) {
	paths := []string{
		"/tmp/taloswitch-501/sess-1-2.yaml",
		"/tmp/with space/config.yaml",
		"/tmp/with'quote/config.yaml",
		`/tmp/with\backslash/config.yaml`,
		"/tmp/with$dollar/config.yaml",
		"/tmp/with`backtick`/config.yaml",
		"/tmp/with;semicolon/config.yaml",
		"/tmp/with\"doublequote/config.yaml",
		"/tmp/with|pipe&and/config.yaml",
		"/tmp/with(paren)/config.yaml",
		"/tmp/with*glob?/config.yaml",
		"/tmp/with\nnewline/config.yaml",
	}

	shells := []struct {
		name  string
		quote func(string) string
		run   func(t *testing.T, quoted string) (string, bool)
	}{
		{
			name:  "sh",
			quote: quotePOSIX,
			run: func(t *testing.T, quoted string) (string, bool) {
				return runShell(t, "sh", "-c", "printf %s "+quoted)
			},
		},
		{
			name:  "zsh",
			quote: quotePOSIX,
			run: func(t *testing.T, quoted string) (string, bool) {
				return runShell(t, "zsh", "-fc", "printf %s "+quoted)
			},
		},
		{
			name:  "bash",
			quote: quotePOSIX,
			run: func(t *testing.T, quoted string) (string, bool) {
				return runShell(t, "bash", "--norc", "-c", "printf %s "+quoted)
			},
		},
		{
			name:  "fish",
			quote: quoteFish,
			run: func(t *testing.T, quoted string) (string, bool) {
				return runShell(t, "fish", "-c", "printf %s "+quoted)
			},
		},
	}

	for _, sh := range shells {
		t.Run(sh.name, func(t *testing.T) {
			if _, err := exec.LookPath(sh.name); err != nil {
				t.Skipf("%s not installed", sh.name)
			}

			for _, path := range paths {
				got, ok := sh.run(t, sh.quote(path))
				if !ok {
					t.Errorf("%s failed to evaluate %q", sh.name, path)

					continue
				}

				if got != path {
					t.Errorf("%s round trip of %q produced %q", sh.name, path, got)
				}
			}
		})
	}
}

func runShell(t *testing.T, name string, args ...string) (string, bool) {
	t.Helper()

	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return "", false
	}

	return string(out), true
}

func TestEmitExportIsQuoted(t *testing.T) {
	var sb strings.Builder

	emitExport(&sb, "/tmp/a b/c.yaml")

	got := sb.String()
	want := "export TALOSCONFIG='/tmp/a b/c.yaml'\n"

	if got != want {
		t.Errorf("emitExport = %q, want %q", got, want)
	}
}

func TestEmitExportFish(t *testing.T) {
	t.Setenv("TALOSWITCH_SHELL", "fish")

	var sb strings.Builder

	emitExport(&sb, "/tmp/a b/c.yaml")

	if got, want := sb.String(), "set -gx TALOSCONFIG '/tmp/a b/c.yaml'\n"; got != want {
		t.Errorf("emitExport = %q, want %q", got, want)
	}
}
