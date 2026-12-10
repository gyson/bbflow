package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestScreenshots checks that the screenshots of docs/images/ are up to date. It runs
// scripts/screenshots.mjs --check. See "Screenshots" in docs/DEVELOPMENT.md.
func TestScreenshots(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two executables, and starts a real server and Google Chrome")
	}
	// The Checks workflow sets CI. There, a missing program fails the test.
	for _, program := range []string{"node", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if _, err := exec.LookPath(program); err != nil && os.Getenv("CI") == "" {
			t.Skipf("needs %s: %v", program, err)
		}
	}
	t.Parallel()
	statFiles(t)
	bin := build(t)
	output, err := exec.Command("node", filepath.Join("..", "..", "scripts", "screenshots.mjs"), "--check", "--bin", bin).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

// statFiles reads the status of each file of the repository that Git does not ignore, and
// of each file of the built frontend. go test reuses a passed result while the files that
// the test reads keep their size and modification time. The builds and the script read
// their files in other processes, and go test does not see those reads.
func statFiles(t *testing.T) {
	t.Helper()
	root := filepath.Join("..", "..")
	list, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("list the files of the repository: %v", err)
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(list), "\x00"), "\x00") {
		_, _ = os.Stat(filepath.Join(root, name))
	}
	// The build of bbflow embeds the frontend of make web-build, which Git ignores.
	err = filepath.WalkDir(filepath.Join(root, "internal", "webui", "dist"), func(path string, _ fs.DirEntry, err error) error {
		if err == nil {
			_, err = os.Stat(path)
		}
		return err
	})
	if err != nil {
		t.Fatalf("read the built frontend: %v", err)
	}
}

// build builds bbflow and bbflow-demo in a temporary folder, and returns the folder.
func build(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	for name, pkg := range map[string]string{"bbflow": "bbflow/cmd/bbflow", "bbflow-demo": "."} {
		// The servers of the tests do not add native menus.
		command := exec.Command("go", "build", "-ldflags=-X main.menuBar=off", "-o", filepath.Join(bin, name), pkg)
		command.Env = append(os.Environ(), "CGO_ENABLED=0")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, output)
		}
	}
	return bin
}
