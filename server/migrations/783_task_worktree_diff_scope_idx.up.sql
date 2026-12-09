CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_task_worktree_diff_scope ON task_worktree_diff (workspace_id, issue_id);
