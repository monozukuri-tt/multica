package worktreediff

// Limits keep reports and the number of local Git commands bounded. The
// manifest can still name a file whose patch is too large to send.
const (
	MaxWorktrees       = 8
	MaxFiles           = 256
	MaxPathBytes       = 4096
	MaxPatchBytes      = 64 << 10
	MaxTotalPatchBytes = 256 << 10
	MaxReportBytes     = 12 << 20 // Includes JSON escaping and repository-relative paths.
)

type Snapshot struct {
	Worktrees  []Worktree `json:"worktrees"`
	Incomplete bool       `json:"incomplete,omitempty"`
	Final      bool       `json:"final,omitempty"`
}

type Worktree struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	Repository   string `json:"repository"`
	Branch       string `json:"branch"`
	Files        []File `json:"files"`
}

type File struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
	Status  string `json:"status"`
	Patch   string `json:"patch,omitempty"`
	Omitted bool   `json:"omitted,omitempty"`
}
