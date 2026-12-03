package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testEnv sandboxes CLOUDSDK_CONFIG at a fresh t.TempDir() and clears the
// other env vars gcloud-ctx reads, so tests don't inherit the running
// developer's shell environment.
func testEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLOUDSDK_CONFIG", dir)
	t.Setenv("CLOUDSDK_ACTIVE_CONFIG_NAME", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("GCLOUD_CTX_IGNORE_FZF", "1") // never launch the real fuzzy finder in tests
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("GCLOUD_CTX_NO_GLOBAL_SWITCH", "")
	if err := os.MkdirAll(filepath.Join(dir, "configurations"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// run executes the root command with args against dir (CLOUDSDK_CONFIG must
// already be set to dir by testEnv) and returns stdout, stderr, and the
// resulting error.
func run(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := NewRootCmd("test")
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(bytes.NewReader(nil))
	root.SetArgs(args)
	err = root.Execute()
	return outBuf.String(), errBuf.String(), err
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeDir creates path as a directory: used to make a config/ADC path
// unwritable-as-a-file (reads/writes of it fail with "is a directory"
// instead of a plain permission error), for tests exercising a mutation
// failing partway through a multi-step operation.
func writeDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func removeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// fileState is one file's content and modification time.
type fileState struct {
	content string
	modTime time.Time
}

// treeState records every regular file under dir (content + mtime), for
// asserting that a refused operation wrote nothing at all.
func treeState(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	state := map[string]fileState{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		state[rel] = fileState{content: string(data), modTime: info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// assertTreeUnchanged fails if any file under dir was added, removed, or
// rewritten since before was taken.
func assertTreeUnchanged(t *testing.T, dir string, before map[string]fileState) {
	t.Helper()
	after := treeState(t, dir)
	for path, b := range before {
		a, ok := after[path]
		switch {
		case !ok:
			t.Errorf("%s was removed", path)
		case a.content != b.content:
			t.Errorf("%s content changed: %q -> %q", path, b.content, a.content)
		case !a.modTime.Equal(b.modTime):
			t.Errorf("%s was rewritten (mtime %v -> %v)", path, b.modTime, a.modTime)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s was created", path)
		}
	}
}

func fileExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	if os.IsNotExist(err) {
		return false
	}
	t.Fatal(err)
	return false
}
