package analyzer

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// trackedFilesViaGit lists a commit or tree's metadata in one process rather
// than spawning cat-file twice for every directory. It reads neither file
// contents nor the index, so checkout verification still compares disk bytes
// with the reviewed commit, including assume-unchanged/skip-worktree paths.
func (r *Repo) trackedFilesViaGit(sha string) (map[string]TrackedEntry, error) {
	raw, err := r.git("ls-tree", "-r", "-z", "--full-tree", sha, "--")
	if err != nil {
		return nil, err
	}
	return parseTrackedFiles(raw)
}

func parseTrackedFiles(raw string) (map[string]TrackedEntry, error) {
	out := make(map[string]TrackedEntry)
	for raw != "" {
		record, rest, ok := strings.Cut(raw, "\x00")
		if !ok {
			return nil, fmt.Errorf("unterminated tracked-file metadata")
		}
		header, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !ok || !filepath.IsLocal(name) || path.Clean(name) != name || name == "." || len(fields) != 3 || !hexSHA.MatchString(fields[2]) {
			return nil, fmt.Errorf("invalid tracked-file metadata")
		}
		if fields[0] == "160000" && fields[1] == "commit" {
			raw = rest
			continue // a submodule belongs to a different object database
		}
		if !isBlobMode(fields[0]) || fields[1] != "blob" {
			return nil, fmt.Errorf("unexpected tracked-file object")
		}
		if _, exists := out[name]; exists {
			return nil, fmt.Errorf("duplicate tracked-file path")
		}
		out[name] = TrackedEntry{SHA: fields[2], Mode: fields[0]}
		raw = rest
	}
	return out, nil
}

func isBlobMode(mode string) bool {
	return mode == "100644" || mode == "100755" || mode == "120000"
}

type treeEntry struct {
	mode string
	name string
	sha  string
}

func (r *Repo) readTree(sha string) ([]treeEntry, error) {
	objType, content, err := r.readObject(sha)
	if err != nil {
		return nil, err
	}
	if objType != "tree" {
		return nil, fmt.Errorf("object %s is a %s, not a tree", sha, objType)
	}

	var entries []treeEntry
	for len(content) > 0 {
		sp := bytes.IndexByte(content, ' ')
		if sp < 0 {
			return nil, fmt.Errorf("tree %s: malformed entry (no space)", sha)
		}
		mode := string(content[:sp])
		rest := content[sp+1:]

		nul := bytes.IndexByte(rest, 0)
		if nul < 0 {
			return nil, fmt.Errorf("tree %s: malformed entry (no NUL)", sha)
		}
		name := string(rest[:nul])

		if len(rest) < nul+1+20 {
			return nil, fmt.Errorf("tree %s: truncated entry id", sha)
		}
		entrySHA := hex.EncodeToString(rest[nul+1 : nul+1+20])

		entries = append(entries, treeEntry{mode: mode, name: name, sha: entrySHA})
		content = rest[nul+1+20:]
	}
	return entries, nil
}

// blobAt is a flattened path -> blob mapping for one commit's tree.
type blobAt struct {
	sha  string
	mode string
}

// flattenTree walks tree sha recursively, collecting every blob under it
// keyed by its full slash-separated path relative to the tree root.
// Submodule entries (mode "160000", gitlink) are skipped: their "sha" names
// a commit in a different repository, not an object this reader can read.
func (r *Repo) flattenTree(sha, prefix string, out map[string]blobAt) error {
	if r.useGitBinary {
		if !hexSHA.MatchString(sha) {
			return fmt.Errorf("invalid object id %q", sha)
		}
		kind, err := r.git("cat-file", "-t", sha)
		if err != nil {
			return err
		}
		if kind = strings.TrimSpace(kind); kind != "tree" {
			return fmt.Errorf("object %s is a %s, not a tree", sha, kind)
		}
		entries, err := r.trackedFilesViaGit(sha)
		if err != nil {
			return err
		}
		for path, entry := range entries {
			if prefix != "" {
				path = prefix + "/" + path
			}
			out[path] = blobAt{sha: entry.SHA, mode: entry.Mode}
		}
		return nil
	}
	entries, err := r.readTree(sha)
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := e.name
		if prefix != "" {
			path = prefix + "/" + e.name
		}
		switch e.mode {
		case "40000": // directory
			if err := r.flattenTree(e.sha, path, out); err != nil {
				return err
			}
		case "160000": // submodule / gitlink: not readable from this object DB.
			continue
		default: // "100644", "100755", "120000" (symlink target stored as blob content)
			out[path] = blobAt{sha: e.sha, mode: e.mode}
		}
	}
	return nil
}

// TrackedEntry is one path's git metadata at a resolved commit: its blob
// object id and the git file mode recorded for it. Mode is "100644" or
// "100755" for an ordinary file, or "120000" for a symlink -- whose blob
// content is the link target's path, not file content (see flattenTree's
// own doc). A submodule entry (gitlink, mode "160000") never appears here:
// it names a commit in a different repository, not an object this reader
// -- or a caller comparing TrackedFiles against a blob id -- can check.
type TrackedEntry struct {
	SHA  string
	Mode string
}

// TrackedFiles resolves ref and returns its commit's tree, flattened to a
// path -> TrackedEntry map, through whichever backend OpenRepo selected for
// this Repo: the git binary (which reads loose or packed objects alike via
// `git ls-tree`) or the pure-Go loose-object reader (loose objects only).
// Any object this reader cannot find -- most commonly a loose object that
// does not exist because the repository has been packed and no git binary
// is available to read the pack -- is a hard error, never a partial map:
// the caller can distinguish an empty tree from an unreadable checkout.
func (r *Repo) TrackedFiles(ref string) (map[string]TrackedEntry, error) {
	sha, err := r.ResolveRef(ref)
	if err != nil {
		return nil, fmt.Errorf("resolving ref %q: %w", ref, err)
	}
	if r.useGitBinary {
		return r.trackedFilesViaGit(sha)
	}
	tree, _, err := r.readCommit(sha)
	if err != nil {
		return nil, err
	}
	flat := make(map[string]blobAt)
	if err := r.flattenTree(tree, "", flat); err != nil {
		return nil, err
	}
	out := make(map[string]TrackedEntry, len(flat))
	for path, b := range flat {
		out[path] = TrackedEntry{SHA: b.sha, Mode: b.mode}
	}
	return out, nil
}

// FileAt returns the content of path in the commit ref resolves to, read
// from the object database (a commit of the history, not the checkout).
func (r *Repo) FileAt(ref, path string) ([]byte, error) {
	tracked, err := r.TrackedFiles(ref)
	if err != nil {
		return nil, err
	}
	entry, ok := tracked[path]
	if !ok {
		return nil, fmt.Errorf("%s is not tracked at %s", path, ref)
	}
	kind, data, err := r.readObject(entry.SHA)
	if err != nil {
		return nil, err
	}
	if kind != "blob" {
		return nil, fmt.Errorf("%s at %s is a %s, not a file", path, ref, kind)
	}
	return data, nil
}
