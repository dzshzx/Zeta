package agystore

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func execTestSQLite(t *testing.T, dbPath, sql string) {
	t.Helper()
	if fsutil.SQLite3Path() == "" {
		t.Skip("sqlite3 not installed")
	}
	cmd := exec.Command(fsutil.SQLite3Path(), dbPath)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 failed: %v\n%s", err, out)
	}
}

func writeMinimalTranscript(t *testing.T, agyDir, id, prompt string) string {
	t.Helper()
	p := TranscriptPath(agyDir, id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-31T10:00:00Z","content":"<USER_REQUEST>` + prompt + `</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHiddenRootConversationsFilteredAndSpawnerCascadeDeleted(t *testing.T) {
	agyDir := t.TempDir()
	const (
		visibleID = "11111111-1111-4111-8111-111111111111"
		hiddenID  = "22222222-2222-4222-8222-222222222222"
		workerID  = "33333333-3333-4333-8333-333333333333"
	)
	visPath := writeMinimalTranscript(t, agyDir, visibleID, "visible root")
	hidPath := writeMinimalTranscript(t, agyDir, hiddenID, "hidden workflow root")
	wrkPath := writeMinimalTranscript(t, agyDir, workerID, "spawned hidden worker")

	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	execTestSQLite(t, dbPath, `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT NOT NULL DEFAULT '',
	preview TEXT NOT NULL DEFAULT '',
	step_count INTEGER NOT NULL DEFAULT 0,
	last_modified_time TEXT NOT NULL DEFAULT '',
	workspace_uris TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	parent_conversation_id TEXT NOT NULL DEFAULT '',
	spawner_conversation_id TEXT NOT NULL DEFAULT '',
	non_top_level NUMERIC NOT NULL DEFAULT 0,
	not_fully_idle NUMERIC NOT NULL DEFAULT 0,
	killed NUMERIC NOT NULL DEFAULT 0,
	last_user_input_time TEXT NOT NULL DEFAULT ''
);
CREATE TABLE conversations_fts (conversation_id TEXT, title TEXT);
CREATE TABLE conversation_parents (conversation_id TEXT PRIMARY KEY, parent_id TEXT NOT NULL);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, non_top_level)
VALUES ('`+visibleID+`', '可见会话', 'visible root', 2, '2026-12-31T10:00:00Z', 0);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, non_top_level)
VALUES ('`+hiddenID+`', '隐藏根会话', 'hidden workflow root', 2, '2026-12-31T10:01:00Z', 1);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, spawner_conversation_id, non_top_level)
VALUES ('`+workerID+`', '派生隐藏工', 'spawned hidden worker', 2, '2026-12-31T10:02:00Z', '`+visibleID+`', 1);
`)

	listed := ListedTranscriptFiles(agyDir)
	if !slices.Equal(listed, []string{visPath}) {
		t.Fatalf("ListedTranscriptFiles = %v, want only [%s]", listed, visPath)
	}
	if _, ok, err := Summarize(agyDir, hidPath); err != nil || ok {
		t.Fatalf("Summarize(hidden root) = ok:%v err:%v, want ok=false", ok, err)
	}
	if _, ok, err := Summarize(agyDir, wrkPath); err != nil || ok {
		t.Fatalf("Summarize(spawned worker) = ok:%v err:%v, want ok=false", ok, err)
	}
	sum, ok, err := Summarize(agyDir, visPath)
	if err != nil || !ok || sum.Title != "可见会话" {
		t.Fatalf("Summarize(visible) = (%+v, %v, %v)", sum, ok, err)
	}

	// 删除 visibleID 时，经 spawner_conversation_id 关联的 workerID 也应级联清理，无关的 hiddenID 不受影响。
	if hadBrain, err := Delete(agyDir, visibleID); err != nil || !hadBrain {
		t.Fatalf("Delete(visibleID) = (%v, %v), want (true, nil)", hadBrain, err)
	}
	if HasSessionData(agyDir, visibleID) || HasSessionData(agyDir, workerID) {
		t.Fatalf("expected visibleID and spawned workerID deleted: vis=%v wrk=%v",
			HasSessionData(agyDir, visibleID), HasSessionData(agyDir, workerID))
	}
	if !HasSessionData(agyDir, hiddenID) {
		t.Fatal("unrelated hiddenID should remain untouched")
	}
}

func TestQuerySQLiteSummariesFallsBackWithout167Columns(t *testing.T) {
	agyDir := t.TempDir()
	const legacyID = "44444444-4444-4444-8444-444444444444"
	visPath := writeMinimalTranscript(t, agyDir, legacyID, "legacy schema")
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	execTestSQLite(t, dbPath, `
CREATE TABLE conversation_summaries (
	conversation_id TEXT PRIMARY KEY,
	title TEXT NOT NULL DEFAULT '',
	preview TEXT NOT NULL DEFAULT '',
	step_count INTEGER NOT NULL DEFAULT 0,
	last_modified_time TEXT NOT NULL DEFAULT '',
	workspace_uris TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	parent_conversation_id TEXT NOT NULL DEFAULT '',
	not_fully_idle NUMERIC NOT NULL DEFAULT 0,
	killed NUMERIC NOT NULL DEFAULT 0,
	last_user_input_time TEXT NOT NULL DEFAULT ''
);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time)
VALUES ('`+legacyID+`', '旧库标题', 'legacy schema', 2, '2026-12-31T10:00:00Z');
`)
	listed := ListedTranscriptFiles(agyDir)
	if !slices.Equal(listed, []string{visPath}) {
		t.Fatalf("ListedTranscriptFiles(legacy DB) = %v, want [%s]", listed, visPath)
	}
	if got := ReadTitle(agyDir, legacyID); got != "旧库标题" {
		t.Fatalf("ReadTitle(legacy DB) = %q, want 旧库标题", got)
	}
}

func TestDeleteWorktreeDirSafeNoSymlinkTraversal(t *testing.T) {
	t.Run("normal_worktree_and_child_symlinks", func(t *testing.T) {
		agyDir := t.TempDir()
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "keep.txt")
		if err := os.WriteFile(outsideFile, []byte("precious"), 0o644); err != nil {
			t.Fatal(err)
		}

		const id = "55555555-5555-4555-8555-555555555555"
		wtDir := filepath.Join(agyDir, "worktrees", id)
		nested := filepath.Join(wtDir, "repo", "sub")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(nested, "a.txt"), []byte("tmp"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(wtDir, "linked-dir")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideFile, filepath.Join(nested, "linked-file")); err != nil {
			t.Fatal(err)
		}

		if _, err := Delete(agyDir, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := os.Lstat(wtDir); !os.IsNotExist(err) {
			t.Fatalf("expected worktrees/%s removed, err=%v", id, err)
		}
		if data, err := os.ReadFile(outsideFile); err != nil || string(data) != "precious" {
			t.Fatalf("symlink target was disturbed: data=%q err=%v", data, err)
		}
	})

	t.Run("symlinked_conversation_worktree_dir_not_traversed", func(t *testing.T) {
		agyDir := t.TempDir()
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "keep.txt")
		if err := os.WriteFile(outsideFile, []byte("untouched"), 0o644); err != nil {
			t.Fatal(err)
		}

		const id = "66666666-6666-4666-8666-666666666666"
		wtRoot := filepath.Join(agyDir, "worktrees")
		if err := os.MkdirAll(wtRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		wtLink := filepath.Join(wtRoot, id)
		if err := os.Symlink(outsideDir, wtLink); err != nil {
			t.Fatal(err)
		}

		if _, err := Delete(agyDir, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if data, err := os.ReadFile(outsideFile); err != nil || string(data) != "untouched" {
			t.Fatalf("symlinked conversation worktree target modified: data=%q err=%v", data, err)
		}
		if st, err := os.Lstat(wtLink); err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected symlinked conversation worktree left untouched, st=%v err=%v", st, err)
		}
	})

	t.Run("child_removal_error_leaves_worktree_dir_in_place", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("running as root ignores 0500 directory permissions")
		}
		agyDir := t.TempDir()
		const id = "77777777-7777-4777-8777-777777777777"
		wtDir := filepath.Join(agyDir, "worktrees", id)
		locked := filepath.Join(wtDir, "locked")
		if err := os.MkdirAll(locked, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "inside"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

		if err := removeWorktreeDirSafe(wtDir); err == nil {
			t.Fatal("expected error when child cannot be removed")
		}
		if _, err := os.Lstat(wtDir); err != nil {
			t.Fatalf("worktree dir should remain in place on child failure: %v", err)
		}
	})
}

func TestReadTitleAndSummarizeStripTerminalControl(t *testing.T) {
	agyDir := t.TempDir()
	const id = "88888888-8888-4888-8888-888888888888"
	trPath := writeMinimalTranscript(t, agyDir, id, "fallback preview")

	// 1. 仅含 ANSI 与 BiDi 控制字符的批注标题应视为无效并回退到 ZetaMeta。
	annPath := AnnotationPath(agyDir, id)
	if err := os.MkdirAll(filepath.Dir(annPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(annPath, []byte("title: \"\\033[31m\\033[0m\u202e\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	WriteZetaMeta(agyDir, id, ZetaMeta{Title: "\x1b[32m干净\t标题\x1b[0m\u202e\n副题"})
	if got := ReadTitle(agyDir, id); got != "干净 标题 副题" {
		t.Fatalf("ReadTitle = %q, want 干净 标题 副题", got)
	}
	sum, ok, err := Summarize(agyDir, trPath)
	if err != nil || !ok || sum.Title != "干净 标题 副题" {
		t.Fatalf("Summarize = (%+v, %v, %v)", sum, ok, err)
	}
}

func TestNormalizeToolNameStripsDefaultAPINamespace(t *testing.T) {
	if got := NormalizeToolNameFor("default_api:swarm", nil, "", ""); got != "swarm" {
		t.Fatalf("NormalizeToolNameFor(default_api:swarm) = %q, want swarm", got)
	}
	if got := NormalizeToolNameFor("default_api:mcp_srv_tool", nil, "", ""); got != "mcp__srv__tool" {
		t.Fatalf("NormalizeToolNameFor(default_api:mcp_srv_tool) = %q, want mcp__srv__tool", got)
	}
}

func TestIsAgySessionCmdline167Parity(t *testing.T) {
	for _, argv := range [][]string{
		{"agy", "conversations", "clean", "--hidden", "--dry-run"},
		{"agy", "conversations", "clean", "--agent", "worker,explore", "--older-than", "1m", "-y"},
		{"agy", "conversations", "clean", "--hidden", "--agent", "worker", "--keep-recent", "5"},
		{"agy", "models", "-h"},
		{"agy", "agents", "--help"},
		{"agy", "agent", "--help"},
	} {
		if IsAgySessionCmdline(argv) {
			t.Errorf("IsAgySessionCmdline(%q) = true, want false", argv)
		}
	}
}
