package execenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/worktreediff"
)

func TestReadWorktreeDiff(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	writeFile(t, filepath.Join(repo, "user-draft.txt"), "user draft\n")
	writeFile(t, filepath.Join(repo, "rename.txt"), "rename me\n")
	writeFile(t, filepath.Join(repo, "delete.txt"), "delete me\n")
	writeFile(t, filepath.Join(repo, "file-to-dir"), "former file\n")
	writeFile(t, filepath.Join(repo, ".gitignore"), "*.ignored\n")
	wt := prepareForTest(t, repo)
	t.Cleanup(func() { wt.Discard(worktreeTestLogger()) })

	writeFile(t, filepath.Join(wt.Path, "committed.txt"), "already committed\n")
	gitRun(t, wt.Path, "add", "--", "committed.txt")
	gitRun(t, wt.Path, "commit", "-m", "agent commit")
	writeFile(t, filepath.Join(wt.Path, "tracked.txt"), "staged\nfirst version\n")
	gitRun(t, wt.Path, "add", "--", "tracked.txt")
	writeFile(t, filepath.Join(wt.Path, "tracked.txt"), "staged\nworking tree version\n")
	gitRun(t, wt.Path, "mv", "--", "rename.txt", "renamed.txt")
	gitRun(t, wt.Path, "rm", "--", "delete.txt", "file-to-dir")
	writeFile(t, filepath.Join(wt.Path, "file-to-dir", "child.txt"), "new child\n")
	writeFile(t, filepath.Join(wt.Path, "[new] file.txt"), "new line\n")
	writeFile(t, filepath.Join(wt.Path, "skip.ignored"), "ignored\n")
	sidecar := filepath.Join(wt.Path, "runtime.json")
	writeFile(t, sidecar, "runtime-owned file\n")
	index := gitRun(t, wt.Path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	filesLeft, bytesLeft := worktreediff.MaxFiles, worktreediff.MaxTotalPatchBytes
	files, incomplete, err := ReadWorktreeDiff(t.Context(), wt.Path, wt.BaseCommit, t.TempDir(), []string{sidecar}, &filesLeft, &bytesLeft)
	if err != nil || incomplete {
		t.Fatalf("capture: incomplete=%v, err=%v", incomplete, err)
	}
	after, err := os.ReadFile(index)
	if err != nil || string(before) != string(after) {
		t.Fatal("capture modified the agent's index")
	}
	want := map[string]struct{ status, path, patch string }{
		"file-to-dir":           {"D", "", "-former file"},
		"file-to-dir/child.txt": {"A", "", "+new child"},
		"committed.txt":         {"A", "", "+already committed"},
		"tracked.txt":           {"M", "", "+working tree version"},
		"renamed.txt":           {"R", "rename.txt", "rename from rename.txt"},
		"delete.txt":            {"D", "", "-delete me"},
		"[new] file.txt":        {"A", "", "+new line"},
	}
	if len(files) != len(want) {
		t.Fatalf("changed files = %+v, want %d", files, len(want))
	}
	for _, file := range files {
		expected, found := want[file.Path]
		if file.Path == "file-to-dir" && strings.Contains(file.Patch, "+new child") {
			t.Error("deleted file patch includes a separate file in the new directory")
		}
		if !found || file.Status != expected.status || file.OldPath != expected.path || !strings.Contains(file.Patch, expected.patch) {
			t.Errorf("unexpected file diff = %+v", file)
		}
	}
}
