package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasRule(vs []Violation, rule string) bool {
	for _, v := range vs {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

func TestBrokenFixturesMustFail(t *testing.T) {
	cfg := Config{MaxNext: 5, MaxActiveTasks: 4}

	t.Run("broken-link", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, filepath.Join(dir, "TODO.md"), "# 待办\n\n## 接下来做\n\n- [ ] **断链** [docs/task/26-12-99-missing.md](docs/task/26-12-99-missing.md)\n")
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "broken-link") {
			t.Fatalf("expected broken-link violation, got %v", vs)
		}
	})

	t.Run("archive-ref", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, filepath.Join(dir, "docs/task/archive/26-12-01-old.md"), "# old\n")
		writeFixture(t, filepath.Join(dir, "TODO.md"), "# 待办\n\n## 排队\n\n- [ ] **归档** [old](docs/task/archive/26-12-01-old.md)\n")
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "archive-ref") || !hasRule(vs, "archive-dir") {
			t.Fatalf("expected archive-ref and archive-dir violations, got %v", vs)
		}
	})

	t.Run("task-all-checked", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, filepath.Join(dir, "docs/task/26-12-18-done.md"), "# Done\n\n## 进度\n\n- [x] a\n- [X] b\n")
		writeFixture(t, filepath.Join(dir, "TODO.md"), "# 待办\n\n## 接下来做\n\n- [ ] **done** [docs/task/26-12-18-done.md](docs/task/26-12-18-done.md)\n")
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "task-all-checked") {
			t.Fatalf("expected task-all-checked violation, got %v", vs)
		}
	})

	t.Run("next-limit", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, filepath.Join(dir, "TODO.md"), "# 待办\n\n## 接下来做\n\n- [ ] 1\n- [ ] 2\n- [ ] 3\n- [ ] 4\n- [ ] 5\n- [ ] 6\n")
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "next-limit") {
			t.Fatalf("expected next-limit violation, got %v", vs)
		}
	})

	t.Run("active-task-limit", func(t *testing.T) {
		dir := t.TempDir()
		todo := "# 待办\n\n## 排队\n\n"
		for _, name := range []string{"26-12-01-a.md", "26-12-02-b.md", "26-12-03-c.md", "26-12-04-d.md", "26-12-05-e.md"} {
			writeFixture(t, filepath.Join(dir, "docs/task", name), "# t\n\n- [ ] x\n")
			todo += "- [ ] **t** [docs/task/" + name + "](docs/task/" + name + ")\n"
		}
		writeFixture(t, filepath.Join(dir, "TODO.md"), todo)
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "active-task-limit") {
			t.Fatalf("expected active-task-limit violation, got %v", vs)
		}
	})

	t.Run("one-doc-one-pointer", func(t *testing.T) {
		dir := t.TempDir()
		writeFixture(t, filepath.Join(dir, "docs/task/26-12-18-dup.md"), "# dup\n\n- [ ] a\n- [ ] b\n")
		writeFixture(t, filepath.Join(dir, "docs/task/26-12-18-orphan.md"), "# orphan\n\n- [ ] a\n")
		writeFixture(t, filepath.Join(dir, "TODO.md"), "# 待办\n\n## 排队\n\n- [ ] **a** [docs/task/26-12-18-dup.md](docs/task/26-12-18-dup.md)\n- [ ] **b** [docs/task/26-12-18-dup.md](docs/task/26-12-18-dup.md)\n")
		vs, err := CheckRepo(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasRule(vs, "one-doc-one-pointer") || len(vs) != 2 {
			t.Fatalf("expected 2 one-doc-one-pointer violations (dup + orphan), got %v", vs)
		}
	})
}

func TestRepoTodoGate(t *testing.T) {
	root := filepath.Clean("../..")
	vs, err := CheckRepo(root, Config{MaxNext: 5, MaxActiveTasks: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 0 {
		for _, v := range vs {
			t.Error(v.String())
		}
	}
}
