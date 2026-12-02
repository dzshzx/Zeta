package dirpicker

import (
	"slices"
	"testing"
)

func TestNormalizePath(t *testing.T) {
	cases := []struct {
		in, home string
		want     string
		ok       bool
	}{
		{"/home/u/proj/", "/home/u", "/home/u/proj", true},
		{"  /a/b/../c ", "/home/u", "/a/c", true},
		{"~", "/home/u", "/home/u", true},
		{"~/work/", "/home/u", "/home/u/work", true},
		{"~/work", "/home/u/", "/home/u/work", true},
		{"/", "/home/u", "/", true},
		{"rel/path", "/home/u", "", false},
		{"~other", "/home/u", "", false},
		{"", "/home/u", "", false},
		{"~", "", "", false},
		{"~/work", "", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizePath(tc.in, tc.home)
		if got != tc.want || ok != tc.ok {
			t.Errorf("NormalizePath(%q, %q) = (%q, %v), want (%q, %v)", tc.in, tc.home, got, ok, tc.want, tc.ok)
		}
	}
}

func TestInitialAndParentPath(t *testing.T) {
	if got := InitialPath("/cur", "/def", "/home/u"); got != "/cur" {
		t.Fatalf("current: got %q", got)
	}
	if got := InitialPath("", "/def", "/home/u"); got != "/def" {
		t.Fatalf("default: got %q", got)
	}
	if got := InitialPath("", "", "/home/u"); got != "/home/u" {
		t.Fatalf("home: got %q", got)
	}
	if got := InitialPath("", "", ""); got != "/" {
		t.Fatalf("root fallback: got %q", got)
	}
	if ParentPath("/") != "" || ParentPath("") != "" {
		t.Fatalf("root parent should be empty")
	}
	if got := ParentPath("/home"); got != "/" {
		t.Fatalf("ParentPath(/home) = %q", got)
	}
	if got := ParentPath("/home/u/proj"); got != "/home/u" {
		t.Fatalf("ParentPath(/home/u/proj) = %q", got)
	}
}

func TestBuildShortcutsDedupeCollisionAndLimit(t *testing.T) {
	got := BuildShortcuts("/home/u/work", "/home/u", []string{
		"/home/u/work",          // 与默认目录重复
		"/home/u",               // 与家目录重复
		"/",                     // 与根目录重复
		"relative",              // 无效相对路径
		"/home/u/work/Zeta",     // 1
		"/srv/a/app",            // 2（重名）
		"/srv/b/app",            // 3（重名）
		"/srv/a/app",            // 重复
		"/opt/one",              // 4
		"/opt/two",              // 5
		"/opt/three",            // 6
		"/opt/seven-over-limit", // 超过 6 个应截掉
	})
	want := []Shortcut{
		{Kind: ShortcutDefault, Path: "/home/u/work"},
		{Kind: ShortcutHome, Path: "/home/u"},
		{Kind: ShortcutRoot, Path: "/"},
		{Kind: ShortcutRecent, Path: "/home/u/work/Zeta", Label: "Zeta"},
		{Kind: ShortcutRecent, Path: "/srv/a/app", Label: "a/app"},
		{Kind: ShortcutRecent, Path: "/srv/b/app", Label: "b/app"},
		{Kind: ShortcutRecent, Path: "/opt/one", Label: "one"},
		{Kind: ShortcutRecent, Path: "/opt/two", Label: "two"},
		{Kind: ShortcutRecent, Path: "/opt/three", Label: "three"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("shortcuts:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestBuildShortcutsRootChildCollision(t *testing.T) {
	got := BuildShortcuts("", "/home/u", []string{"/app", "/work/app"})
	want := []Shortcut{
		{Kind: ShortcutDefault, Path: "/home/u"},
		{Kind: ShortcutHome, Path: "/home/u"},
		{Kind: ShortcutRoot, Path: "/"},
		{Kind: ShortcutRecent, Path: "/app", Label: "/app"},
		{Kind: ShortcutRecent, Path: "/work/app", Label: "work/app"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("root-child collision:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestStateFiveVisualStatesAndHiddenToggle(t *testing.T) {
	st := New(Config{
		Mode:       ModeNewChat,
		Current:    "/home/u/work",
		DefaultCwd: "/home/u/work",
		Home:       "/home/u",
		Recent:     []string{"/home/u/work/Zeta"},
	})
	if st.ShowHidden {
		t.Fatal("显示隐藏文件夹默认必须关闭")
	}

	// 1. 正常状态
	_, seq, ok := st.BeginLoad(st.Path)
	if !ok || !st.Loading || st.CanConfirm() {
		t.Fatalf("加载中状态不对：ok=%v loading=%v confirm=%v", ok, st.Loading, st.CanConfirm())
	}
	st.ApplyList(seq, ListResult{
		Path: "/home/u/work",
		Entries: []Entry{
			{Name: ".git"},
			{Name: "Zeta"},
			{Name: "notes", Target: "/mnt/data/notes"},
		},
		Total: 3,
	})
	if st.Status() != StatusReady || !st.CanConfirm() || st.DimList() || !st.CanGoUp() || st.Truncated {
		t.Fatalf("正常状态不对：status=%v confirm=%v dim=%v up=%v", st.Status(), st.CanConfirm(), st.DimList(), st.CanGoUp())
	}
	if vis := st.VisibleEntries(); len(vis) != 2 || vis[0].Name != "Zeta" || vis[1].Target != "/mnt/data/notes" {
		t.Fatalf("隐藏关闭时列表不对：%+v", vis)
	}
	st.SetShowHidden(true)
	if vis := st.VisibleEntries(); len(vis) != 3 || vis[0].Name != ".git" {
		t.Fatalf("隐藏开启时列表不对：%+v", vis)
	}

	// 2. 路径栏有未提交修改：原列表变淡、按钮置灰；按「前往」后恢复
	st.SetInput("/home/u/work/Ze")
	if st.Status() != StatusEditing || !st.DimList() || st.CanConfirm() || !st.HasUncommittedInput() {
		t.Fatalf("编辑中状态不对：status=%v dim=%v confirm=%v", st.Status(), st.DimList(), st.CanConfirm())
	}
	st.SetInput("/home/u/work/Zeta")
	target, seq, ok := st.SubmitInput()
	if !ok || target != "/home/u/work/Zeta" {
		t.Fatalf("提交路径失败：target=%q ok=%v", target, ok)
	}
	st.ApplyList(seq, ListResult{Path: "/home/u/work/Zeta", Entries: []Entry{{Name: "hub"}}, Total: 1})
	if st.Status() != StatusReady || !st.CanConfirm() || st.DimList() {
		t.Fatalf("提交后未恢复正常：status=%v confirm=%v dim=%v", st.Status(), st.CanConfirm(), st.DimList())
	}

	// 3. 目录不存在 / 不是目录 / 没有权限：只剩上级目录，按钮置灰
	for _, kind := range []ProblemKind{ProblemMissing, ProblemNotDir, ProblemDenied} {
		_, seq, _ = st.BeginLoad("/srv/bad")
		st.ApplyList(seq, ListResult{Path: "/srv/bad", ProblemKind: kind, Problem: "bad dir"})
		if st.Status() != StatusProblem || st.CanConfirm() || !st.CanGoUp() || len(st.VisibleEntries()) != 0 {
			t.Fatalf("问题态(%s)不对：status=%v confirm=%v up=%v entries=%d", kind, st.Status(), st.CanConfirm(), st.CanGoUp(), len(st.VisibleEntries()))
		}
	}

	// 4. 连不上设备：按钮仍可用，路径栏仍可直接改路径
	_, seq, _ = st.BeginLoad("/home/u/work/Zeta")
	st.ApplyList(seq, ListResult{Path: "/home/u/work/Zeta", Unreachable: "timeout"})
	if st.Status() != StatusUnreachable || !st.CanConfirm() {
		t.Fatalf("连不上状态不对：status=%v confirm=%v", st.Status(), st.CanConfirm())
	}
	st.SetInput("~/custom")
	if st.Status() != StatusUnreachable || !st.CanConfirm() {
		t.Fatalf("连不上时修改路径仍应可确认：status=%v confirm=%v", st.Status(), st.CanConfirm())
	}
	if p, ok := st.ConfirmPath(); !ok || p != "/home/u/custom" {
		t.Fatalf("连不上时 ConfirmPath = (%q, %v), want /home/u/custom", p, ok)
	}
	st.SetInput("not-abs")
	if st.CanConfirm() {
		t.Fatal("连不上但输入非法相对路径时不应允许确认")
	}

	// 5. 文件夹超过 2000 个：截断标志为真，按钮可用
	_, seq, _ = st.BeginLoad("/")
	st.ApplyList(seq, ListResult{Path: "/", Entries: []Entry{{Name: "etc"}}, Total: 2500, Truncated: true})
	if st.Status() != StatusReady || !st.Truncated || st.Total != 2500 || !st.CanConfirm() || st.CanGoUp() {
		t.Fatalf("超过 2000 态或根目录状态不对：status=%v trunc=%v confirm=%v up=%v", st.Status(), st.Truncated, st.CanConfirm(), st.CanGoUp())
	}
}

func TestStateApplyCheckThreeOutcomes(t *testing.T) {
	newReady := func(mode Mode) *State {
		st := New(Config{Mode: mode, Current: "/home/u/work", DefaultCwd: "/home/u/work", Home: "/home/u"})
		_, seq, _ := st.BeginLoad("/home/u/work")
		st.ApplyList(seq, ListResult{Path: "/home/u/work", Entries: []Entry{{Name: "a"}}, Total: 1})
		return st
	}

	// 结果 1：进得去 → 两种模式都 ConfirmAccept
	for _, mode := range []Mode{ModeNewChat, ModeDefaultCwd} {
		st := newReady(mode)
		p, seq, ok := st.BeginCheck()
		if !ok || p != "/home/u/work" || !st.Checking || st.CanConfirm() {
			t.Fatalf("BeginCheck failed: p=%q ok=%v checking=%v", p, ok, st.Checking)
		}
		act, applied := st.ApplyCheck(seq, CheckResult{Path: p})
		if !applied || act != ConfirmAccept || st.Checking {
			t.Fatalf("mode %v ok check: act=%v applied=%v", mode, act, applied)
		}
	}

	// 结果 2：进不去 → 两种模式都 ConfirmBlocked，原因写进列表区、按钮置灰、不关选择器
	for _, mode := range []Mode{ModeNewChat, ModeDefaultCwd} {
		st := newReady(mode)
		p, seq, _ := st.BeginCheck()
		act, applied := st.ApplyCheck(seq, CheckResult{Path: p, Problem: "no permission"})
		if !applied || act != ConfirmBlocked || st.Status() != StatusProblem || st.Problem != "no permission" || st.CanConfirm() {
			t.Fatalf("mode %v blocked check: act=%v status=%v problem=%q confirm=%v", mode, act, st.Status(), st.Problem, st.CanConfirm())
		}
	}

	// 结果 3：查不成（连不上）或「连接」关着 → 新对话放行（ConfirmAccept），默认工作目录问「仍然保存」（ConfirmAskSave）
	for _, res := range []CheckResult{
		{Path: "/home/u/work", Unchecked: "timeout"},
		{Path: "/home/u/work", Off: true},
	} {
		stChat := newReady(ModeNewChat)
		_, seq, _ := stChat.BeginCheck()
		if act, ok := stChat.ApplyCheck(seq, res); !ok || act != ConfirmAccept {
			t.Fatalf("new chat unchecked(%+v): act=%v ok=%v", res, act, ok)
		}

		stDef := newReady(ModeDefaultCwd)
		_, seq, _ = stDef.BeginCheck()
		if act, ok := stDef.ApplyCheck(seq, res); !ok || act != ConfirmAskSave {
			t.Fatalf("default cwd unchecked(%+v): act=%v ok=%v", res, act, ok)
		}
	}
}

func TestStateStaleResponsesAndInvalidInput(t *testing.T) {
	st := New(Config{Mode: ModeNewChat, Current: "/home/u", Home: "/home/u"})
	_, seq1, _ := st.Enter("a")
	_, seq2, _ := st.Enter("b")
	if st.ApplyList(seq1, ListResult{Path: "/home/u/a", Entries: []Entry{{Name: "old"}}}) {
		t.Fatal("过时的列目录回包不应被采纳")
	}
	if !st.ApplyList(seq2, ListResult{Path: "/home/u/a/b", Entries: []Entry{{Name: "new"}}}) {
		t.Fatal("最新回包应被采纳")
	}

	// 提交非绝对路径：不发请求，直接报 ProblemInvalid
	st.SetInput("relative/dir")
	if _, _, ok := st.SubmitInput(); ok {
		t.Fatal("相对路径不应发起加载")
	}
	if st.Status() != StatusProblem || st.ProblemKind != ProblemInvalid || st.Problem == "" || st.CanConfirm() {
		t.Fatalf("非法路径状态不对：status=%v kind=%v problem=%q", st.Status(), st.ProblemKind, st.Problem)
	}
	// 同文本重设不离开 ProblemInvalid
	st.SetInput("relative/dir")
	if st.Status() != StatusProblem || st.HasUncommittedInput() {
		t.Fatalf("未改输入时应保持 ProblemInvalid：status=%v dirty=%v", st.Status(), st.HasUncommittedInput())
	}
	// 改回旧路径 s.Path（/home/u/a/b）时应标记为未提交，允许重新按「前往」加载
	st.SetInput("/home/u/a/b")
	if st.Status() != StatusEditing || !st.HasUncommittedInput() || st.CanConfirm() {
		t.Fatalf("ProblemInvalid 后改回旧路径应可重新提交：status=%v dirty=%v confirm=%v", st.Status(), st.HasUncommittedInput(), st.CanConfirm())
	}
	if gotPath, seqBack, ok := st.SubmitInput(); !ok || gotPath != "/home/u/a/b" {
		t.Fatalf("改回旧路径重新提交失败：path=%q ok=%v", gotPath, ok)
	} else {
		st.ApplyList(seqBack, ListResult{Path: "/home/u/a/b", Entries: []Entry{{Name: "ok"}}})
		if st.Status() != StatusReady || !st.CanConfirm() {
			t.Fatalf("重新加载旧路径后应恢复正常：status=%v confirm=%v", st.Status(), st.CanConfirm())
		}
	}

	// 过时的核对结果被忽略
	_, seq3, _ := st.BeginLoad("/home/u")
	st.ApplyList(seq3, ListResult{Path: "/home/u"})
	_, cseq1, _ := st.BeginCheck()
	_, _, _ = st.GoUp()
	if _, applied := st.ApplyCheck(cseq1, CheckResult{Path: "/home/u"}); applied {
		t.Fatal("导航后旧的核对结果应被忽略")
	}
}
