package nickguard_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// leakStrictEnv, when set to a non-empty value, turns the skips of
// TestNoForbiddenStrings into failures. CI sets it, so the test cannot pass
// silently there.
const leakStrictEnv = "NICKGUARD_LEAK_STRICT"

// forbiddenEnv names the environment variable with the strings that must
// not appear in any tracked file: a comma-separated list, compared in any
// letter case. The list is kept out of the repository; CI passes it from a
// repository secret.
const forbiddenEnv = "NICKGUARD_FORBIDDEN"

// parseForbidden splits the value of forbiddenEnv into lower-case strings,
// dropping empty entries.
func parseForbidden(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func TestParseForbidden(t *testing.T) {
	got := parseForbidden(" Foo, ,BAR,,Ünï ")
	want := []string{"foo", "bar", "ünï"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("parseForbidden = %q, want %q", got, want)
	}
	if got := parseForbidden(" , "); len(got) != 0 {
		t.Errorf("parseForbidden of separators only = %q, want none", got)
	}
}

// leakSkip skips the test, or fails it in strict mode.
func leakSkip(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv(leakStrictEnv) != "" {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}

// TestNoForbiddenStrings checks that no file tracked by git contains a
// forbidden string in any letter case, in its name or in its content. It is
// skipped when the list is not given, or when git or the repository is not
// available, for example when the module is used from the module cache.
func TestNoForbiddenStrings(t *testing.T) {
	needles := parseForbidden(os.Getenv(forbiddenEnv))
	if len(needles) == 0 {
		leakSkip(t, "%s is empty", forbiddenEnv)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		leakSkip(t, "git not found: %v", err)
	}
	wd, err := os.Getwd()
	if err != nil {
		leakSkip(t, "working directory: %v", err)
	}
	top, err := exec.Command(git, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		leakSkip(t, "not a git repository: %v", err)
	}
	root := strings.TrimSpace(string(top))
	if !sameDir(root, wd) {
		leakSkip(t, "the repository root %s is not the module root %s", root, wd)
	}
	cmd := exec.Command(git, "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		leakSkip(t, "git ls-files: %v", err)
	}

	files := 0
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" {
			continue
		}
		for _, s := range needles {
			if strings.Contains(strings.ToLower(name), s) {
				t.Errorf("tracked file name %q contains a forbidden string", name)
			}
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			// Deleted in the work tree, a broken link or a submodule
			// directory: there is no content to check.
			t.Logf("skip %s: %v", name, err)
			continue
		}
		files++
		lower := bytes.ToLower(data)
		for _, s := range needles {
			if i := bytes.Index(lower, []byte(s)); i >= 0 {
				line := 1 + bytes.Count(lower[:i], []byte("\n"))
				t.Errorf("%s:%d contains a forbidden string", name, line)
			}
		}
	}
	if files == 0 {
		leakSkip(t, "git ls-files returned no readable files")
	}
}

// sameDir reports whether a and b name the same directory.
func sameDir(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	return filepath.Clean(ra) == filepath.Clean(rb)
}
