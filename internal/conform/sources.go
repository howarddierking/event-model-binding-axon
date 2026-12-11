package conform

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// source is one Java file, read for the conformance check. The check reads Java as text: it
// looks for declarations it can recognise reliably, not for a full parse.
type source struct {
	path string // as reported in diagnostics
	pkg  string // from its package declaration
	text string
}

// line returns the 1-based line number of byte offset i.
func (s source) line(i int) int { return strings.Count(s.text[:i], "\n") + 1 }

var packageRe = regexp.MustCompile(`(?m)^package\s+([\w.]+)\s*;`)

// readSources reads every .java file under root. A missing root is an empty one.
func readSources(root string) ([]source, error) {
	var out []source
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == root {
				return filepath.SkipDir
			}
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".java" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s := source{path: path, text: string(data)}
		if g := packageRe.FindStringSubmatch(s.text); g != nil {
			s.pkg = g[1]
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

func inPackage(all []source, pkg string) []source {
	var out []source
	for _, s := range all {
		if s.pkg == pkg {
			out = append(out, s)
		}
	}
	return out
}

// className is the top-level class a file declares, by Java's file-naming rule.
func className(s source) string {
	return strings.TrimSuffix(filepath.Base(s.path), ".java")
}
