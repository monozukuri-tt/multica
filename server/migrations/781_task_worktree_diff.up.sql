CREATE TABLE IF NOT EXISTS task_worktree_diff (
    task_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    dispatched_at TIMESTAMPTZ NOT NULL,
    manifest JSONB NOT NULL,
    snapshot JSONB NOT NULL,
    captured_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
