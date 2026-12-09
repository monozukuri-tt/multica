package handler

import (
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/worktreediff"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func (h *Handler) ReportTaskWorktreeDiff(w http.ResponseWriter, r *http.Request) {
	task, workspaceID, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	if !task.IssueID.Valid {
		writeError(w, http.StatusNotFound, "issue task not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, worktreediff.MaxReportBytes)
	var req struct {
		DispatchedAt time.Time `json:"dispatched_at"`
		worktreediff.Snapshot
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DispatchedAt.IsZero() ||
		req.DispatchedAt.Nanosecond()%1000 != 0 || !validWorktreeSnapshot(req.Snapshot) {
		writeError(w, http.StatusBadRequest, "invalid changed files snapshot")
		return
	}
	snapshot, err := json.Marshal(req.Snapshot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode changed files")
		return
	}
	for i := range req.Worktrees {
		for j := range req.Worktrees[i].Files {
			req.Worktrees[i].Files[j].Patch = ""
		}
	}
	manifest, err := json.Marshal(req.Snapshot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode changed files")
		return
	}
	count, err := h.Queries.UpsertTaskWorktreeDiff(r.Context(), db.UpsertTaskWorktreeDiffParams{
		TaskID: task.ID, IssueID: task.IssueID, RuntimeID: task.RuntimeID, WorkspaceID: parseUUID(workspaceID),
		DispatchedAt: pgtype.Timestamptz{Time: req.DispatchedAt, Valid: true}, Manifest: manifest, Snapshot: snapshot,
	})
	if err != nil {
		slog.Warn("store changed files failed", "task_id", uuidToString(task.ID), "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store changed files")
		return
	}
	if count == 0 {
		writeError(w, http.StatusConflict, "task claim is stale")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validWorktreeSnapshot(s worktreediff.Snapshot) bool {
	if s.Worktrees == nil || len(s.Worktrees) > worktreediff.MaxWorktrees {
		return false
	}
	count, patchBytes := 0, 0
	worktrees := make(map[string]bool, len(s.Worktrees))
	for _, tree := range s.Worktrees {
		if !validDiffID(tree.ID) || !validDiffID(tree.RepositoryID) || worktrees[tree.ID] ||
			tree.Repository == "" || !validDiffText(tree.Repository) || !validDiffText(tree.Branch) || tree.Files == nil {
			return false
		}
		worktrees[tree.ID] = true
		count += len(tree.Files)
		files := make(map[string]bool, len(tree.Files))
		for _, file := range tree.Files {
			if !validDiffPath(file.Path) || files[file.Path] ||
				(file.OldPath != "" && !validDiffPath(file.OldPath)) ||
				len(file.Status) != 1 || !strings.Contains("ACDMRTUXB", file.Status) ||
				len(file.Patch) > worktreediff.MaxPatchBytes || strings.ContainsRune(file.Patch, 0) {
				return false
			}
			patchBytes += len(file.Patch)
			files[file.Path] = true
		}
	}
	return count <= worktreediff.MaxFiles && patchBytes <= worktreediff.MaxTotalPatchBytes
}

func validDiffID(id string) bool {
	if len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func validDiffText(text string) bool {
	return len(text) <= worktreediff.MaxPathBytes && !strings.ContainsRune(text, 0)
}

func validDiffPath(name string) bool {
	return validDiffText(name) && !path.IsAbs(name) && name != ".." && name != "." &&
		!strings.HasPrefix(name, "../") && path.Clean(name) == name
}

type changedFileSource struct {
	TaskID          string `json:"task_id"`
	WorktreeID      string `json:"worktree_id"`
	IssueIdentifier string `json:"issue_identifier"`
	Branch          string `json:"branch,omitempty"`
	Status          string `json:"status"`
	OldPath         string `json:"old_path,omitempty"`
	Omitted         bool   `json:"omitted,omitempty"`
	Final           bool   `json:"final"`
	CapturedAt      string `json:"captured_at"`
}

type issueChangedFile struct {
	Path         string              `json:"path"`
	RepositoryID string              `json:"repository_id"`
	Repository   string              `json:"repository"`
	Sources      []changedFileSource `json:"sources"`
}

type issueChangedFilesResponse struct {
	Available  bool               `json:"available"`
	Incomplete bool               `json:"incomplete"`
	Files      []issueChangedFile `json:"files"`
}

type changedFileKey struct{ repo, path string }

type changedFilesGroup struct {
	available  bool
	incomplete bool
	files      map[changedFileKey]issueChangedFile
}

func (g *changedFilesGroup) add(row db.ListIssueWorktreeDiffsRow, includeSources bool) error {
	var manifest worktreediff.Snapshot
	if err := json.Unmarshal(row.Payload, &manifest); err != nil {
		return err
	}
	g.available = g.available || len(manifest.Worktrees) > 0
	g.incomplete = g.incomplete || manifest.Incomplete
	var source changedFileSource
	if includeSources {
		source.TaskID = uuidToString(row.TaskID)
		source.IssueIdentifier = service.IssueIdentifier(row.IssuePrefix, row.IssueNumber)
		source.Final = manifest.Final
		source.CapturedAt = row.CapturedAt.Time.UTC().Format(time.RFC3339Nano)
	}
	for _, tree := range manifest.Worktrees {
		for _, file := range tree.Files {
			key := changedFileKey{tree.RepositoryID, file.Path}
			entry := g.files[key]
			if includeSources {
				if len(entry.Sources) == 0 {
					entry = issueChangedFile{Path: file.Path, RepositoryID: tree.RepositoryID, Repository: tree.Repository}
				}
				source.WorktreeID, source.Branch = tree.ID, tree.Branch
				source.Status, source.OldPath, source.Omitted = file.Status, file.OldPath, file.Omitted
				entry.Sources = append(entry.Sources, source)
			}
			g.files[key] = entry
		}
	}
	return nil
}

func (h *Handler) ListIssueChangedFiles(w http.ResponseWriter, r *http.Request) {
	rows, ok := h.loadIssueWorktreeDiffs(w, r, pgtype.UUID{})
	if !ok {
		return
	}
	group := changedFilesGroup{files: make(map[changedFileKey]issueChangedFile)}
	for _, row := range rows {
		if err := group.add(row, true); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read changed files")
			return
		}
	}
	response := issueChangedFilesResponse{
		Available: group.available, Incomplete: group.incomplete, Files: make([]issueChangedFile, 0, len(group.files)),
	}
	for _, file := range group.files {
		response.Files = append(response.Files, file)
	}
	sort.Slice(response.Files, func(i, j int) bool {
		a, b := response.Files[i], response.Files[j]
		if a.Repository != b.Repository {
			return a.Repository < b.Repository
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.RepositoryID < b.RepositoryID
	})
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) GetIssueChangedFilePatch(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "taskId"), "task_id")
	if !ok {
		return
	}
	worktreeID, filePath := r.URL.Query().Get("worktree"), r.URL.Query().Get("path")
	if !validDiffID(worktreeID) || !validDiffPath(filePath) {
		writeError(w, http.StatusBadRequest, "invalid changed file")
		return
	}
	rows, ok := h.loadIssueWorktreeDiffs(w, r, taskID)
	if !ok {
		return
	}
	if len(rows) > 0 {
		var snapshot worktreediff.Snapshot
		if err := json.Unmarshal(rows[0].Payload, &snapshot); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read changed file")
			return
		}
		for _, tree := range snapshot.Worktrees {
			if tree.ID == worktreeID {
				for _, file := range tree.Files {
					if file.Path == filePath {
						writeJSON(w, http.StatusOK, file)
						return
					}
				}
				break
			}
		}
	}
	writeError(w, http.StatusNotFound, "changed file not found")
}

func (h *Handler) loadIssueWorktreeDiffs(w http.ResponseWriter, r *http.Request, taskID pgtype.UUID) ([]db.ListIssueWorktreeDiffsRow, bool) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return nil, false
	}
	return h.issueWorktreeDiffs(w, r, issue.WorkspaceID, []pgtype.UUID{issue.ID}, taskID)
}

const maxChangedFileCountIssues = 200

type issueChangedFileCount struct {
	Count      int  `json:"count"`
	Incomplete bool `json:"incomplete"`
}

func (h *Handler) ListIssueChangedFileCounts(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace_id")
	if !ok {
		return
	}
	var req struct {
		IssueIDs []string `json:"issue_ids"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IssueIDs) == 0 || len(req.IssueIDs) > maxChangedFileCountIssues {
		writeError(w, http.StatusBadRequest, "invalid issue_ids batch")
		return
	}
	ids := make([]pgtype.UUID, 0, len(req.IssueIDs))
	for _, raw := range req.IssueIDs {
		id, ok := parseUUIDOrBadRequest(w, raw, "issue_id")
		if !ok {
			return
		}
		ids = append(ids, id)
	}
	rows, ok := h.issueWorktreeDiffs(w, r, workspaceID, ids, pgtype.UUID{})
	if !ok {
		return
	}
	// ponytail: reuse the manifest query and grouping for the board. If long
	// run histories make batch reads too expensive, project counts in SQL.
	groups := make(map[pgtype.UUID]*changedFilesGroup)
	for _, row := range rows {
		group := groups[row.RootIssueID]
		if group == nil {
			group = &changedFilesGroup{files: make(map[changedFileKey]issueChangedFile)}
			groups[row.RootIssueID] = group
		}
		if err := group.add(row, false); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read changed files")
			return
		}
	}
	counts := make(map[string]issueChangedFileCount)
	for id, group := range groups {
		if group.available {
			counts[uuidToString(id)] = issueChangedFileCount{Count: len(group.files), Incomplete: group.incomplete}
		}
	}
	writeJSON(w, http.StatusOK, counts)
}

func (h *Handler) issueWorktreeDiffs(w http.ResponseWriter, r *http.Request, workspaceID pgtype.UUID, ids []pgtype.UUID, taskID pgtype.UUID) ([]db.ListIssueWorktreeDiffsRow, bool) {
	hidden, ok := h.requestHiddenProjects(w, r, uuidToString(workspaceID))
	if !ok {
		return nil, false
	}
	rows, err := h.Queries.ListIssueWorktreeDiffs(r.Context(), db.ListIssueWorktreeDiffsParams{
		RootIssueIds: ids, WorkspaceID: workspaceID, TaskID: taskID, HiddenProjectIds: hidden.Param(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list changed files")
		return nil, false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return rows, true
}
