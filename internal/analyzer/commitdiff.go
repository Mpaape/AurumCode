package analyzer

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/Mpaape/AurumCode/internal/grammar"
	"github.com/Mpaape/AurumCode/pkg/types"
)

// CommitInfo is one commit message from a reviewed local range. Hash, Subject
// and Body are raw, untrusted repository text: callers redact before rendering.
type CommitInfo struct {
	Hash    string
	Subject string
	Body    string
}

// Commits returns the commit messages in the range baseRef..headRef, newest
// first. It is read-only: it never writes the repository and never executes
// commit text. A merge commit's message is included; the walk follows the
// first parent only when no git binary is available.
func (r *Repo) Commits(baseRef, headRef string) ([]CommitInfo, error) {
	baseSHA, err := r.ResolveRef(baseRef)
	if err != nil {
		return nil, fmt.Errorf("resolving base ref %q: %w", baseRef, err)
	}
	headSHA, err := r.ResolveRef(headRef)
	if err != nil {
		return nil, fmt.Errorf("resolving head ref %q: %w", headRef, err)
	}
	if r.useGitBinary {
		return r.commitsViaGit(baseSHA, headSHA)
	}
	return r.commitsViaObjects(baseSHA, headSHA)
}

// commitsViaGit reads the range through `git log`. The unit-separator bytes
// (0x1f) delimit hash, subject and body; 0x1e separates records.
func (r *Repo) commitsViaGit(baseSHA, headSHA string) ([]CommitInfo, error) {
	out, err := r.git("log", "--no-merges", "--format=%H%x1f%s%x1f%b%x1e", baseSHA+".."+headSHA)
	if err != nil {
		return nil, fmt.Errorf("reading commit range: %w", err)
	}
	var commits []CommitInfo
	for _, record := range strings.Split(out, "\x1e") {
		record = strings.Trim(record, "\n")
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\x1f", 3)
		if len(fields) < 2 {
			continue
		}
		info := CommitInfo{Hash: strings.TrimSpace(fields[0]), Subject: fields[1]}
		if len(fields) == 3 {
			info.Body = fields[2]
		}
		if info.Hash == "" {
			continue
		}
		commits = append(commits, info)
	}
	return commits, nil
}

// commitsViaObjects walks the first-parent chain from headSHA back to
// baseSHA, collecting each commit's message. It stops at the base commit, a
// root commit or a repeated object; no count cuts the range (issue #179).
func (r *Repo) commitsViaObjects(baseSHA, headSHA string) ([]CommitInfo, error) {
	var commits []CommitInfo
	seen := map[string]bool{}
	for sha := headSHA; sha != "" && sha != baseSHA; {
		if seen[sha] {
			break
		}
		seen[sha] = true
		_, parents, err := r.readCommit(sha)
		if err != nil {
			return nil, err
		}
		msg, err := r.readCommitMessage(sha)
		if err != nil {
			return nil, err
		}
		subject, body := splitSubjectBody(msg)
		commits = append(commits, CommitInfo{Hash: sha, Subject: subject, Body: body})
		if len(parents) == 0 {
			break
		}
		sha = parents[0]
	}
	return commits, nil
}

// readCommitMessage returns the raw commit message (headers stripped) of a
// commit object. The message is untrusted text.
func (r *Repo) readCommitMessage(sha string) (string, error) {
	objType, content, err := r.readObject(sha)
	if err != nil {
		return "", err
	}
	if objType != "commit" {
		return "", fmt.Errorf("object %s is a %s, not a commit", sha, objType)
	}
	if i := bytes.Index(content, []byte("\n\n")); i >= 0 {
		return strings.TrimRight(string(content[i+2:]), "\n"), nil
	}
	return "", nil
}

// splitSubjectBody splits a raw commit message into its first line and the
// remaining body.
func splitSubjectBody(msg string) (subject, body string) {
	msg = strings.TrimRight(msg, "\r\n")
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		return strings.TrimRight(msg[:i], "\r"), strings.TrimRight(msg[i+1:], "\r")
	}
	return msg, ""
}

// Diff computes the changed-file diff between baseRef and headRef as a
// types.Diff, in the same shape AnalyzeDiff and the prompt builder already
// consume. Unchanged files (identical blob SHA on both sides) are omitted,
// matching how `git diff` itself only reports files that changed. Files are
// returned sorted by path so the same two commits always produce
// byte-identical output.
//
// A changed file that is binary, or larger than the limits in textdiff.go,
// is not diffed at all: it is left out of the returned types.Diff -- so no
// model call is ever made for it -- and reported through the returned
// notices instead, in the same sorted path order. That is not an error
// condition; callers print the notices and carry on.
//
// The base side is the merge base of baseRef and headRef when they have
// exactly one, as `git diff base...head`: a branch behind its base is never
// shown undoing what the base gained since the fork; with several best
// common ancestors (criss-cross) it starts from the newest, as git does. In
// a complete clone, unrelated histories compare baseRef's own tree, as
// before. In a shallow clone a missing merge base is an error
// (the clone may be cut before the fork point), and so is any failure to
// read the history: never a silent tree comparison.
func (r *Repo) Diff(baseRef, headRef string) (*types.Diff, []DiffNotice, error) {
	baseSHA, err := r.ResolveRef(baseRef)
	if err != nil {
		return nil, nil, fmt.Errorf("resolving base ref %q: %w", baseRef, err)
	}
	if baseSHA, err = r.forkPoint(baseSHA, headRef); err != nil {
		return nil, nil, err
	}
	baseTree, _, err := r.readCommit(baseSHA)
	if err != nil {
		return nil, nil, err
	}
	return r.diffTrees(baseTree, headRef)
}

// DiffFromEmpty is the whole tree of headRef as added files: the diff of a
// full review (review --completo, #178), with no base commit and no orphan
// commit written to the repository. Binary and oversized files are notices,
// as in Diff.
func (r *Repo) DiffFromEmpty(headRef string) (*types.Diff, []DiffNotice, error) {
	return r.diffTrees("", headRef)
}

// diffTrees diffs baseTree (empty for no tree) against headRef's tree.
func (r *Repo) diffTrees(baseTree, headRef string) (*types.Diff, []DiffNotice, error) {
	headSHA, err := r.ResolveRef(headRef)
	if err != nil {
		return nil, nil, fmt.Errorf("resolving head ref %q: %w", headRef, err)
	}
	headTree, _, err := r.readCommit(headSHA)
	if err != nil {
		return nil, nil, err
	}

	before := map[string]blobAt{}
	after := map[string]blobAt{}
	if baseTree != "" {
		if err := r.flattenTree(baseTree, "", before); err != nil {
			return nil, nil, fmt.Errorf("reading base tree: %w", err)
		}
	}
	if err := r.flattenTree(headTree, "", after); err != nil {
		return nil, nil, fmt.Errorf("reading head tree: %w", err)
	}

	paths := map[string]bool{}
	for p := range before {
		paths[p] = true
	}
	for p := range after {
		paths[p] = true
	}
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)

	diff := &types.Diff{}
	var notices []DiffNotice
	for _, p := range sorted {
		oldBlob, hadOld := before[p]
		newBlob, hasNew := after[p]
		if hadOld && hasNew && oldBlob.sha == newBlob.sha {
			continue // unchanged
		}

		var oldContent, newContent []byte
		if hadOld {
			oldContent, err = r.blobBytes(oldBlob.sha)
			if err != nil {
				return nil, nil, fmt.Errorf("reading old content of %s: %w", p, err)
			}
		}
		if hasNew {
			newContent, err = r.blobBytes(newBlob.sha)
			if err != nil {
				return nil, nil, fmt.Errorf("reading new content of %s: %w", p, err)
			}
		}

		// Classify before splitting into lines. Both sides must be
		// diffable: a file that turned binary, or that grew past the
		// limit, is skipped whichever side triggers it.
		skip := classifyBlob(p, newContent)
		if skip == "" {
			skip = classifyBlob(p, oldContent)
		}
		if skip != "" {
			// The side that exists decides the format: the new content, or
			// the old one of a deleted file.
			formatContent := newContent
			if !hasNew {
				formatContent = oldContent
			}
			notices = append(notices, DiffNotice{Path: p, Message: skip, Reason: noticeReason(skip), DeclaredFormat: grammar.DeclaredBinaryFormat(p, formatContent)})
			continue
		}

		diff.Files = append(diff.Files, BuildDiffFile(p, string(oldContent), string(newContent)))
	}

	return diff, notices, nil
}
