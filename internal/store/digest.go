package store

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// DigestFiles is the SHA-256 hex of the sorted path, operation, base hash, and
// staged hash tuples. Callers store it when an operator approves a change set.
func DigestFiles(files []ChangesetFile) string {
	sorted := append([]ChangesetFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Path != sorted[j].Path {
			return sorted[i].Path < sorted[j].Path
		}
		if sorted[i].Operation != sorted[j].Operation {
			return sorted[i].Operation < sorted[j].Operation
		}
		leftBase := strings.ToLower(sorted[i].BaseSHA256)
		rightBase := strings.ToLower(sorted[j].BaseSHA256)
		if leftBase != rightBase {
			return leftBase < rightBase
		}
		return strings.ToLower(sorted[i].StagedSHA256) < strings.ToLower(sorted[j].StagedSHA256)
	})
	sum := sha256.New()
	for _, file := range sorted {
		_, _ = sum.Write([]byte(file.Path))
		_, _ = sum.Write([]byte{0})
		_, _ = sum.Write([]byte(file.Operation))
		_, _ = sum.Write([]byte{0})
		_, _ = sum.Write([]byte(strings.ToLower(file.BaseSHA256)))
		_, _ = sum.Write([]byte{0})
		_, _ = sum.Write([]byte(strings.ToLower(file.StagedSHA256)))
		_, _ = sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))
}
