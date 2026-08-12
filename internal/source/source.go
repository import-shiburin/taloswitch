// Package source discovers talosconfig files and merges them into one config.
//
// not machinery's Config.Merge: it walks a randomised map and numbers collisions
// ("prod-1"), so the same cluster can get a different name each run. names get
// typed by users and stored in session state, so collisions resolve by file stem.
package source

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	taloscfg "github.com/siderolabs/talos/pkg/machinery/client/config"
)

// mirrors constants.TalosconfigFilename; that import drags in containerd/go-cni
// for one string
const talosconfigFilename = "config"

const (
	EnvPrimary = "TALOSWITCH_PRIMARY"
	EnvDir     = "TALOSWITCH_CONFIG_DIR"
	EnvExtra   = "TALOSWITCH_EXTRA_CONFIGS"
)

type Origin struct {
	Name     string
	Original string
	Path     string
	Primary  bool
}

func (o Origin) Renamed() bool { return o.Name != o.Original }

type Merged struct {
	// Config.Context is the primary's current context: the unswitched default
	Config  *taloscfg.Config
	Origins map[string]Origin
	Paths   []string
}

func (m *Merged) Names() []string {
	return slices.Sorted(maps.Keys(m.Config.Contexts))
}

func (m *Merged) Context(name string) *taloscfg.Context {
	return m.Config.Contexts[name]
}

// TALOSCONFIG is ignored: after a switch it points at our own output
func Discover() ([]string, error) {
	var paths []string

	primary, err := PrimaryPath()
	if err != nil {
		return nil, err
	}

	if exists(primary) {
		paths = append(paths, primary)
	}

	dirEntries, err := discoverDir()
	if err != nil {
		return nil, err
	}

	paths = append(paths, dirEntries...)

	for _, p := range filepath.SplitList(os.Getenv(EnvExtra)) {
		if p == "" {
			continue
		}

		expanded, err := expandHome(p)
		if err != nil {
			return nil, err
		}

		if exists(expanded) && !slices.Contains(paths, expanded) {
			paths = append(paths, expanded)
		}
	}

	if len(paths) == 0 {
		return nil, fmt.Errorf("no talosconfig found (looked for %s)", primary)
	}

	return paths, nil
}

func PrimaryPath() (string, error) {
	if p := os.Getenv(EnvPrimary); p != "" {
		return expandHome(p)
	}

	dir, err := taloscfg.GetTalosDirectory()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, talosconfigFilename), nil
}

func DirPath() (string, error) {
	if p := os.Getenv(EnvDir); p != "" {
		return expandHome(p)
	}

	dir, err := taloscfg.GetTalosDirectory()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "configs"), nil
}

func discoverDir() ([]string, error) {
	dir, err := DirPath()
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}

		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}

	var paths []string

	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}

		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".yaml", ".yml", ".talosconfig", "":
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}

	sort.Strings(paths)

	return paths, nil
}

func Load() (*Merged, error) {
	paths, err := Discover()
	if err != nil {
		return nil, err
	}

	m := &Merged{
		Config:  &taloscfg.Config{Contexts: map[string]*taloscfg.Context{}},
		Origins: map[string]Origin{},
	}

	for i, path := range paths {
		cfg, err := read(path)
		if err != nil {
			return nil, err
		}

		primary := i == 0

		// machinery decodes into a map, so sorting is the only stable order left
		for _, name := range slices.Sorted(maps.Keys(cfg.Contexts)) {
			merged := m.assign(name, path)

			m.Config.Contexts[merged] = cfg.Contexts[name]
			m.Origins[merged] = Origin{
				Name:     merged,
				Original: name,
				Path:     path,
				Primary:  primary,
			}
		}

		if primary {
			m.Config.Context = cfg.Context
		}

		m.Paths = append(m.Paths, path)
	}

	if _, ok := m.Config.Contexts[m.Config.Context]; !ok {
		names := m.Names()
		if len(names) > 0 {
			m.Config.Context = names[0]
		}
	}

	return m, nil
}

// not machinery's Open: it creates an empty config when the path is missing
func read(path string) (*taloscfg.Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	cfg, err := taloscfg.FromBytes(b)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	if cfg.Contexts == nil {
		cfg.Contexts = map[string]*taloscfg.Context{}
	}

	return cfg, nil
}

// file stem keeps collision names stable; primary merges first, keeps bare names
func (m *Merged) assign(name, path string) string {
	if _, taken := m.Config.Contexts[name]; !taken {
		return name
	}

	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	candidate := stem + "/" + name
	if _, taken := m.Config.Contexts[candidate]; !taken {
		return candidate
	}

	for i := 2; ; i++ {
		numbered := fmt.Sprintf("%s-%d", candidate, i)
		if _, taken := m.Config.Contexts[numbered]; !taken {
			return numbered
		}
	}
}

func exists(path string) bool {
	st, err := os.Stat(path)

	return err == nil && !st.IsDir()
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
}
