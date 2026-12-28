// Package plugin validates local quota plugin files and stdout. It never runs code.
package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"unicode/utf8"

	"github.com/betothewizard/emerald/companion/internal/usage"
)

const (
	ManifestLimit = 16 << 10
	SnapshotLimit = 64 << 10
	Protocol      = 1
)

type Manifest struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Protocol    int      `json:"protocol"`
	Kind        string   `json:"kind"`
	Runtime     string   `json:"runtime"`
	Permissions []string `json:"permissions,omitempty"`
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$`)
	versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	errManifest    = errors.New("invalid plugin manifest")
	errSnapshot    = errors.New("invalid plugin snapshot")
)

// ReadManifest checks the v1 wire format. Permissions are requests, not grants.
func ReadManifest(r io.Reader) (Manifest, error) {
	var m Manifest
	if !decode(r, ManifestLimit, "manifest", &m) || m.Protocol != Protocol || m.Kind != "quota" || m.Runtime != "companion" ||
		len(m.ID) > 127 || !idPattern.MatchString(m.ID) || !versionPattern.MatchString(m.Version) {
		return Manifest{}, errManifest
	}
	seen := map[string]bool{}
	for _, permission := range m.Permissions {
		switch permission {
		case "cli:codex", "cli:claude", "cli:agy":
		default:
			return Manifest{}, errManifest
		}
		if seen[permission] {
			return Manifest{}, errManifest
		}
		seen[permission] = true
	}
	return m, nil
}

// ReadSnapshot consumes one complete stdout stream. The caller owns the deadline.
// Never include provider output (including validation errors) in diagnostics.
func ReadSnapshot(r io.Reader) (usage.Snapshot, error) {
	var s usage.Snapshot
	if !decode(r, SnapshotLimit, "snapshot", &s) || s.Validate() != nil {
		return usage.Snapshot{}, errSnapshot
	}
	return s, nil
}

// The standard decoder accepts duplicate and case-insensitive keys and treats
// null as zero for numeric fields. Check the wire shape before typed decoding.
func decode(r io.Reader, limit int, root string, dst any) bool {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return object(d, root) && json.Unmarshal(data, dst) == nil
}

var required = map[string][]string{
	"manifest": {"id", "version", "protocol", "kind", "runtime"},
	"snapshot": {"version", "source", "observedAt", "primary", "secondary"},
	"window":   {"usedPercent", "windowDurationMins", "resetsAt"},
	"named":    {"id", "label", "usedPercent", "windowDurationMins", "resetsAt"},
}

func object(d *json.Decoder, kind string) bool {
	first, err := d.Token()
	if err != nil {
		return false
	}
	if first == nil && kind == "window" {
		return true
	}
	if first != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok || seen[k] {
			return false
		}
		seen[k] = true
		switch {
		case kind == "snapshot" && (k == "primary" || k == "secondary"):
			if !object(d, "window") {
				return false
			}
		case kind == "snapshot" && k == "extra", kind == "manifest" && k == "permissions":
			if t, err := d.Token(); err != nil || t != json.Delim('[') {
				return false
			}
			for d.More() {
				if k == "extra" {
					if !object(d, "named") {
						return false
					}
				} else if t, err := d.Token(); err != nil || t == nil || isDelimiter(t) {
					return false
				}
			}
			if t, err := d.Token(); err != nil || t != json.Delim(']') {
				return false
			}
		default:
			t, err := d.Token()
			if err != nil || isDelimiter(t) {
				return false
			}
			if t == nil && k != "observedAt" && k != "resetsAt" && k != "windowDurationMins" {
				return false
			}
		}
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return false
	}
	// Only the two array fields are optional.
	if kind == "manifest" {
		delete(seen, "permissions")
	}
	if kind == "snapshot" {
		delete(seen, "extra")
	}
	for _, key := range required[kind] {
		if !seen[key] {
			return false
		}
	}
	return len(seen) == len(required[kind])
}

func isDelimiter(t json.Token) bool { _, ok := t.(json.Delim); return ok }
