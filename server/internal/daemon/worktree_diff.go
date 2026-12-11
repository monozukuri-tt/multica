package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/multica-ai/multica/server/internal/daemon/execenv"
	"github.com/multica-ai/multica/server/internal/worktreediff"
)

const worktreeDiffInterval = 15 * time.Second

type diffCheckout struct {
	dir, repository, repositoryID, branch, base string
	incomplete                                  bool
}

// taskWorktreeDiffs belongs to one dispatch. Managed repo checkouts can register
// concurrently with the timer. Only the timer and the final report read Git,
// and the run joins the timer before cleaning up any files.
type taskWorktreeDiffs struct {
	task     Task
	scratch  string
	excluded []string
	brief    string
	client   *Client
	log      *slog.Logger

	mu        sync.Mutex
	checkouts map[string]diffCheckout
	skipped   bool
	last      map[string]worktreediff.Worktree
	sent      [sha256.Size]byte
	refused   bool
}

func (d *Daemon) newTaskWorktreeDiffs(task Task, env *execenv.Environment, provider string, log *slog.Logger) *taskWorktreeDiffs {
	if task.IssueID == "" || task.DispatchedAt == "" || d.client == nil {
		return nil
	}
	excluded, brief, err := execenv.WorktreeDiffExclusions(env, provider)
	if err != nil {
		log.Debug("changed files: could not verify runtime-owned paths")
		return nil
	}
	c := &taskWorktreeDiffs{
		task: task, scratch: env.RootDir, excluded: excluded, brief: brief,
		client: d.client, log: log, checkouts: make(map[string]diffCheckout),
		last: make(map[string]worktreediff.Worktree),
	}
	if wt := env.LocalWorktree; wt != nil {
		c.add(diffCheckout{dir: wt.Path, repository: filepath.Base(wt.GitRoot),
			repositoryID: diffIdentity(d.cfg.DaemonID + "\x00" + wt.GitRoot),
			branch:       wt.Branch, base: wt.BaseCommit, incomplete: len(wt.ReplayConflicts) > 0}, false)
	}
	return c
}

func diffIdentity(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func (c *taskWorktreeDiffs) add(checkout diffCheckout, kept bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.checkouts[checkout.dir]; exists {
		if kept {
			return
		}
	} else if len(c.checkouts) >= worktreediff.MaxWorktrees {
		c.skipped = true
		return
	}
	c.checkouts[checkout.dir] = checkout
}

func (c *taskWorktreeDiffs) start(ctx context.Context) func() {
	if c == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(worktreeDiffInterval)
		defer ticker.Stop()
		for {
			c.report(ctx, false, false)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (c *taskWorktreeDiffs) report(parent context.Context, final, briefRemoved bool) {
	if c == nil || c.refused {
		return
	}
	c.mu.Lock()
	checkouts := make([]diffCheckout, 0, len(c.checkouts))
	for _, checkout := range c.checkouts {
		checkouts = append(checkouts, checkout)
	}
	snapshot := worktreediff.Snapshot{Incomplete: c.skipped, Final: final}
	c.mu.Unlock()
	if len(checkouts) == 0 {
		return
	}
	sort.Slice(checkouts, func(i, j int) bool { return checkouts[i].dir < checkouts[j].dir })
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	excluded := c.excluded
	if !briefRemoved && c.brief != "" {
		excluded = append(append([]string(nil), excluded...), c.brief)
	}
	filesLeft, bytesLeft := worktreediff.MaxFiles, worktreediff.MaxTotalPatchBytes
	snapshot.Worktrees = make([]worktreediff.Worktree, 0, len(checkouts))
	for _, checkout := range checkouts {
		id := diffIdentity(checkout.dir + "\x00" + checkout.base + "\x00" + checkout.branch)
		if checkout.base == "" {
			snapshot.Incomplete = true
			continue
		}
		remainingFiles, remainingBytes := filesLeft, bytesLeft
		files, incomplete, err := execenv.ReadWorktreeDiff(ctx, checkout.dir, checkout.base, c.scratch, excluded, &remainingFiles, &remainingBytes)
		if err != nil {
			snapshot.Incomplete = true
			// A temporarily unreadable checkout must not replace a good
			// capture with an empty list. Keep it only for the same base.
			if last, ok := c.last[id]; ok {
				for _, file := range last.Files {
					if filesLeft == 0 {
						break
					}
					if len(file.Patch) > bytesLeft {
						file.Patch, file.Omitted = "", true
					}
					files = append(files, file)
					filesLeft--
					bytesLeft -= len(file.Patch)
				}
			}
		} else {
			filesLeft, bytesLeft = remainingFiles, remainingBytes
			c.last[id] = worktreediff.Worktree{Files: files}
		}
		snapshot.Incomplete = snapshot.Incomplete || incomplete || checkout.incomplete
		if files == nil {
			files = []worktreediff.File{}
		}
		snapshot.Worktrees = append(snapshot.Worktrees, worktreediff.Worktree{
			ID: id, RepositoryID: checkout.repositoryID, Repository: checkout.repository,
			Branch: checkout.branch, Files: files,
		})
	}
	if ctx.Err() != nil {
		return
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return
	}
	fingerprint := sha256.Sum256(data)
	if fingerprint == c.sent {
		return
	}
	err = c.client.postJSON(ctx, "/api/daemon/tasks/"+c.task.ID+"/worktree-diffs", struct {
		DispatchedAt string `json:"dispatched_at"`
		worktreediff.Snapshot
	}{c.task.DispatchedAt, snapshot}, nil)
	var requestErr *requestError
	switch {
	case err == nil:
		c.sent = fingerprint
	case errors.As(err, &requestErr) && (requestErr.StatusCode == http.StatusNotFound ||
		requestErr.StatusCode == http.StatusForbidden || requestErr.StatusCode == http.StatusConflict):
		c.refused = true
	case ctx.Err() == nil:
		c.log.Debug("changed files: could not report snapshot")
	}
}
