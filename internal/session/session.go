// Package session manages the per-shell talosconfig.
//
// a child cannot mutate its parent's env, so switching prints an
// `export TALOSCONFIG=...` for a shell function to eval. files embed client
// private keys: 0600 inside a 0700 dir.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	taloscfg "github.com/siderolabs/talos/pkg/machinery/client/config"
)

// PID drives GC; ID stops a recycled PID inheriting dead state
const (
	EnvShellPID  = "TALOSWITCH_SHELL_PID"
	EnvSessionID = "TALOSWITCH_SESSION_ID"
	EnvTalos     = "TALOSCONFIG"
)

// backstop for a shell that died without its exit hook
const maxAge = 7 * 24 * time.Hour

var ErrNoShell = errors.New("taloswitch shell integration is not active")

// node selections live here, not in the config: narrowing `nodes:` there would
// destroy the full list
type Meta struct {
	ShellPID    int                 `json:"shell_pid"`
	SessionID   string              `json:"session_id"`
	Context     string              `json:"context"`
	PrevContext string              `json:"prev_context,omitempty"`
	AllNodes    map[string][]string `json:"all_nodes,omitempty"`
	Nodes       map[string][]string `json:"nodes,omitempty"`
	PrevNodes   map[string][]string `json:"prev_nodes,omitempty"`
	Created     time.Time           `json:"created"`
	Updated     time.Time           `json:"updated"`
}

func (m *Meta) SetNodes(context string, nodes []string) {
	if m.Nodes == nil {
		m.Nodes = map[string][]string{}
	}

	if m.PrevNodes == nil {
		m.PrevNodes = map[string][]string{}
	}

	if existing, ok := m.Nodes[context]; ok {
		m.PrevNodes[context] = existing
	}

	m.Nodes[context] = nodes
}

// Forget drops a deleted context, so it cannot become a `tsw -` target.
func (m *Meta) Forget(context string) {
	delete(m.Nodes, context)
	delete(m.PrevNodes, context)
	delete(m.AllNodes, context)

	if m.PrevContext == context {
		m.PrevContext = ""
	}

	// left empty, the next switch re-seeds it from the config's own context
	if m.Context == context {
		m.Context = ""
	}
}

// re-selecting must not collapse prev onto itself, or `tsw -` no-ops
func (m *Meta) SetContext(name string) {
	if m.Context == name {
		return
	}

	if m.Context != "" {
		m.PrevContext = m.Context
	}

	m.Context = name
}

type Session struct {
	ConfigPath string
	MetaPath   string
	Meta       *Meta
}

func Dir() (string, error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("taloswitch-%d", os.Getuid()))

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating session directory: %w", err)
	}

	// an existing dir keeps its old mode
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("securing session directory: %w", err)
	}

	return dir, nil
}

func Active() bool {
	return os.Getenv(EnvShellPID) != "" && os.Getenv(EnvSessionID) != ""
}

func Current() (*Session, error) {
	if !Active() {
		return nil, ErrNoShell
	}

	pid, err := strconv.Atoi(os.Getenv(EnvShellPID))
	if err != nil {
		return nil, fmt.Errorf("invalid %s: %w", EnvShellPID, err)
	}

	id := sanitiseID(os.Getenv(EnvSessionID))
	if id == "" {
		return nil, fmt.Errorf("invalid %s", EnvSessionID)
	}

	dir, err := Dir()
	if err != nil {
		return nil, err
	}

	stem := filepath.Join(dir, fmt.Sprintf("sess-%d-%s", pid, id))

	s := &Session{
		ConfigPath: stem + ".yaml",
		MetaPath:   stem + ".json",
	}

	s.Meta, err = readMeta(s.MetaPath)
	if err != nil {
		return nil, err
	}

	if s.Meta == nil {
		s.Meta = &Meta{
			ShellPID:  pid,
			SessionID: id,
			Created:   time.Now(),
		}
	}

	return s, nil
}

func (s *Session) Save(cfg *taloscfg.Config) error {
	b, err := cfg.Bytes()
	if err != nil {
		return fmt.Errorf("serialising talosconfig: %w", err)
	}

	if err := writeFile(s.ConfigPath, b); err != nil {
		return err
	}

	s.Meta.Updated = time.Now()

	metaBytes, err := json.MarshalIndent(s.Meta, "", "  ")
	if err != nil {
		return fmt.Errorf("serialising session metadata: %w", err)
	}

	return writeFile(s.MetaPath, metaBytes)
}

func (s *Session) Config() (*taloscfg.Config, error) {
	b, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		return nil, err
	}

	return taloscfg.FromBytes(b)
}

func (s *Session) Remove() error {
	return errors.Join(remove(s.ConfigPath), remove(s.MetaPath))
}

func (s *Session) Bound() bool {
	return os.Getenv(EnvTalos) == s.ConfigPath
}

// GC runs before a session resolves: dead files must go before a new shell
// claims the PID.
func GC(keep string) (int, error) {
	dir, err := Dir()
	if err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}

		return 0, err
	}

	var reclaimed int

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "sess-") || filepath.Ext(name) != ".yaml" {
			continue
		}

		path := filepath.Join(dir, name)
		if path == keep {
			continue
		}

		pid, ok := pidFromName(name)
		if !ok {
			continue
		}

		stale := !alive(pid)

		if !stale {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxAge {
				stale = true
			}
		}

		if !stale {
			continue
		}

		stem := strings.TrimSuffix(path, ".yaml")
		if err := errors.Join(remove(stem+".yaml"), remove(stem+".json")); err == nil {
			reclaimed++
		}
	}

	return reclaimed, nil
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}

	// FindProcess never fails on unix; signal 0 tests without delivering
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}

	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}

	// EPERM: alive but not ours. impossible for per-UID files, so don't delete
	return errors.Is(err, syscall.EPERM)
}

func pidFromName(name string) (int, bool) {
	rest := strings.TrimSuffix(strings.TrimPrefix(name, "sess-"), ".yaml")

	i := strings.IndexByte(rest, '-')
	if i <= 0 {
		return 0, false
	}

	pid, err := strconv.Atoi(rest[:i])
	if err != nil {
		return 0, false
	}

	return pid, true
}

func readMeta(path string) (*Meta, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil //nolint:nilnil // absence is the "new session" signal
		}

		return nil, err
	}

	var m Meta

	if err := json.Unmarshal(b, &m); err != nil {
		// corrupt state must not wedge the shell
		return nil, nil //nolint:nilnil
	}

	return &m, nil
}

func writeFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}

	defer os.Remove(tmp.Name()) //nolint:errcheck // no-op once renamed

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close() //nolint:errcheck

		return fmt.Errorf("securing %s: %w", path, err)
	}

	if _, err := tmp.Write(b); err != nil {
		tmp.Close() //nolint:errcheck

		return fmt.Errorf("writing %s: %w", path, err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", path, err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("installing %s: %w", path, err)
	}

	return nil
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// the ID reaches a filename straight from the environment
func sanitiseID(id string) string {
	var b strings.Builder

	for _, r := range id {
		switch {
		case r >= '0' && r <= '9',
			r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		}

		if b.Len() >= 32 {
			break
		}
	}

	return b.String()
}
