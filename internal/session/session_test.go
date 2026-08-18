package session

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	taloscfg "github.com/siderolabs/talos/pkg/machinery/client/config"
)

func TestPidFromName(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		wantPID int
		wantOK  bool
	}{
		{"normal", "sess-1234-abc.yaml", 1234, true},
		{"numeric id", "sess-1234-99887766.yaml", 1234, true},
		{"missing id", "sess-1234.yaml", 0, false},
		{"non-numeric pid", "sess-abc-def.yaml", 0, false},
		{"empty pid", "sess--abc.yaml", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pid, ok := pidFromName(tt.file)
			if ok != tt.wantOK || pid != tt.wantPID {
				t.Errorf("pidFromName(%q) = %d, %v; want %d, %v", tt.file, pid, ok, tt.wantPID, tt.wantOK)
			}
		})
	}
}

// the ID reaches a filename straight from the environment
func TestSanitiseID(t *testing.T) {
	tests := []struct{ in, want string }{
		{"12345", "12345"},
		{"abcDEF123", "abcDEF123"},
		{"../../etc/passwd", "etcpasswd"},
		{"a/b", "ab"},
		{"a.b-c_d", "abcd"},
		{"", ""},
	}

	for _, tt := range tests {
		if got := sanitiseID(tt.in); got != tt.want {
			t.Errorf("sanitiseID(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	long := make([]byte, 100)
	for i := range long {
		long[i] = 'a'
	}

	if got := sanitiseID(string(long)); len(got) > 32 {
		t.Errorf("sanitiseID did not bound length: got %d chars", len(got))
	}
}

func TestSetContextTracksPrevious(t *testing.T) {
	m := &Meta{}

	m.SetContext("alpha")

	if m.PrevContext != "" {
		t.Errorf("first switch recorded a previous context %q", m.PrevContext)
	}

	m.SetContext("beta")

	if m.Context != "beta" || m.PrevContext != "alpha" {
		t.Errorf("got context=%q prev=%q, want beta/alpha", m.Context, m.PrevContext)
	}

	// re-selecting must not collapse prev onto itself
	m.SetContext("beta")

	if m.PrevContext != "alpha" {
		t.Errorf("prev = %q after a redundant switch, want alpha", m.PrevContext)
	}
}

// a deleted context must not survive as this shell's `tsw -` target
func TestForgetLeavesNoTrace(t *testing.T) {
	m := &Meta{}

	m.SetNodes("doomed", []string{"10.0.0.1"})
	m.SetNodes("doomed", []string{"10.0.0.2"})
	m.SetNodes("keep", []string{"10.0.1.1"})
	m.AllNodes = map[string][]string{"doomed": {"10.0.0.1"}, "keep": {"10.0.1.1"}}

	m.SetContext("doomed")
	m.SetContext("keep")

	if m.PrevContext != "doomed" {
		t.Fatalf("prev = %q, want the context about to be deleted", m.PrevContext)
	}

	m.Forget("doomed")

	if m.PrevContext != "" {
		t.Errorf("prev = %q, want it cleared", m.PrevContext)
	}

	for name, got := range map[string][]string{
		"nodes":     m.Nodes["doomed"],
		"prevNodes": m.PrevNodes["doomed"],
		"allNodes":  m.AllNodes["doomed"],
	} {
		if len(got) != 0 {
			t.Errorf("%s still holds %v", name, got)
		}
	}

	if !slices.Equal(m.Nodes["keep"], []string{"10.0.1.1"}) {
		t.Errorf("nodes for the surviving context = %v", m.Nodes["keep"])
	}

	// deleting the context in use clears it, so the next switch does not record
	// a dead name as previous
	m.Forget("keep")

	if m.Context != "" {
		t.Errorf("context = %q, want it cleared", m.Context)
	}

	m.SetContext("fresh")

	if m.PrevContext != "" {
		t.Errorf("prev = %q after switching away from a deleted context", m.PrevContext)
	}
}

func TestSetNodesTracksPrevious(t *testing.T) {
	m := &Meta{}

	m.SetNodes("ctx", []string{"10.0.0.1", "10.0.0.2"})

	if len(m.PrevNodes["ctx"]) != 0 {
		t.Errorf("first selection recorded a previous set: %v", m.PrevNodes["ctx"])
	}

	m.SetNodes("ctx", []string{"10.0.0.3"})

	if !slices.Equal(m.PrevNodes["ctx"], []string{"10.0.0.1", "10.0.0.2"}) {
		t.Errorf("prev nodes = %v, want the first selection", m.PrevNodes["ctx"])
	}

	if !slices.Equal(m.Nodes["ctx"], []string{"10.0.0.3"}) {
		t.Errorf("nodes = %v, want the second selection", m.Nodes["ctx"])
	}
}

// session files embed client private keys
func TestSaveIsPrivate(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(EnvShellPID, strconv.Itoa(os.Getpid()))
	t.Setenv(EnvSessionID, "testsession")

	sess, err := Current()
	if err != nil {
		t.Fatal(err)
	}

	cfg := &taloscfg.Config{
		Context: "a",
		Contexts: map[string]*taloscfg.Context{
			"a": {Endpoints: []string{"a.example"}},
		},
	}

	if err := sess.Save(cfg); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{sess.ConfigPath, sess.MetaPath} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}

		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s has mode %o, want 600", filepath.Base(path), perm)
		}
	}

	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}

	if perm := st.Mode().Perm(); perm != 0o700 {
		t.Errorf("session directory has mode %o, want 700", perm)
	}

	back, err := sess.Config()
	if err != nil {
		t.Fatal(err)
	}

	if back.Context != "a" || back.Contexts["a"].Endpoints[0] != "a.example" {
		t.Errorf("round trip lost data: %+v", back)
	}
}

func TestGCReclaimsDeadShells(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}

	// pid 1 always exists; 4000000 is above every platform's max
	live := filepath.Join(dir, "sess-1-alive.yaml")
	dead := filepath.Join(dir, "sess-4000000-gone.yaml")

	for _, p := range []string{live, dead} {
		if err := os.WriteFile(p, []byte("context: x\ncontexts: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	n, err := GC("")
	if err != nil {
		t.Fatal(err)
	}

	if n != 1 {
		t.Errorf("reclaimed %d sessions, want 1", n)
	}

	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Errorf("dead shell's session survived GC")
	}

	if _, err := os.Stat(live); err != nil {
		t.Errorf("live shell's session was reclaimed: %v", err)
	}
}

func TestGCKeepsCaller(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())

	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}

	own := filepath.Join(dir, "sess-4000000-mine.yaml")
	if err := os.WriteFile(own, []byte("context: x\ncontexts: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := GC(own); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(own); err != nil {
		t.Errorf("GC deleted the caller's own session: %v", err)
	}
}

func TestCurrentRequiresShellIntegration(t *testing.T) {
	t.Setenv(EnvShellPID, "")
	t.Setenv(EnvSessionID, "")

	if _, err := Current(); err == nil {
		t.Fatal("expected ErrNoShell without the shell integration")
	}
}
