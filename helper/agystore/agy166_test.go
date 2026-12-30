package agystore

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPbtxtCorruptedFilesReadZeroAndRepairAtomically(t *testing.T) {
	corrupted := []struct {
		name string
		raw  []byte
		fix  func(agyDir, id string) error
		want Annotation
	}{
		{
			name: "null_bytes",
			raw:  []byte{0, 0, 0, 0},
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "repaired") },
			want: Annotation{Title: "repaired"},
		},
		{
			name: "truncated_string",
			raw:  []byte(`title: "unclosed`),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "clean") },
			want: Annotation{Title: "clean"},
		},
		{
			name: "truncated_trailing_backslash",
			raw:  []byte(`title: "abc\`),
			fix:  func(d, id string) error { return SetAnnotationPinned(d, id, true) },
			want: Annotation{Pinned: true},
		},
		{
			name: "truncated_boolean",
			raw:  []byte("title: \"kept\"\npinned: tr"),
			fix:  func(d, id string) error { return SetAnnotationPinned(d, id, true) },
			want: Annotation{Pinned: true},
		},
		{
			name: "truncated_unclosed_block",
			raw:  []byte("meta {\n  a: 1"),
			fix:  func(d, id string) error { return SetAnnotationArchived(d, id, true) },
			want: Annotation{Archived: true},
		},
		{
			name: "truncated_bare_key",
			raw:  []byte("pinned"),
			fix:  func(d, id string) error { return SetAnnotationArchived(d, id, true) },
			want: Annotation{Archived: true},
		},
		{
			name: "truncated_key_colon_eof",
			raw:  []byte("title:"),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "fixed") },
			want: Annotation{Title: "fixed"},
		},
		{
			name: "non_string_title_int",
			raw:  []byte("title: 123\npinned: true\n"),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "ok") },
			want: Annotation{Title: "ok"},
		},
		{
			name: "non_string_title_ident",
			raw:  []byte("title: FOO\n"),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "ok") },
			want: Annotation{Title: "ok"},
		},
		{
			name: "quoted_bool_rejected",
			raw:  []byte(`archived: "true"` + "\n"),
			fix:  func(d, id string) error { return SetAnnotationArchived(d, id, true) },
			want: Annotation{Archived: true},
		},
		{
			name: "mismatched_block_delimiter",
			raw:  []byte("meta { a: 1 >\n"),
			fix:  func(d, id string) error { return SetAnnotationPinned(d, id, false) },
			want: Annotation{},
		},
		{
			name: "malformed_list_double_comma",
			raw:  []byte("tags: [\"a\",,\"b\"]\n"),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "list-ok") },
			want: Annotation{Title: "list-ok"},
		},
		{
			name: "control_byte_outside_string",
			raw:  []byte("title: \"a\"\x01\n"),
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "ctrl-ok") },
			want: Annotation{Title: "ctrl-ok"},
		},
		{
			name: "invalid_utf8",
			raw:  []byte{0xff, 0xfe, '\n'},
			fix:  func(d, id string) error { return SetAnnotationTitle(d, id, "utf8-ok") },
			want: Annotation{Title: "utf8-ok"},
		},
	}

	for _, tc := range corrupted {
		t.Run(tc.name, func(t *testing.T) {
			agyDir := t.TempDir()
			id := "11111111-1111-4111-8111-111111111111"
			path := AnnotationPath(agyDir, id)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, tc.raw, 0o644); err != nil {
				t.Fatal(err)
			}

			if got := ReadAnnotation(agyDir, id); got != (Annotation{}) {
				t.Fatalf("ReadAnnotation = %+v, want zero Annotation{}", got)
			}
			afterRead, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile after ReadAnnotation: %v", err)
			}
			if !bytes.Equal(afterRead, tc.raw) {
				t.Fatalf("ReadAnnotation modified file: got %q, want %q", afterRead, tc.raw)
			}

			if err := tc.fix(agyDir, id); err != nil {
				t.Fatalf("repair write failed: %v", err)
			}
			repaired, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile after repair: %v", err)
			}
			if _, ok := parseAnnotationFields(string(repaired)); !ok {
				t.Fatalf("repaired file is not valid pbtxt: %q", repaired)
			}
			if got := ReadAnnotation(agyDir, id); got != tc.want {
				t.Fatalf("ReadAnnotation after repair = %+v, want %+v (file=%q)", got, tc.want, repaired)
			}
		})
	}
}

func TestPbtxtPreservesUnknownFieldsNoSpaceBoolsAndNestedBlocks(t *testing.T) {
	agyDir := t.TempDir()
	id := "22222222-2222-4222-8222-222222222222"
	path := AnnotationPath(agyDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := strings.Join([]string{
		`# comment line`,
		`title: "\344\270\255\346\226\207" " 标题"`,
		`pinned:true`,
		`archived:true`,
		`archived: false`,
		`plan_execute:true`,
		`interactively_resumed:true`,
		`future_mode: NEWER_ENUM_VALUE`,
		`tags: ["alpha", "beta"]`,
		`extra { title: "inner" }`,
		``,
	}, "\n")
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ReadAnnotation(agyDir, id)
	want := Annotation{Title: "中文 标题", Pinned: true, Archived: false}
	if got != want {
		t.Fatalf("ReadAnnotation = %+v, want %+v", got, want)
	}

	if err := SetAnnotationPinned(agyDir, id, false); err != nil {
		t.Fatalf("SetAnnotationPinned(false): %v", err)
	}
	if err := SetAnnotationTitle(agyDir, id, "新标题"); err != nil {
		t.Fatalf("SetAnnotationTitle: %v", err)
	}

	updatedBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := string(updatedBytes)
	for _, keep := range []string{
		"plan_execute:true",
		"interactively_resumed:true",
		"future_mode: NEWER_ENUM_VALUE",
		`extra { title: "inner" }`,
	} {
		if !strings.Contains(updated, keep) {
			t.Fatalf("expected updated pbtxt to preserve %q, got:\n%s", keep, updated)
		}
	}
	if gotAfter := ReadAnnotation(agyDir, id); gotAfter != (Annotation{Title: "新标题", Pinned: false, Archived: false}) {
		t.Fatalf("ReadAnnotation after update = %+v, file=\n%s", gotAfter, updated)
	}
}

func TestPbtxtWritePropagatesFilesystemReadError(t *testing.T) {
	t.Run("annotation_path_is_directory", func(t *testing.T) {
		agyDir := t.TempDir()
		id := "33333333-3333-4333-8333-333333333333"
		path := AnnotationPath(agyDir, id)
		sentinel := filepath.Join(path, "keep")
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sentinel, []byte("stay"), 0o644); err != nil {
			t.Fatal(err)
		}

		for name, fn := range map[string]func() error{
			"title":    func() error { return SetAnnotationTitle(agyDir, id, "x") },
			"pinned":   func() error { return SetAnnotationPinned(agyDir, id, true) },
			"archived": func() error { return SetAnnotationArchived(agyDir, id, true) },
		} {
			if err := fn(); err == nil {
				t.Fatalf("%s: expected error when annotation path is a directory", name)
			}
		}
		if data, err := os.ReadFile(sentinel); err != nil || string(data) != "stay" {
			t.Fatalf("directory entry disturbed: data=%q err=%v", data, err)
		}
	})

	t.Run("annotation_path_unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("running as root ignores 0000 file permissions")
		}
		agyDir := t.TempDir()
		id := "44444444-4444-4444-8444-444444444444"
		path := AnnotationPath(agyDir, id)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		const orig = "title: \"secret\"\n"
		if err := os.WriteFile(path, []byte(orig), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

		for name, fn := range map[string]func() error{
			"title":    func() error { return SetAnnotationTitle(agyDir, id, "overwrite") },
			"pinned":   func() error { return SetAnnotationPinned(agyDir, id, true) },
			"archived": func() error { return SetAnnotationArchived(agyDir, id, true) },
		} {
			if err := fn(); err == nil {
				t.Fatalf("%s: expected permission error on unreadable file", name)
			}
		}
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != orig {
			t.Fatalf("unreadable file was overwritten: got=%q err=%v", got, err)
		}
	})
}

func TestWriteZetaMetaDoesNotRecreateDeletedSession(t *testing.T) {
	agyDir := t.TempDir()
	id := "55555555-5555-4555-8555-555555555555"
	brainDir := filepath.Join(agyDir, "brain", id)
	if err := os.MkdirAll(brainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "transcript.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Delete(agyDir, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	WriteZetaMeta(agyDir, id, ZetaMeta{Title: "late auto title"})
	if _, err := os.Lstat(brainDir); !os.IsNotExist(err) {
		t.Fatalf("brain dir recreated after Delete: err=%v", err)
	}
	if HasSessionData(agyDir, id) {
		t.Fatal("HasSessionData = true after Delete + late WriteZetaMeta")
	}
}

func TestWriteZetaMetaAndDeleteConcurrentNoOrphan(t *testing.T) {
	for i := range 20 {
		agyDir := t.TempDir()
		id := "66666666-6666-4666-8666-666666666666"
		brainDir := filepath.Join(agyDir, "brain", id)
		if err := os.MkdirAll(brainDir, 0o755); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			for range 50 {
				WriteZetaMeta(agyDir, id, ZetaMeta{Title: "late"})
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			_, _ = Delete(agyDir, id)
		}()
		close(start)
		wg.Wait()

		if _, err := os.Lstat(brainDir); !os.IsNotExist(err) {
			t.Fatalf("iter %d: orphaned brain dir left behind: err=%v", i, err)
		}
		if HasSessionData(agyDir, id) {
			t.Fatalf("iter %d: HasSessionData = true after concurrent Delete + WriteZetaMeta", i)
		}
	}
}

func TestIsAgySessionCmdline166Parity(t *testing.T) {
	for _, argv := range [][]string{
		{"agy", "update", "-h"},
		{"agy", "update", "--help"},
		{"agy", "help", "update"},
		{"agy", "remote-control", "status"},
		{"agy", "remote-control", "stop"},
	} {
		if IsAgySessionCmdline(argv) {
			t.Errorf("IsAgySessionCmdline(%q) = true, want false", argv)
		}
	}
}
