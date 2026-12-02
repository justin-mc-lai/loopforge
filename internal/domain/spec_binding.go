package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// InvalidReasonSpecChanged is recorded when a confirmed OpenSpec binding no
// longer matches the files on disk.
const InvalidReasonSpecChanged = "spec_changed"

// SpecBinding is the OpenSpec change a requirement is pinned to. It lives in
// the issue payload, so PatchIssue/PutIssue are the only state owners; there is
// no separate binding table or repository.
type SpecBinding struct {
	Provider     string `json:"provider,omitempty"`
	RepositoryID string `json:"repositoryId,omitempty"`
	ChangeName   string `json:"changeName,omitempty"`
	// ChangePath is the local repository path resolved when the binding was
	// created. The hash is computed from the files under this path only.
	ChangePath string `json:"changePath,omitempty"`
	BaseCommit string `json:"baseCommit,omitempty"`
	// FileHashes maps a slash-separated path relative to the change directory
	// to the SHA-256 of that file's bytes.
	FileHashes map[string]string `json:"fileHashes,omitempty"`
	// ChangeHash is canonicalized from FileHashes. A non-empty ChangeHash with
	// ConfirmedAt set is the hash frozen into a run.
	ChangeHash  string `json:"changeHash,omitempty"`
	ConfirmedBy int64  `json:"confirmedBy,omitempty"`
	// ConfirmedAt is nil until a human confirms the inspected change.
	ConfirmedAt *time.Time `json:"confirmedAt,omitempty"`
	// InvalidatedAt is set when a later inspection sees a different hash.
	InvalidatedAt *time.Time `json:"invalidatedAt,omitempty"`
	InvalidReason string     `json:"invalidReason,omitempty"`
}

// Confirmed reports that a human confirmed the binding at some point.
// Invalidation is tracked independently by Invalidated().
func (b *SpecBinding) Confirmed() bool {
	return b != nil && b.ConfirmedAt != nil
}

// Invalidated reports that the binding has been marked stale.
func (b *SpecBinding) Invalidated() bool {
	return b != nil && b.InvalidatedAt != nil
}

// IsStale compares the binding's confirmed hash with a fresh inspection. An
// absent binding or an empty current hash is not treated as staleness: callers
// handle unreadable change directories separately.
func (b *SpecBinding) IsStale(currentHash string) bool {
	if b == nil || b.ChangeHash == "" || strings.TrimSpace(currentHash) == "" {
		return false
	}
	return b.ChangeHash != strings.TrimSpace(currentHash)
}

// CanonicalChangeHash digests a map of relative path to file hash in a stable
// order. Map iteration order and the order files were read in cannot change the
// result; identical file sets always produce the same digest.
func CanonicalChangeHash(fileHashes map[string]string) string {
	keys := make([]string, 0, len(fileHashes))
	for path := range fileHashes {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, path := range keys {
		_, _ = h.Write([]byte(path))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(fileHashes[path]))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}
