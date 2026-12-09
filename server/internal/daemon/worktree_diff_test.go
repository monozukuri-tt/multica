package daemon

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/worktreediff"
)

func TestRunTaskReportsFinalWorktreeDiffBeforeRemoval(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script agent fixture is POSIX-only")
	}
	fakeBin := filepath.Join(t.TempDir(), "claude")
	writeTestExecutable(t, fakeBin, []byte(`#!/bin/sh
IFS= read -r _
printf 'export const enabled = true;\n' > feature.ts
printf '%s\n' '{"type":"system","session_id":"fixture-diff"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"fixture-diff","result":"done"}'
`))
	snapshots := make(chan worktreediff.Snapshot, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/daemon/tasks/fixture-task/worktree-diffs" {
			var snapshot worktreediff.Snapshot
			if err := json.NewDecoder(r.Body).Decode(&snapshot); err != nil {
				t.Error(err)
				http.Error(w, "invalid snapshot", http.StatusBadRequest)
				return
			}
			snapshots <- snapshot
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := &Daemon{
		client: NewClient(srv.URL), logger: logger, localPathLocks: NewLocalPathLocker(),
		workspaces: make(map[string]*workspaceState), activeEnvRoots: make(map[string]int),
		cfg: Config{
			DaemonID: "fixture-daemon", WorkspacesRoot: t.TempDir(), AgentTimeout: 5 * time.Second,
			ServerBaseURL: srv.URL, Agents: map[string]AgentEntry{"claude": {Path: fakeBin}},
		},
	}
	ref, err := json.Marshal(localDirectoryRef{
		LocalPath: createDaemonTestRepo(t), DaemonID: d.cfg.DaemonID, ExecutionMode: localDirectoryModeWorktree,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := Task{
		ID: "fixture-task", WorkspaceID: "fixture-workspace", IssueID: "fixture-issue", IssueIdentifier: "FIX-1",
		RuntimeID: "fixture-runtime", AgentID: "fixture-agent", AuthToken: "mat_fixture",
		DispatchedAt:     time.Now().UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
		Agent:            &AgentData{ID: "fixture-agent", Name: "Fixture"},
		ProjectResources: []ProjectResourceData{{ID: "fixture-repo", ResourceType: localDirectoryResourceType, ResourceRef: ref}},
	}
	result, err := d.runTask(t.Context(), task, "claude", 0, logger)
	if err != nil || result.Status != "completed" || result.BranchName == "" {
		t.Fatalf("run = %+v, %v", result, err)
	}
	close(snapshots)
	for snapshot := range snapshots {
		if !snapshot.Final {
			continue
		}
		if len(snapshot.Worktrees) != 1 || len(snapshot.Worktrees[0].Files) != 1 {
			t.Fatalf("final snapshot = %+v", snapshot)
		}
		file := snapshot.Worktrees[0].Files[0]
		if file.Path != "feature.ts" || file.Status != "A" || !strings.Contains(file.Patch, "+export const enabled = true;") {
			t.Fatalf("final diff = %+v", file)
		}
		return
	}
	t.Fatal("worktree was finalized without reporting a final diff")
}
