package picker

import (
	"errors"
	"slices"
	"testing"
)

// fzf(1) on --expect: "fzf will print the name of the key pressed as the first
// line of its output (or as the second line if --print-query is also used)"
func TestParseFzf(t *testing.T) {
	tests := []struct {
		name   string
		out    string
		expect bool
		want   Selection
		err    error
	}{
		{
			name: "plain pick without actions",
			out:  "prod\t* prod  10.0.0.1\n",
			want: Selection{Values: []string{"prod"}},
		},
		{
			name:   "enter leaves the key line empty",
			out:    "pr\n\nprod\t* prod  10.0.0.1\n",
			expect: true,
			want:   Selection{Values: []string{"prod"}, Query: "pr"},
		},
		{
			name:   "action key with the query that found it",
			out:    "sta\nctrl-x\nstaging\t  staging  10.0.1.1\n",
			expect: true,
			want:   Selection{Values: []string{"staging"}, Action: "ctrl-x", Query: "sta"},
		},
		{
			name:   "empty query still occupies its line",
			out:    "\nctrl-x\nstaging\t  staging\n",
			expect: true,
			want:   Selection{Values: []string{"staging"}, Action: "ctrl-x"},
		},
		{
			name: "multi select",
			out:  "a\t  a\nb\t  b\n",
			want: Selection{Values: []string{"a", "b"}},
		},
		{
			name:   "an action with nothing highlighted is not a selection",
			out:    "nomatch\nctrl-x\n",
			expect: true,
			err:    ErrAborted,
		},
		{
			name: "no output at all",
			out:  "",
			err:  ErrAborted,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFzf(tt.out, tt.expect)

			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}

			if tt.err != nil {
				return
			}

			if !slices.Equal(got.Values, tt.want.Values) {
				t.Errorf("Values = %v, want %v", got.Values, tt.want.Values)
			}

			if got.Action != tt.want.Action {
				t.Errorf("Action = %q, want %q", got.Action, tt.want.Action)
			}

			if got.Query != tt.want.Query {
				t.Errorf("Query = %q, want %q", got.Query, tt.want.Query)
			}
		})
	}
}

// the fallback cannot be reached by ctrl-x, so it must not advertise it
func TestHeaderNamesTheReachableKey(t *testing.T) {
	opts := Options{
		Header:  "current: prod",
		Actions: []Action{{Key: "ctrl-x", Word: "d", Label: "delete"}},
	}

	fzf := header(opts, func(a Action) string { return a.Key })
	if want := "current: prod — ctrl-x to delete"; fzf != want {
		t.Errorf("fzf header = %q, want %q", fzf, want)
	}

	fallback := header(opts, func(a Action) string { return a.Word + " <n>" })
	if want := "current: prod — d <n> to delete"; fallback != want {
		t.Errorf("fallback header = %q, want %q", fallback, want)
	}

	if got := header(Options{Header: "current: prod"}, nil); got != "current: prod" {
		t.Errorf("header without actions = %q, want it unchanged", got)
	}
}
