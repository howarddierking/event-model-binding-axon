// Package newapp instantiates the build-from-model skill's new-application template
// (skills/build-from-model/new-application), as TEMPLATE.md there describes: copy every file
// except TEMPLATE.md, substitute the placeholders in each file ending in .tmpl and drop the
// suffix, and substitute them in every path. Files without .tmpl are copied byte for byte, with
// their mode.
//
// The skill does this by hand; this package is how the binding's tests check that the template
// makes an application that builds.
package newapp

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Values are what the placeholders stand for.
type Values struct {
	App       string // __APP__: lower-case app name, e.g. "shop"
	Name      string // __Name__: the same in PascalCase, e.g. "Shop"
	Package   string // __PACKAGE__: the Java base package, e.g. "com.shop"
	Model     string // __MODEL__: the model's markdown file, relative to the root
	Namespace string // __NAMESPACE__: the events namespace
}

var (
	appRe       = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	nameRe      = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	packageRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	namespaceRe = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

	// Placeholder matches anything left over that looks like a placeholder.
	Placeholder = regexp.MustCompile(`__[A-Za-z_]+__`)
)

// Validate reports a value the application can't be built with.
func (v Values) Validate() error {
	switch {
	case !appRe.MatchString(v.App):
		return fmt.Errorf("app %q must be lower-case letters and digits", v.App)
	case !nameRe.MatchString(v.Name):
		return fmt.Errorf("name %q must be PascalCase letters and digits", v.Name)
	case !packageRe.MatchString(v.Package):
		return fmt.Errorf("package %q is not a Java package name", v.Package)
	case v.Model == "" || filepath.IsAbs(v.Model):
		return fmt.Errorf("model %q must be a path relative to the application's root", v.Model)
	case !namespaceRe.MatchString(v.Namespace):
		return fmt.Errorf("namespace %q must be lower-case letters and digits", v.Namespace)
	}
	return nil
}

func (v Values) replacer() *strings.Replacer {
	return strings.NewReplacer(
		"__APP__", v.App,
		"__Name__", v.Name,
		"__PACKAGE_PATH__", strings.ReplaceAll(v.Package, ".", "/"),
		"__PACKAGE__", v.Package,
		"__MODEL__", filepath.ToSlash(v.Model),
		"__NAMESPACE__", v.Namespace,
	)
}

// Instantiate writes the application the template at src makes into dst.
func Instantiate(src, dst string, v Values) error {
	if err := v.Validate(); err != nil {
		return err
	}
	r := v.replacer()
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() || rel == "TEMPLATE.md" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".tmpl") {
			rel = strings.TrimSuffix(rel, ".tmpl")
			data = []byte(r.Replace(string(data)))
		}
		out := filepath.Join(dst, filepath.FromSlash(r.Replace(filepath.ToSlash(rel))))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, info.Mode().Perm())
	})
}
