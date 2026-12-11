package handler

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/worktreediff"
)

func TestIssueChangedFilesGroupsVisibleSubtree(t *testing.T) {
	f := newPrivateProjectFixture(t)
	parent := f.publicIssue
	dbfx.Exec(t, `UPDATE issue SET parent_issue_id = $1 WHERE id = $2`, parent, f.secretIssue)
	first := dbfx.Issue(t, "First visible child", testutil.Cols{"parent_issue_id": parent})
	second := dbfx.Issue(t, "Second visible child", testutil.Cols{"parent_issue_id": parent})
	third := dbfx.Issue(t, "Third visible child", testutil.Cols{"parent_issue_id": parent})
	empty := dbfx.Issue(t, "Inspected worktree without edits")
	uncaptured := dbfx.Issue(t, "Runtime has not reported a worktree")
	runtimeID := dbfx.Runtime(t, "changed files runtime")
	agentID := dbfx.Agent(t, "changed files agent", runtimeID)
	generation := time.Now().UTC().Truncate(time.Microsecond)
	treeID := strings.Repeat("a", 64)
	report := func(taskID string, dispatched time.Time, files ...worktreediff.File) *testutil.Response {
		t.Helper()
		if files == nil {
			files = []worktreediff.File{}
		}
		r := newOwnerDaemonRequest(http.MethodPost, "/api/daemon/tasks/"+taskID+"/worktree-diffs", map[string]any{
			"dispatched_at": dispatched, "final": true,
			"worktrees": []worktreediff.Worktree{{ID: treeID, RepositoryID: strings.Repeat("b", 64), Repository: "demo", Files: files}},
		})
		return testutil.Call(t, testHandler.ReportTaskWorktreeDiff, withURLParam(r, "taskId", taskID))
	}
	taskFor := func(issueID string) string {
		t.Helper()
		id := dbfx.Task(t, agentID, testutil.Cols{
			"issue_id": issueID, "runtime_id": runtimeID, "status": "running",
			"dispatched_at": generation, "started_at": generation,
		})
		dbfx.Cleanup(t, `DELETE FROM task_worktree_diff WHERE task_id = $1`, id)
		return id
	}
	firstTask, secondTask, thirdTask, privateTask := taskFor(first), taskFor(second), taskFor(third), taskFor(f.secretIssue)
	emptyTask := taskFor(empty)
	get := func(id, user string) issueChangedFilesResponse {
		t.Helper()
		var out issueChangedFilesResponse
		r := asUser(newRequest(http.MethodGet, "/api/issues/"+id+"/changed-files", nil), user)
		testutil.Call(t, testHandler.ListIssueChangedFiles, withURLParam(r, "id", id)).Want(http.StatusOK).JSON(&out)
		return out
	}
	if got := get(parent, f.outsider); got.Available || len(got.Files) != 0 {
		t.Fatalf("before capture = %+v", got)
	}
	counts := func(user string) map[string]issueChangedFileCount {
		t.Helper()
		r := asUser(newRequest(http.MethodPost, "/api/issues/changed-file-counts", map[string]any{
			"issue_ids": []string{parent, first, f.secretIssue, empty, uncaptured},
		}), user)
		var out map[string]issueChangedFileCount
		testutil.Call(t, testHandler.ListIssueChangedFileCounts, r).Want(http.StatusOK).JSON(&out)
		return out
	}
	if got := counts(f.outsider); len(got) != 0 {
		t.Fatalf("uncaptured issues have no count, got %+v", got)
	}
	report(firstTask, generation, worktreediff.File{Path: "shared.ts", Status: "M", Patch: "+from first"},
		worktreediff.File{Path: "first.ts", Status: "A"}).Want(http.StatusNoContent)
	report(secondTask, generation, worktreediff.File{Path: "second.ts", Status: "A"},
		worktreediff.File{Path: "config.ts", Status: "A"}).Want(http.StatusNoContent)
	report(thirdTask, generation, worktreediff.File{Path: "third.ts", Status: "A"},
		worktreediff.File{Path: "style.css", Status: "A"}).Want(http.StatusNoContent)
	report(privateTask, generation, worktreediff.File{Path: "private.ts", Status: "A"}).Want(http.StatusNoContent)
	report(emptyTask, generation).Want(http.StatusNoContent)

	if got := get(parent, f.outsider); !got.Available || len(got.Files) != 6 {
		t.Fatalf("parent captures six distinct visible paths, got %+v", got)
	}
	if got := counts(f.outsider); len(got) != 3 || got[parent] != (issueChangedFileCount{Count: 6}) ||
		got[first] != (issueChangedFileCount{Count: 2}) || got[empty] != (issueChangedFileCount{}) {
		t.Fatalf("batch should count visible, captured issues independently, got %+v", got)
	}
	report(secondTask, generation, worktreediff.File{Path: "shared.ts", Status: "A", Patch: "+from second"},
		worktreediff.File{Path: "config.ts", Status: "A"}).Want(http.StatusNoContent)
	report(firstTask, generation.Add(-time.Second), worktreediff.File{Path: "stale.ts", Status: "A"}).Want(http.StatusConflict)
	report(firstTask, generation, worktreediff.File{Path: "../outside", Status: "A"}).Want(http.StatusBadRequest)
	got := get(parent, f.outsider)
	if len(got.Files) != 5 {
		t.Fatalf("parent should group the shared path, got %+v", got)
	}
	if got := counts(f.outsider)[parent]; got != (issueChangedFileCount{Count: 5}) {
		t.Fatalf("batch must deduplicate the same repository and path, got %+v", got)
	}
	found := false
	for _, file := range got.Files {
		if file.Path == "shared.ts" {
			found = true
			origins := make(map[string]changedFileSource)
			for _, source := range file.Sources {
				origins[source.TaskID] = source
			}
			if len(origins) != 2 || origins[firstTask].Status != "M" || origins[secondTask].Status != "A" ||
				origins[firstTask].IssueIdentifier == origins[secondTask].IssueIdentifier {
				t.Fatalf("shared path has wrong sources: %+v", origins)
			}
		}
	}
	if !found {
		t.Fatal("shared path missing")
	}
	if own := get(first, f.outsider); len(own.Files) != 2 {
		t.Fatalf("child includes sibling paths: %+v", own)
	}
	if own := get(parent, f.insider); len(own.Files) != 6 {
		t.Fatalf("authorized member should see private child: %+v", own)
	}
	if got := counts(f.insider); got[parent].Count != 6 || got[f.secretIssue].Count != 1 {
		t.Fatalf("project member should see private changes, got %+v", got)
	}

	partial := newOwnerDaemonRequest(http.MethodPost, "/api/daemon/tasks/"+thirdTask+"/worktree-diffs", map[string]any{
		"dispatched_at": generation, "incomplete": true,
		"worktrees": []worktreediff.Worktree{{ID: treeID, RepositoryID: strings.Repeat("c", 64),
			Repository: "other demo repo", Files: []worktreediff.File{{Path: "shared.ts", Status: "M"}}}},
	})
	testutil.Call(t, testHandler.ReportTaskWorktreeDiff, withURLParam(partial, "taskId", thirdTask)).Want(http.StatusNoContent)
	if got := counts(f.outsider)[parent]; got != (issueChangedFileCount{Count: 4, Incomplete: true}) {
		t.Fatalf("same path in a different repo counts separately and partial captures flag the parent, got %+v", got)
	}

	patch := func(issueID, taskID, path string) *testutil.Response {
		t.Helper()
		params := url.Values{"worktree": {treeID}, "path": {path}}
		r := asUser(newRequest(http.MethodGet, "/api/issues/"+issueID+"/changed-files/"+taskID+"?"+params.Encode(), nil), f.outsider)
		r = testutil.WithURLParams(r, "id", issueID, "taskId", taskID)
		return testutil.Call(t, testHandler.GetIssueChangedFilePatch, r)
	}
	for taskID, text := range map[string]string{firstTask: "+from first", secondTask: "+from second"} {
		var file worktreediff.File
		patch(parent, taskID, "shared.ts").Want(http.StatusOK).JSON(&file)
		if file.Patch != text {
			t.Errorf("patch %s = %q, want %q", taskID, file.Patch, text)
		}
	}
	patch(parent, privateTask, "private.ts").Want(http.StatusNotFound)
	patch(first, secondTask, "shared.ts").Want(http.StatusNotFound)
}
