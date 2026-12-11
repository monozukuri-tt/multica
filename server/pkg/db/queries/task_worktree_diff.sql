-- name: UpsertTaskWorktreeDiff :execrows
-- Lock the issue before the task, matching issue deletion. Match the claim
-- generation so a daemon finishing a superseded dispatch cannot replace it.
WITH source_issue AS MATERIALIZED (
    SELECT root.id, root.workspace_id FROM issue root
    WHERE root.id = @issue_id AND root.workspace_id = @workspace_id
    FOR KEY SHARE
),
source_task AS MATERIALIZED (
    SELECT t.id, i.id AS issue_id, i.workspace_id, t.dispatched_at
    FROM source_issue i
    JOIN agent_task_queue t ON t.issue_id = i.id
    WHERE t.id = @task_id AND t.runtime_id = @runtime_id
      AND t.dispatched_at = @dispatched_at AND t.started_at IS NOT NULL
    FOR SHARE OF t
)
INSERT INTO task_worktree_diff (task_id, issue_id, workspace_id, dispatched_at, manifest, snapshot)
SELECT source_task.id, source_task.issue_id, source_task.workspace_id, source_task.dispatched_at, @manifest, @snapshot
FROM source_task
ON CONFLICT (task_id) DO UPDATE SET
    dispatched_at = EXCLUDED.dispatched_at,
    manifest = EXCLUDED.manifest,
    snapshot = EXCLUDED.snapshot,
    captured_at = now();

-- name: ListIssueWorktreeDiffs :many
WITH RECURSIVE subtree(root_issue_id, id, number, project_id) AS (
    SELECT root.id, root.id, root.number, root.project_id FROM issue root
    WHERE root.id = ANY(@root_issue_ids::uuid[]) AND root.workspace_id = @workspace_id
      AND (sqlc.narg(hidden_project_ids)::uuid[] IS NULL OR NOT (
          COALESCE(root.project_id, '00000000-0000-0000-0000-000000000000'::uuid) = ANY(sqlc.narg(hidden_project_ids)::uuid[])
      ))
    UNION
    SELECT parent.root_issue_id, child.id, child.number, child.project_id FROM issue child
    JOIN subtree parent ON child.parent_issue_id = parent.id
    WHERE child.workspace_id = @workspace_id
)
SELECT i.root_issue_id, d.task_id, i.number AS issue_number,
       d.captured_at, w.issue_prefix,
       (CASE WHEN sqlc.narg(task_id)::uuid IS NULL THEN d.manifest ELSE d.snapshot END)::jsonb AS payload
FROM subtree i
JOIN workspace w ON w.id = @workspace_id
JOIN task_worktree_diff d ON d.issue_id = i.id AND d.workspace_id = @workspace_id
JOIN agent_task_queue t ON t.id = d.task_id AND t.issue_id = i.id AND t.dispatched_at = d.dispatched_at
WHERE (sqlc.narg(task_id)::uuid IS NULL OR d.task_id = sqlc.narg(task_id)::uuid)
  AND (sqlc.narg(hidden_project_ids)::uuid[] IS NULL OR NOT (
      COALESCE(i.project_id, '00000000-0000-0000-0000-000000000000'::uuid) = ANY(sqlc.narg(hidden_project_ids)::uuid[])
  ))
ORDER BY d.captured_at DESC, d.task_id;
