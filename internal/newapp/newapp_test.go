package newapp

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

var template = filepath.Join("..", "..", "skills", "build-from-model", "new-application")

// known are the placeholders TEMPLATE.md documents.
var known = map[string]bool{
	"__APP__": true, "__Name__": true, "__PACKAGE__": true, "__PACKAGE_PATH__": true,
	"__MODEL__": true, "__NAMESPACE__": true,
}

var sample = Values{App: "shop", Name: "Shop", Package: "org.example.shop", Model: "model.md", Namespace: "shop"}

// eachFile calls f with every file under root, its path relative to root, and its contents.
func eachFile(t *testing.T, root string, f func(rel string, data []byte)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		f(filepath.ToSlash(rel), data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func binary(data []byte) bool { return bytes.IndexByte(data, 0) >= 0 }

func TestTheTemplateNamesNoApplication(t *testing.T) {
	hotel := regexp.MustCompile(`(?i)hotel`)
	eachFile(t, template, func(rel string, data []byte) {
		if hotel.MatchString(rel) || (!binary(data) && hotel.Match(data)) {
			t.Errorf("%s names the reference application", rel)
		}
	})
}

func TestTheTemplateUsesOnlyDocumentedPlaceholders(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(template, "TEMPLATE.md"))
	if err != nil {
		t.Fatal(err)
	}
	for p := range known {
		if !bytes.Contains(doc, []byte("`"+p+"`")) {
			t.Errorf("TEMPLATE.md doesn't document %s", p)
		}
	}
	eachFile(t, template, func(rel string, data []byte) {
		if rel == "TEMPLATE.md" {
			return
		}
		for _, p := range Placeholder.FindAllString(rel, -1) {
			if !known[p] {
				t.Errorf("%s: unknown placeholder %s in its path", rel, p)
			}
		}
		if binary(data) {
			return
		}
		found := Placeholder.FindAllString(string(data), -1)
		if len(found) > 0 && !strings.HasSuffix(rel, ".tmpl") {
			t.Errorf("%s has placeholders (%v) but doesn't end in .tmpl, so they'd be copied as they are", rel, found)
		}
		for _, p := range found {
			if !known[p] {
				t.Errorf("%s: unknown placeholder %s", rel, p)
			}
		}
	})
}

func TestInstantiatingLeavesNoPlaceholder(t *testing.T) {
	dst := t.TempDir()
	if err := Instantiate(template, dst, sample); err != nil {
		t.Fatal(err)
	}
	eachFile(t, dst, func(rel string, data []byte) {
		if strings.HasSuffix(rel, ".tmpl") || rel == "TEMPLATE.md" {
			t.Errorf("%s was copied as it is", rel)
		}
		if Placeholder.MatchString(rel) || (!binary(data) && Placeholder.Match(data)) {
			t.Errorf("%s still has a placeholder", rel)
		}
	})
	for _, want := range []string{
		"emb.yaml", ".gitignore", "gradle/wrapper/gradle-wrapper.jar",
		"modules/shop-app/src/main/java/org/example/shop/app/ShopApplication.java",
		"modules/shop-core/src/main/java/org/example/shop/core/ShopDomainConfiguration.java",
	} {
		if _, err := os.Stat(filepath.Join(dst, want)); err != nil {
			t.Errorf("no %s", want)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dst, "gradlew")); err != nil || info.Mode()&0o111 == 0 {
			t.Error("gradlew isn't executable")
		}
	}
}

func TestBadValuesAreRefused(t *testing.T) {
	for _, v := range []Values{
		{App: "my-shop", Name: "Shop", Package: "com.shop", Model: "model.md", Namespace: "shop"},
		{App: "shop", Name: "shop", Package: "com.shop", Model: "model.md", Namespace: "shop"},
		{App: "shop", Name: "Shop", Package: "com.Shop", Model: "model.md", Namespace: "shop"},
		{App: "shop", Name: "Shop", Package: "com.shop", Model: "", Namespace: "shop"},
		{App: "shop", Name: "Shop", Package: "com.shop", Model: "model.md", Namespace: "Shop"},
	} {
		if err := Instantiate(template, t.TempDir(), v); err == nil {
			t.Errorf("%+v was accepted", v)
		}
	}
}

// TestTheNewApplicationBuilds makes an application from the template and the hotel model, generates
// the model's code into it with emb, and builds it with Gradle, tests included. It needs a JDK 25,
// and the network the first time Gradle runs, so it runs only when asked:
//
//	EMB_AXON_BUILD_NEW_APP=1 go test ./internal/newapp -run TestTheNewApplicationBuilds -v -timeout 30m
//
// emb and emb-axon are built from this module's own dependency graph, so they speak the same
// protocol. Set EMB_AXON_KEEP=1 to keep the application and print where it is.
func TestTheNewApplicationBuilds(t *testing.T) {
	if os.Getenv("EMB_AXON_BUILD_NEW_APP") == "" || testing.Short() {
		t.Skip("set EMB_AXON_BUILD_NEW_APP=1 to build an application from the template")
	}
	root := t.TempDir()
	if os.Getenv("EMB_AXON_KEEP") != "" {
		var err error
		if root, err = os.MkdirTemp("", "emb-axon-new-app-"); err != nil {
			t.Fatal(err)
		}
		t.Logf("application in %s", root)
	}
	app := filepath.Join(root, "app")
	bin := filepath.Join(root, "bin")

	run(t, ".", nil, 5*time.Minute, "go", "build", "-o", filepath.Join(bin, exe("emb")), "github.com/howarddierking/event-model-cli/cmd/emb")
	run(t, ".", nil, 5*time.Minute, "go", "build", "-o", filepath.Join(bin, exe("emb-axon")), "../../cmd/emb-axon")

	const model = "blueprint_dsl_dcb.md"
	v := Values{App: "hotel", Name: "Hotel", Package: "com.hotel", Model: model, Namespace: "hotel"}
	if err := Instantiate(template, app, v); err != nil {
		t.Fatal(err)
	}
	testdata := filepath.Join("..", "..", "testdata", "hotel")
	copyTree(t, testdata, app)

	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	run(t, app, env, 2*time.Minute, "emb", "generate")
	if _, err := os.Stat(filepath.Join(app, "modules/hotel-core/src/generated/java/com/hotel/core/shared/HotelTags.java")); err != nil {
		t.Fatal("emb generate wrote no tags class")
	}
	gradlew := "./gradlew"
	if runtime.GOOS == "windows" {
		gradlew = "gradlew.bat"
	}
	run(t, app, env, 25*time.Minute, gradlew, "build", "--no-daemon", "--console=plain")
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func run(t *testing.T, dir string, env []string, timeout time.Duration, name string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, resolve(name, env), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s in %s: %v\n%s", name, strings.Join(args, " "), dir, err, out)
	}
	if testing.Verbose() {
		t.Logf("%s %s:\n%s", name, strings.Join(args, " "), tail(out, 40))
	}
}

// resolve finds name on the PATH env gives, if it gives one: exec.Command looks only at this
// process's PATH.
func resolve(name string, env []string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if path, ok := strings.CutPrefix(env[i], "PATH="); ok {
			for _, dir := range filepath.SplitList(path) {
				if p, err := exec.LookPath(filepath.Join(dir, exe(name))); err == nil {
					return p
				}
			}
			break
		}
	}
	return name
}

func tail(out []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	eachFile(t, src, func(rel string, data []byte) {
		out := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			t.Fatal(err)
		}
	})
}
