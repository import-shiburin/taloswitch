package source

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v4"
)

// edits the node tree rather than re-serialising taloscfg.Config: machinery
// drops comments and every key it does not model, which would rewrite contexts
// the user never asked to touch.

type Result struct {
	// context the file's `context:` was repointed at; empty if it was untouched
	Repointed string
	Remaining int
}

// Delete removes a context from the file it was read from.
func Delete(o Origin) (Result, error) {
	var res Result

	b, err := os.ReadFile(o.Path)
	if err != nil {
		return res, fmt.Errorf("reading %s: %w", o.Path, err)
	}

	doc, err := parseSingleDoc(b, o.Path)
	if err != nil {
		return res, err
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return res, fmt.Errorf("%s is not a talosconfig mapping", o.Path)
	}

	contexts := mapValue(root, "contexts")
	if contexts == nil || contexts.Kind != yaml.MappingNode {
		return res, fmt.Errorf("%s has no contexts to delete from", o.Path)
	}

	i := mapIndex(contexts, o.Original)
	if i < 0 {
		return res, fmt.Errorf("context %q is no longer in %s", o.Original, o.Path)
	}

	indent := detectIndent(root, contexts)

	contexts.Content = slices.Delete(contexts.Content, i, i+2)
	res.Remaining = len(contexts.Content) / 2

	// a dangling `context:` would leave talosctl with no current context
	if current := mapValue(root, "context"); current != nil && current.Value == o.Original {
		res.Repointed = firstKey(contexts)
		current.Value = res.Repointed
		current.Tag = "!!str"
		current.Style = 0
	}

	out, err := encode(doc, indent)
	if err != nil {
		return res, fmt.Errorf("serialising %s: %w", o.Path, err)
	}

	if err := replace(o.Path, out); err != nil {
		return res, err
	}

	return res, nil
}

// machinery reads only the first document, so rewriting a multi-document file
// would silently drop the rest
func parseSingleDoc(b []byte, path string) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))

	var doc yaml.Node

	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s is empty", path)
		}

		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("%s is not a YAML document", path)
	}

	var next yaml.Node

	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("refusing to edit %s: it holds more than one YAML document", path)
	}

	return &doc, nil
}

func encode(doc *yaml.Node, indent int) ([]byte, error) {
	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(indent)

	if err := enc.Encode(doc); err != nil {
		enc.Close() //nolint:errcheck

		return nil, err
	}

	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func mapIndex(mapping *yaml.Node, key string) int {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return i
		}
	}

	return -1
}

func mapValue(mapping *yaml.Node, key string) *yaml.Node {
	if i := mapIndex(mapping, key); i >= 0 {
		return mapping.Content[i+1]
	}

	return nil
}

func firstKey(mapping *yaml.Node) string {
	if len(mapping.Content) == 0 {
		return ""
	}

	return mapping.Content[0].Value
}

// the encoder indents every level uniformly, so a file written with two spaces
// would come back reindented in full
func detectIndent(root, contexts *yaml.Node) int {
	const fallback = 4

	if len(contexts.Content) == 0 {
		return fallback
	}

	key := mapIndex(root, "contexts")
	if key < 0 {
		return fallback
	}

	indent := contexts.Content[0].Column - root.Content[key].Column
	if indent < 1 || indent > 10 {
		return fallback
	}

	return indent
}

// keeps the file's mode, and follows a symlink instead of replacing it: a
// talosconfig is often linked in from a dotfiles repo
func replace(path string, b []byte) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}

	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".taloswitch-*")
	if err != nil {
		return fmt.Errorf("creating temp file next to %s: %w", path, err)
	}

	defer os.Remove(tmp.Name()) //nolint:errcheck // no-op once renamed

	if err := tmp.Chmod(mode); err != nil {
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
