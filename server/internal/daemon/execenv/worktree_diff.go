package execenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/multica-ai/multica/server/internal/worktreediff"
)

var (
	errDiffLimit    = errors.New("git diff exceeds capture limit")
	diffGlobLiteral = strings.NewReplacer(`\`, `\`, "*", `\*`, "?", `\?`, "[", `\[`)
)

// WorktreeDiffExclusions records daemon-owned files while the sidecar manifest
// still exists. Git's ignore rules do not necessarily cover them in a linked
// worktree. Keep the brief out of live captures until cleanup removes it.
func WorktreeDiffExclusions(env *Environment, provider string) (sidecars []string, brief string, err error) {
	raw, err := os.ReadFile(filepath.Join(env.RootDir, sidecarManifestFile))
	if err != nil {
		return nil, "", err
	}
	var manifest sidecarManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, "", err
	}
	return manifest.Files, runtimeConfigPath(env.WorkDir, provider), nil
}

// ReadWorktreeDiff compares this run's recorded base with the working tree,
// including commits after the base, the index, and edits on disk. Intent-to-add
// in a disposable copy of the index makes new files visible to the same Git
// comparison without staging them in the agent's index.
func ReadWorktreeDiff(ctx context.Context, dir, base, scratch string, excluded []string, remainingFiles, remainingPatchBytes *int) ([]worktreediff.File, bool, error) {
	root, err := diffGit(ctx, dir, "", 32<<10, "", "rev-parse", "--show-prefix")
	if err != nil || root != "\n" {
		return nil, false, errors.New("worktree root unavailable")
	}
	untracked, err := diffGit(ctx, dir, "", 2<<20, "", "ls-files", "-z", "--others", "--exclude-standard", "--")
	if err != nil {
		return nil, false, err
	}
	ignored := make(map[string]bool, len(excluded))
	for _, path := range excluded {
		if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
			ignored[filepath.ToSlash(rel)] = true
		}
	}
	paths := make([]string, 0)
	nested := make([]string, 0)
	for path := range strings.SplitSeq(strings.TrimSuffix(untracked, "\x00"), "\x00") {
		if path == "" || ignored[path] {
			continue
		}
		if strings.HasSuffix(path, "/") {
			nested = append(nested, strings.TrimSuffix(path, "/"))
			continue
		}
		paths = append(paths, path)
	}
	index := ""
	if len(paths) > 0 {
		indexLocation, err := diffGit(ctx, dir, "", 32<<10, "", "rev-parse", "--path-format=absolute", "--git-path", "index")
		if err != nil {
			return nil, false, err
		}
		original, err := os.Open(strings.TrimSuffix(indexLocation, "\n"))
		if err != nil {
			return nil, false, err
		}
		defer original.Close()
		temp, err := os.CreateTemp(scratch, "review-index-")
		if err != nil {
			return nil, false, err
		}
		index = temp.Name()
		defer os.Remove(index)
		_, copyErr := io.Copy(temp, original)
		if err := errors.Join(copyErr, temp.Close()); err != nil {
			return nil, false, err
		}
		if _, err := diffGit(ctx, dir, index, 1024, strings.Join(paths, "\x00")+"\x00", "--literal-pathspecs",
			"-c", "core.splitIndex=false", "add", "--intent-to-add", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return nil, false, err
		}
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty",
		"--submodule=short", "--find-renames", "--no-relative", "--no-prefix", "--output-indicator-new=+",
		"--output-indicator-old=-", "--output-indicator-context= "}
	names, err := diffGit(ctx, dir, index, 2<<20, "", append(slices.Clone(args), "--name-status", "-z", base, "--")...)
	if err != nil {
		return nil, false, err
	}
	files := make([]worktreediff.File, 0)
	incomplete := false
	for _, path := range nested {
		if *remainingFiles == 0 {
			incomplete = true
			break
		}
		if !reviewableGitPath(path) {
			incomplete = true
			continue
		}
		files = append(files, worktreediff.File{Path: path, Status: "A", Omitted: true})
		*remainingFiles--
	}
	fields := strings.Split(strings.TrimSuffix(names, "\x00"), "\x00")
	seen := make(map[string]bool)
	for len(fields) >= 2 {
		status, path := fields[0], fields[1]
		fields = fields[2:]
		oldPath := ""
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if len(fields) == 0 {
				return nil, false, errors.New("incomplete Git rename record")
			}
			oldPath, path, fields = path, fields[0], fields[1:]
		}
		if status == "" || ignored[path] || ignored[oldPath] || seen[path] {
			continue
		}
		seen[path] = true
		if *remainingFiles == 0 {
			incomplete = true
			break
		}
		if !reviewableGitPath(path) || (oldPath != "" && !reviewableGitPath(oldPath)) {
			incomplete = true
			continue
		}
		file := worktreediff.File{Path: path, OldPath: oldPath, Status: status[:1]}
		if *remainingPatchBytes == 0 {
			file.Omitted = true
		} else {
			patchArgs := append(slices.Clone(args), "--patch", "--unified=3", base, "--", ":(top,literal)"+path)
			if oldPath != "" {
				patchArgs = append(patchArgs, ":(top,literal)"+oldPath)
			} else {
				// A tracked file replaced with a directory has its own deleted
				// entry. Keep the new directory's files out of that patch.
				patchArgs = append(patchArgs, ":(top,exclude,glob)"+diffGlobLiteral.Replace(path)+"/**")
			}
			patch, err := diffGit(ctx, dir, index, min(worktreediff.MaxPatchBytes, *remainingPatchBytes), "", patchArgs...)
			patch = strings.ToValidUTF8(strings.ReplaceAll(patch, "\x00", "�"), "�")
			if err != nil || len(patch) > min(worktreediff.MaxPatchBytes, *remainingPatchBytes) ||
				strings.Contains(patch, runtimeMarkerBegin) || strings.Contains(patch, runtimeMarkerEnd) {
				file.Omitted = true
			} else {
				file.Patch = patch
				*remainingPatchBytes -= len(patch)
			}
		}
		files = append(files, file)
		*remainingFiles--
	}
	return files, incomplete, nil
}

func reviewableGitPath(path string) bool {
	return len(path) <= worktreediff.MaxPathBytes && utf8.ValidString(path)
}

func diffGit(ctx context.Context, dir, index string, limit int, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1")
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stop()
	out, readErr := io.ReadAll(io.LimitReader(stdout, int64(limit)+1))
	if len(out) > limit || readErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if len(out) > limit {
		return "", errDiffLimit
	}
	if err := errors.Join(readErr, waitErr); err != nil {
		return "", fmt.Errorf("read Git worktree: %w", err)
	}
	return string(out), nil
}
