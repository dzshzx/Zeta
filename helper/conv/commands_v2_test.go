package conv

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestCommandStoreV2SchemaAndExplicitHarness(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commands.json")

	s := NewCommandStore(path)
	agyCmds := json.RawMessage(`[{"name":"plan","description":"Plan task"}]`)
	codexCmds := json.RawMessage(`[{"name":"review","description":"Review diff"}]`)
	s.RememberFor(sessionproto.HarnessAgy, "/work/a", agyCmds)
	s.RememberFor(sessionproto.HarnessCodex, "/work/a", codexCmds)
	if err := s.LoadErr(); err != nil {
		t.Fatalf("LoadErr after RememberFor: %v", err)
	}

	// Verify v2 on-disk format with schema_version=2 and explicit "<harness>\x00<cwd>" keys.
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		SchemaVersion int                      `json:"schema_version"`
		Entries       map[string]*commandEntry `json:"entries"`
	}
	if err := json.Unmarshal(rawBytes, &file); err != nil {
		t.Fatalf("unmarshal v2 commands.json: %v", err)
	}
	if file.SchemaVersion != 2 {
		t.Fatalf("schema_version = %d, want 2", file.SchemaVersion)
	}
	if got := file.Entries["agy\x00/work/a"]; got == nil || got.Harness != "agy" || got.Cwd != "/work/a" {
		t.Fatalf("missing/invalid agy entry: %+v", got)
	}
	if got := file.Entries["codex\x00/work/a"]; got == nil || got.Harness != "codex" || got.Cwd != "/work/a" {
		t.Fatalf("missing/invalid codex entry: %+v", got)
	}

	// Reload in a fresh store and confirm isolation across harnesses.
	s2 := NewCommandStore(path)
	if err := s2.LoadErr(); err != nil {
		t.Fatalf("fresh LoadErr: %v", err)
	}
	if string(s2.recallRawFor(sessionproto.HarnessAgy, "/work/a")) != string(agyCmds) {
		t.Fatalf("recalled agy = %s", s2.recallRawFor(sessionproto.HarnessAgy, "/work/a"))
	}
	if string(s2.recallRawFor(sessionproto.HarnessCodex, "/work/a")) != string(codexCmds) {
		t.Fatalf("recalled codex = %s", s2.recallRawFor(sessionproto.HarnessCodex, "/work/a"))
	}
	// Unknown / empty harness must never fall back to a default harness.
	if got := s2.recallRawFor("", "/work/a"); len(got) != 0 {
		t.Fatalf("empty harness should not recall commands, got %s", got)
	}
	if got := s2.recallRawFor("claude", "/work/a"); len(got) != 0 {
		t.Fatalf("removed harness should not recall commands, got %s", got)
	}
}

func TestCommandStoreV2RejectsLegacyAndSkipsArchivedHistoricalHarness(t *testing.T) {
	t.Run("rejects_v1_flat_format", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commands.json")
		legacy := `{"/work/a":{"commands":[{"name":"help"}],"seq":1}}`
		if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if s.LoadErr() == nil {
			t.Fatal("expected v1 commands.json without schema_version=2 to report LoadErr")
		}
		if got := s.recallRawFor(sessionproto.HarnessAgy, "/work/a"); len(got) != 0 {
			t.Fatalf("rejected v1 file must not serve entries, got %s", got)
		}
	})

	t.Run("rejects_bare_key_and_harness_mismatch", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commands.json")
		bad := `{"schema_version":2,"entries":{"/work/bare":{"harness":"agy","cwd":"/work/bare","commands":[{"name":"a"}],"seq":1},"agy\u0000/work/mis":{"harness":"codex","cwd":"/work/mis","commands":[{"name":"b"}],"seq":2}}}`
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if s.LoadErr() == nil {
			t.Fatal("expected bare key / harness mismatch to report LoadErr")
		}
		if got := s.recallRawFor(sessionproto.HarnessAgy, "/work/bare"); len(got) != 0 {
			t.Fatalf("bare key must be ignored, got %s", got)
		}
		if got := s.recallRawFor(sessionproto.HarnessAgy, "/work/mis"); len(got) != 0 {
			t.Fatalf("mismatched harness key must be ignored, got %s", got)
		}
	})

	t.Run("skips_explicit_archived_entries_bucket_and_preserves_on_save", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commands.json")
		migrated := `{"schema_version":2,"entries":{"agy\u0000/work/a":{"harness":"agy","cwd":"/work/a","commands":[{"name":"plan"}],"seq":2}},"archived_entries":{"claude\u0000/work/old":{"harness":"claude","cwd":"/work/old","commands":[{"name":"old"}],"seq":1,"archived":true}}}`
		if err := os.WriteFile(path, []byte(migrated), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if err := s.LoadErr(); err != nil {
			t.Fatalf("archived_entries bucket must be skipped silently without LoadErr, got %v", err)
		}
		if got := string(s.recallRawFor(sessionproto.HarnessAgy, "/work/a")); got != `[{"name":"plan"}]` {
			t.Fatalf("active agy entry should still recall cleanly, got %s", got)
		}
		// 写入活跃条目后，archived_entries 桶必须被原样保留。
		s.RememberFor(sessionproto.HarnessCodex, "/work/b", json.RawMessage(`[{"name":"review"}]`))
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved commandsFileV2
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		if got := saved.ArchivedEntries["claude\x00/work/old"]; got == nil || got.Harness != "claude" || !got.Archived {
			t.Fatalf("archived_entries lost after RememberFor: %+v", saved.ArchivedEntries)
		}
	})

	t.Run("skips_explicit_archived_flag_in_entries", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commands.json")
		migrated := `{"schema_version":2,"entries":{"claude\u0000/work/old":{"harness":"claude","cwd":"/work/old","commands":[{"name":"old"}],"seq":1,"archived":true},"agy\u0000/work/a":{"harness":"agy","cwd":"/work/a","commands":[{"name":"plan"}],"seq":2}}}`
		if err := os.WriteFile(path, []byte(migrated), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if err := s.LoadErr(); err != nil {
			t.Fatalf("explicitly archived entry must be skipped silently without LoadErr, got %v", err)
		}
		if got := string(s.recallRawFor(sessionproto.HarnessAgy, "/work/a")); got != `[{"name":"plan"}]` {
			t.Fatalf("active agy entry should still recall cleanly, got %s", got)
		}
		// 写入新条目触发 save() 后，原本位于 entries 中的 archived 条目必须保留进 archived_entries，不得静默丢失。
		s.RememberFor(sessionproto.HarnessCodex, "/work/b", json.RawMessage(`[{"name":"review"}]`))
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved commandsFileV2
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		if got := saved.ArchivedEntries["claude\x00/work/old"]; got == nil || got.Harness != "claude" || got.Cwd != "/work/old" || !got.Archived {
			t.Fatalf("archived entry from entries lost after save: %+v", saved.ArchivedEntries)
		}
		if _, leaked := saved.Entries["claude\x00/work/old"]; leaked {
			t.Fatalf("archived entry should not remain in active entries after save: %+v", saved.Entries)
		}
	})

	t.Run("entries_archived_does_not_overwrite_existing_archived_entries", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "commands.json")
		migrated := `{"schema_version":2,"entries":{"claude\u0000/work/old":{"harness":"claude","cwd":"/work/old","commands":[{"name":"stale"}],"seq":1,"archived":true}},"archived_entries":{"claude\u0000/work/old":{"harness":"claude","cwd":"/work/old","commands":[{"name":"keep"}],"seq":9,"archived":true}}}`
		if err := os.WriteFile(path, []byte(migrated), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if err := s.LoadErr(); err != nil {
			t.Fatalf("unexpected LoadErr: %v", err)
		}
		s.RememberFor(sessionproto.HarnessAgy, "/work/a", json.RawMessage(`[{"name":"plan"}]`))
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved commandsFileV2
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		got := saved.ArchivedEntries["claude\x00/work/old"]
		if got == nil || got.Seq != 9 || string(got.Commands) != `[{"name":"keep"}]` {
			t.Fatalf("existing archived_entries entry was overwritten: %+v", got)
		}
	})

	t.Run("rejects_unarchived_unknown_or_removed_harness_in_active_entries", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body string
		}{
			{
				name: "unarchived_claude",
				body: `{"schema_version":2,"entries":{"claude\u0000/work/old":{"harness":"claude","cwd":"/work/old","commands":[{"name":"old"}],"seq":1},"agy\u0000/work/a":{"harness":"agy","cwd":"/work/a","commands":[{"name":"plan"}],"seq":2}}}`,
			},
			{
				name: "typo_harness",
				body: `{"schema_version":2,"entries":{"agyy\u0000/work/bad":{"harness":"agyy","cwd":"/work/bad","commands":[{"name":"oops"}],"seq":1},"agy\u0000/work/a":{"harness":"agy","cwd":"/work/a","commands":[{"name":"plan"}],"seq":2}}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "commands.json")
				if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
				s := NewCommandStore(path)
				if s.LoadErr() == nil {
					t.Fatalf("expected LoadErr for unarchived unknown harness in %s", tc.name)
				}
				if got := string(s.recallRawFor(sessionproto.HarnessAgy, "/work/a")); got != `[{"name":"plan"}]` {
					t.Fatalf("valid active agy entry should still recall, got %s", got)
				}
			})
		}
	})

	t.Run("rejects_invalid_archived_entries_and_fills_missing_cwd", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body string
		}{
			{
				name: "null_archived_entry",
				body: `{"schema_version":2,"entries":{},"archived_entries":{"claude\u0000/work/nil":null}}`,
			},
			{
				name: "bare_key_without_sep",
				body: `{"schema_version":2,"entries":{},"archived_entries":{"/work/bare":{"harness":"claude","cwd":"/work/bare","commands":[],"seq":1,"archived":true}}}`,
			},
			{
				name: "empty_prefix",
				body: `{"schema_version":2,"entries":{},"archived_entries":{"\u0000/work/empty":{"harness":"claude","cwd":"/work/empty","commands":[],"seq":1,"archived":true}}}`,
			},
			{
				name: "harness_mismatch",
				body: `{"schema_version":2,"entries":{},"archived_entries":{"claude\u0000/work/mis":{"harness":"agy","cwd":"/work/mis","commands":[],"seq":1,"archived":true}}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "commands.json")
				if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
				s := NewCommandStore(path)
				if s.LoadErr() == nil {
					t.Fatalf("expected LoadErr for invalid archived_entries case %s", tc.name)
				}
			})
		}

		// 合法但缺失 cwd 的归档条目应自动补全 cwd 且不报错。
		path := filepath.Join(t.TempDir(), "commands.json")
		valid := `{"schema_version":2,"entries":{},"archived_entries":{"claude\u0000/work/auto":{"harness":"claude","commands":[{"name":"old"}],"seq":3,"archived":true}}}`
		if err := os.WriteFile(path, []byte(valid), 0o600); err != nil {
			t.Fatal(err)
		}
		s := NewCommandStore(path)
		if err := s.LoadErr(); err != nil {
			t.Fatalf("valid archived entry missing cwd should not error, got %v", err)
		}
		if got := s.archived["claude\x00/work/auto"]; got == nil || got.Cwd != "/work/auto" {
			t.Fatalf("expected archived cwd backfilled to /work/auto, got %+v", got)
		}
	})
}

func TestCommandStoreRememberForDoesNotOverwriteOnLoadErr(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{
			name: "future_schema_v99",
			body: `{"schema_version":99,"entries":{"agy\u0000/work/keep":{"harness":"agy","cwd":"/work/keep","commands":[{"name":"keep"}],"seq":7}}}`,
		},
		{
			name: "corrupt_json",
			body: `{"schema_version":2,"entries":{truncated`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "commands.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			beforeSum := sha256.Sum256([]byte(tc.body))

			s := NewCommandStore(path)
			s.RememberFor(sessionproto.HarnessAgy, "/work/new", json.RawMessage(`[{"name":"plan"}]`))
			if s.LoadErr() == nil {
				t.Fatalf("expected LoadErr for %s", tc.name)
			}

			afterBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			afterSum := sha256.Sum256(afterBytes)
			if afterSum != beforeSum {
				t.Fatalf("commands.json was modified on disk: before=%x after=%x body=%q", beforeSum, afterSum, string(afterBytes))
			}
		})
	}
}
