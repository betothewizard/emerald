package plugin

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func manifest(r io.Reader) error { _, err := ReadManifest(r); return err }
func snapshot(r io.Reader) error { _, err := ReadSnapshot(r); return err }

func fixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFixtures(t *testing.T) {
	for kind, read := range map[string]func(io.Reader) error{"manifest": manifest, "snapshot": snapshot} {
		for _, group := range []string{"valid", "invalid"} {
			paths, err := filepath.Glob(filepath.Join("v1", kind, group, "*.json"))
			if err != nil || len(paths) == 0 {
				t.Fatalf("missing %s %s fixtures: %v", group, kind, err)
			}
			for _, path := range paths {
				t.Run(path, func(t *testing.T) {
					err := read(strings.NewReader(fixture(t, path)))
					if (err == nil) != (group == "valid") {
						t.Fatalf("unexpected validation result: %v", err)
					}
				})
			}
		}
	}
}

func TestWire(t *testing.T) {
	for _, tc := range []struct {
		file  string
		limit int
		read  func(io.Reader) error
	}{
		{"manifest/valid/minimal", ManifestLimit, manifest},
		{"snapshot/valid/zero", SnapshotLimit, snapshot},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data := fixture(t, "v1/"+tc.file+".json")
			padded := data + strings.Repeat(" ", tc.limit-len(data))
			if err := tc.read(strings.NewReader(padded)); err != nil {
				t.Fatal(err)
			}
			over := bytes.NewBufferString(padded + "  ")
			if err := tc.read(over); err == nil || over.Len() != 1 {
				t.Fatal("read beyond limit + 1 or accepted oversized input")
			}
			for _, input := range []string{"", data + data, data + "debug", data[:len(data)-2],
				strings.Replace(data, `"version"`, `"VERSION"`, 1),
				strings.Replace(data, `"version"`, `"version":0,"vers\u0069on"`, 1),
				strings.Replace(data, `"version"`, "\"\xff\"", 1),
				`{"secret":"do-not-log"}`} {
				if err := tc.read(strings.NewReader(input)); err == nil || strings.Contains(err.Error(), "do-not-log") {
					t.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}
}

func TestManifest(t *testing.T) {
	raw := fixture(t, "v1/manifest/valid/permission.json")
	m, err := ReadManifest(strings.NewReader(raw))
	if err != nil || m.ID != "dev-1/my-plugin" || len(m.Permissions) != 1 || m.Permissions[0] != "cli:codex" {
		t.Fatal(m, err)
	}
	for _, id := range []string{"a/b/c", "/root", "a/..", "a/b\\\\c", "a/%2e", "a/.hidden", "a/" + strings.Repeat("x", 126)} {
		if err := manifest(strings.NewReader(strings.Replace(raw, m.ID, id, 1))); err == nil {
			t.Errorf("accepted %q", id)
		}
	}
}

func TestSnapshot(t *testing.T) {
	raw := fixture(t, "v1/snapshot/valid/zero.json")
	s, err := ReadSnapshot(strings.NewReader(raw))
	if err != nil || s.Primary == nil || s.Primary.UsedPercent != 0 || s.Secondary != nil {
		t.Fatal(s, err)
	}
	for _, bad := range []string{`"usedPercent":1,"usedPercent":0`, `"UsedPercent":0`, `"usedPercent":0,"secret":1`, `"usedPercent":"0"`} {
		if err := snapshot(strings.NewReader(strings.Replace(raw, `"usedPercent":0`, bad, 1))); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
