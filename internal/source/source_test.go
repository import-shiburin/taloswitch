package source

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeConfig(t *testing.T, path, current string, contexts ...string) {
	t.Helper()

	body := "context: " + current + "\ncontexts:\n"
	for _, c := range contexts {
		body += "    " + c + ":\n        endpoints:\n            - " + c + ".example\n        nodes:\n            - 10.0.0.1\n"
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (primary, dir string) {
	t.Helper()

	root := t.TempDir()
	primary = filepath.Join(root, "config")
	dir = filepath.Join(root, "configs")

	t.Setenv(EnvPrimary, primary)
	t.Setenv(EnvDir, dir)
	t.Setenv(EnvExtra, "")

	return primary, dir
}

// why not machinery's Config.Merge: randomised map, ordinal suffixes
func TestMergeIsDeterministic(t *testing.T) {
	primary, dir := setup(t)

	writeConfig(t, primary, "alpha", "alpha", "beta")
	writeConfig(t, filepath.Join(dir, "one.yaml"), "", "alpha", "gamma")
	writeConfig(t, filepath.Join(dir, "two.yaml"), "", "alpha", "delta")

	var first []string

	for i := range 50 {
		merged, err := Load()
		if err != nil {
			t.Fatal(err)
		}

		names := merged.Names()

		if i == 0 {
			first = names

			continue
		}

		if !slices.Equal(names, first) {
			t.Fatalf("run %d produced %v, first run produced %v", i, names, first)
		}
	}

	want := []string{"alpha", "beta", "delta", "gamma", "one/alpha", "two/alpha"}
	if !slices.Equal(first, want) {
		t.Errorf("names = %v, want %v", first, want)
	}
}

// a name typed from muscle memory must survive a new file in configs/
func TestPrimaryKeepsBareNames(t *testing.T) {
	primary, dir := setup(t)

	writeConfig(t, primary, "prod", "prod")
	writeConfig(t, filepath.Join(dir, "vendor.yaml"), "", "prod")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if origin := merged.Origins["prod"]; !origin.Primary {
		t.Errorf("bare name went to %s, want the primary config", origin.Path)
	}

	origin, ok := merged.Origins["vendor/prod"]
	if !ok {
		t.Fatalf("colliding context not renamed; got %v", merged.Names())
	}

	if !origin.Renamed() || origin.Original != "prod" {
		t.Errorf("origin = %+v, want a rename from prod", origin)
	}
}

// machinery's Open would have created the missing files
func TestDiscoverDoesNotCreateFiles(t *testing.T) {
	primary, dir := setup(t)

	writeConfig(t, primary, "only", "only")

	if _, err := Load(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("configs directory was created by discovery: %v", err)
	}
}

func TestCurrentContextFallsBackToRealContext(t *testing.T) {
	primary, _ := setup(t)

	writeConfig(t, primary, "deleted", "alive")

	merged, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if merged.Config.Context != "alive" {
		t.Errorf("context = %q, want the surviving context", merged.Config.Context)
	}
}

func TestLoadWithoutAnyConfigFails(t *testing.T) {
	setup(t)

	if _, err := Load(); err == nil {
		t.Fatal("expected an error when no talosconfig exists")
	}
}
