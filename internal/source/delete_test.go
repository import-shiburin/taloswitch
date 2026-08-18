package source

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	taloscfg "github.com/siderolabs/talos/pkg/machinery/client/config"
)

// hand-written: comments, an unmodelled key and a key order machinery would not
// reproduce
const annotated = `# my clusters
context: staging
contexts:
    prod:
        # the one that pages
        endpoints:
            - 10.0.0.1
        nodes:
            - 10.0.0.11
        cluster: prod # inherited from the installer
        totally-unknown-key: keep me
    staging:
        endpoints:
            - 10.0.1.1
`

func writeRaw(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

// re-serialising taloscfg.Config would drop all of this
func TestDeleteKeepsTheRestOfTheFileIntact(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, annotated)

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["staging"]); err != nil {
		t.Fatal(err)
	}

	got := readFile(t, primary)

	for _, want := range []string{
		"# my clusters",
		"# the one that pages",
		"cluster: prod # inherited from the installer",
		"totally-unknown-key: keep me",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q did not survive the delete:\n%s", want, got)
		}
	}

	if strings.Contains(got, "10.0.1.1") {
		t.Errorf("deleted context left its endpoint behind:\n%s", got)
	}

	cfg, err := taloscfg.FromBytes([]byte(got))
	if err != nil {
		t.Fatalf("talos machinery cannot read the result: %v\n%s", err, got)
	}

	if _, gone := cfg.Contexts["staging"]; gone {
		t.Error("staging is still in the parsed config")
	}

	if _, kept := cfg.Contexts["prod"]; !kept {
		t.Error("prod went with it")
	}
}

// a dangling `context:` leaves talosctl with no current context
func TestDeleteRepointsTheCurrentContext(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, annotated)

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	res, err := Delete(merged.Origins["staging"])
	if err != nil {
		t.Fatal(err)
	}

	if res.Repointed != "prod" {
		t.Errorf("Repointed = %q, want prod", res.Repointed)
	}

	if res.Remaining != 1 {
		t.Errorf("Remaining = %d, want 1", res.Remaining)
	}

	cfg, err := taloscfg.FromBytes([]byte(readFile(t, primary)))
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Context != "prod" {
		t.Errorf("context = %q, want prod", cfg.Context)
	}
}

func TestDeleteLeavesAnUnrelatedCurrentContextAlone(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, annotated)

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	res, err := Delete(merged.Origins["prod"])
	if err != nil {
		t.Fatal(err)
	}

	if res.Repointed != "" {
		t.Errorf("Repointed = %q, want no repoint", res.Repointed)
	}

	if cfg, err := taloscfg.FromBytes([]byte(readFile(t, primary))); err != nil {
		t.Fatal(err)
	} else if cfg.Context != "staging" {
		t.Errorf("context = %q, want staging", cfg.Context)
	}
}

// the merged name is not the name in the file
func TestDeleteUsesTheNameInTheFile(t *testing.T) {
	primary, dir := setup(t)

	writeRaw(t, primary, "context: prod\ncontexts:\n    prod:\n        endpoints:\n            - primary.example\n")
	writeRaw(t, filepath.Join(dir, "vendor.yaml"),
		"context: prod\ncontexts:\n    prod:\n        endpoints:\n            - vendor.example\n")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["vendor/prod"]); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, primary); !strings.Contains(got, "primary.example") {
		t.Errorf("the primary lost its context:\n%s", got)
	}

	if got := readFile(t, filepath.Join(dir, "vendor.yaml")); strings.Contains(got, "vendor.example") {
		t.Errorf("vendor context survived:\n%s", got)
	}
}

func TestDeleteRefusesMultiDocumentFiles(t *testing.T) {
	primary, _ := setup(t)
	body := annotated + "---\nsomething: else\n"
	writeRaw(t, primary, body)

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["staging"]); err == nil {
		t.Fatal("expected a refusal for a multi-document file")
	}

	if got := readFile(t, primary); got != body {
		t.Errorf("file was modified anyway:\n%s", got)
	}
}

// the file holds client private keys
func TestDeleteKeepsFileMode(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, annotated)

	if err := os.Chmod(primary, 0o640); err != nil {
		t.Fatal(err)
	}

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["staging"]); err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(primary)
	if err != nil {
		t.Fatal(err)
	}

	if got := st.Mode().Perm(); got != 0o640 {
		t.Errorf("mode = %o, want 640", got)
	}
}

// a talosconfig is often linked in from a dotfiles repo
func TestDeleteWritesThroughASymlink(t *testing.T) {
	primary, _ := setup(t)

	real := filepath.Join(t.TempDir(), "dotfiles-talosconfig")
	writeRaw(t, real, annotated)

	if err := os.MkdirAll(filepath.Dir(primary), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(real, primary); err != nil {
		t.Fatal(err)
	}

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["staging"]); err != nil {
		t.Fatal(err)
	}

	st, err := os.Lstat(primary)
	if err != nil {
		t.Fatal(err)
	}

	if st.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced by a regular file")
	}

	if got := readFile(t, real); strings.Contains(got, "10.0.1.1") {
		t.Errorf("the link target was not edited:\n%s", got)
	}
}

// reindenting every context would bury the one-line change in a whole-file diff
func TestDeleteKeepsIndentation(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, "context: prod\ncontexts:\n  prod:\n    endpoints:\n      - 10.0.0.1\n  old:\n    endpoints:\n      - 10.0.9.9\n")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["old"]); err != nil {
		t.Fatal(err)
	}

	want := "context: prod\ncontexts:\n  prod:\n    endpoints:\n      - 10.0.0.1\n"
	if got := readFile(t, primary); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestDeleteTheLastContext(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, "context: only\ncontexts:\n    only:\n        endpoints:\n            - 10.0.0.1\n")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	res, err := Delete(merged.Origins["only"])
	if err != nil {
		t.Fatal(err)
	}

	if res.Remaining != 0 {
		t.Errorf("Remaining = %d, want 0", res.Remaining)
	}

	cfg, err := taloscfg.FromBytes([]byte(readFile(t, primary)))
	if err != nil {
		t.Fatalf("emptied file no longer parses: %v", err)
	}

	if len(cfg.Contexts) != 0 {
		t.Errorf("contexts = %v, want none", cfg.Contexts)
	}

	if reloaded, err := Load(); err != nil {
		t.Fatalf("reload after emptying failed: %v", err)
	} else if names := reloaded.Names(); len(names) != 0 {
		t.Errorf("names = %v, want none", names)
	}
}

func TestDeleteReportsAVanishedContext(t *testing.T) {
	primary, _ := setup(t)
	writeRaw(t, primary, annotated)

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	origin := merged.Origins["staging"]

	if _, err := Delete(origin); err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(origin); err == nil {
		t.Fatal("expected an error deleting a context twice")
	}
}

// deleting frees a name, so the survivor stops being prefixed
func TestDeleteFreesACollidingName(t *testing.T) {
	primary, dir := setup(t)

	writeConfig(t, primary, "prod", "prod")
	writeConfig(t, filepath.Join(dir, "vendor.yaml"), "", "prod")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Delete(merged.Origins["prod"]); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if names := reloaded.Names(); !slices.Equal(names, []string{"prod"}) {
		t.Errorf("names = %v, want the survivor to take the bare name", names)
	}
}
