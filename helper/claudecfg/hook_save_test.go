package claudecfg

import (
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

func wantHookErr(t *testing.T, what string, err error, key string) {
	t.Helper()
	var said *locales.Error
	if !errors.As(err, &said) || said.Msg.Key != key {
		t.Fatalf("%s = %v，应为 %s", what, err, key)
	}
}

func hookNamed(t *testing.T, v AgyHooksView, name string) AgyHookEntry {
	t.Helper()
	for _, h := range v.Hooks {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("没有钩子 %s：%+v", name, v.Hooks)
	return AgyHookEntry{}
}

func hookDraftOf(h AgyHookEntry) AgyHookDraft {
	return AgyHookDraft{
		OriginalName: h.Name, OriginalRev: h.Rev, Name: h.Name, Scope: h.Scope, Enabled: h.Enabled,
		Event: h.Event, Matcher: h.Matcher, Command: h.Command, Timeout: h.Timeout,
	}
}

const multiMatcherHooks = `{"hooks":{"PreToolUse":[
  {"matcher":"Bash","note":"keep","hooks":[
    {"type":"prompt","prompt":"check it"},
    {"type":"command","command":"first","timeout":5,"async":true},
    {"type":"command","command":"second"}]},
  {"matcher":"Edit","hooks":[{"type":"command","command":"other"}]}]}}`

// Claude Code 与 Codex：一个条目下有几条命令时，编辑只改显示的那条，别的命令、类型和字段都留着；换事件时整条挪过去。
func TestMatcherHookSaveKeepsOtherCommands(t *testing.T) {
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			home := t.TempDir()
			s := New(home).ForHarness(harness)
			v, err := s.ReadHooks("")
			if err != nil {
				t.Fatal(err)
			}
			path := v.UserPath
			write(t, path, multiMatcherHooks)
			if v, err = s.ReadHooks(""); err != nil {
				t.Fatal(err)
			}
			h := hookNamed(t, v, "PreToolUse#1")
			if h.Command != "first" || h.Timeout != 5 || h.CommandCount != 3 {
				t.Fatalf("读到 %+v", h)
			}

			d := hookDraftOf(h)
			d.Command, d.Matcher, d.Timeout = "first-new", "Write", 0
			if v, err = s.SaveHook("", d); err != nil {
				t.Fatal(err)
			}
			raw := strings.Join(strings.Fields(read(t, path)), "")
			want := `{"matcher":"Write","note":"keep","hooks":[{"type":"prompt","prompt":"checkit"},{"type":"command","command":"first-new","async":true},{"type":"command","command":"second"}]}`
			if !strings.Contains(raw, want) || !strings.Contains(raw, `"command":"other"`) {
				t.Fatalf("写成 %s", raw)
			}

			d = hookDraftOf(hookNamed(t, v, "PreToolUse#1"))
			d.Event = "PostToolUse"
			if v, err = s.SaveHook("", d); err != nil {
				t.Fatal(err)
			}
			if moved := hookNamed(t, v, "PostToolUse#1"); moved.CommandCount != 3 || moved.Command != "first-new" {
				t.Fatalf("换事件后 %+v", moved)
			}
			if left := hookNamed(t, v, "PreToolUse#1"); left.Command != "other" || len(v.Hooks) != 2 {
				t.Fatalf("原事件剩下 %+v", v.Hooks)
			}
		})
	}
}

// 条目按位置认：打开页面之后别处删了前一条，保存和删除照内容找到原来那条；内容也变了就报错，不动占了位置的别的条目。
func TestMatcherHookEditFollowsContentNotPosition(t *testing.T) {
	home := t.TempDir()
	s := New(home)
	write(t, settingsPath(home), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"a"}]},{"hooks":[{"type":"command","command":"b"}]},{"hooks":[{"type":"command","command":"c"}]}]}}`)
	v, err := s.ReadHooks("")
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := hookNamed(t, v, "Stop#1"), hookNamed(t, v, "Stop#2"), hookNamed(t, v, "Stop#3")
	if _, err := s.DeleteHook("", "user", a.Name, a.Rev); err != nil {
		t.Fatal(err)
	}
	d := hookDraftOf(b)
	d.Command = "b-new"
	if _, err := s.SaveHook("", d); err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveHook("", d) // 按旧内容再存一次
	wantHookErr(t, "内容已变的保存", err, "cfgHookChanged")
	_, err = s.DeleteHook("", "user", b.Name, b.Rev)
	wantHookErr(t, "内容已变的删除", err, "cfgHookChanged")
	if v, err = s.DeleteHook("", "user", c.Name, c.Rev); err != nil {
		t.Fatal(err)
	}
	if len(v.Hooks) != 1 || v.Hooks[0].Command != "b-new" {
		t.Fatalf("剩下 %+v", v.Hooks)
	}
	_, err = s.SaveHook("", AgyHookDraft{OriginalName: "Stop#9", Scope: "user", Event: "Stop", Command: "x"})
	wantHookErr(t, "对不上任何一条的保存", err, "cfgHookChanged")
}

// Antigravity 的钩子有名字：新建和改名撞上已有的报错，两条都不动；编辑期间被改过或删掉的也报错。
func TestAgyHookSaveRejectsNameCollisionAndStaleEdit(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	const before = `{"a":{"Stop":[{"type":"command","command":"a1"},{"type":"command","command":"a2"}]},"b":{"Stop":[{"type":"command","command":"b1"}]}}`
	path := agyUserHooksPath(home)
	write(t, path, before)
	v, err := s.ReadHooks("")
	if err != nil {
		t.Fatal(err)
	}
	a, b := hookNamed(t, v, "a"), hookNamed(t, v, "b")

	d := hookDraftOf(a)
	d.Name = "b"
	_, err = s.SaveHook("", d)
	wantHookErr(t, "改名撞上已有的", err, "cfgHookNameTaken")
	_, err = s.SaveHook("", AgyHookDraft{Name: "a", Scope: "user", Event: "Stop", Command: "x"})
	wantHookErr(t, "新建同名的", err, "cfgHookNameTaken")
	if got := read(t, path); got != before {
		t.Fatalf("报错时改了文件：%s", got)
	}

	if _, err := s.SetHookEnabled("", "user", "a", false); err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveHook("", hookDraftOf(a))
	wantHookErr(t, "编辑期间被改过的", err, "cfgHookChanged")
	_, err = s.DeleteHook("", "user", a.Name, a.Rev)
	wantHookErr(t, "删除被改过的", err, "cfgHookChanged")
	_, err = s.SaveHook("", AgyHookDraft{OriginalName: "gone", Name: "gone", Scope: "user", Event: "Stop", Command: "x"})
	wantHookErr(t, "编辑已删掉的", err, "cfgHookNotFound")

	d = hookDraftOf(b) // 只有一条命令的换事件是挪过去，不留旧的
	d.Name, d.Event, d.Matcher = "c", "PreToolUse", "run_command"
	if v, err = s.SaveHook("", d); err != nil {
		t.Fatal(err)
	}
	if c := hookNamed(t, v, "c"); len(c.Events) != 1 || c.Event != "PreToolUse" || c.CommandCount != 1 || c.Command != "b1" {
		t.Fatalf("换事件后 %+v", c)
	}
	if hookNamed(t, v, "a").CommandCount != 2 {
		t.Fatalf("另一条丢了命令：%+v", v.Hooks)
	}
}

func hookRevOf(v AgyHooksView, name string) string {
	for _, h := range v.Hooks {
		if h.Name == name {
			return h.Rev
		}
	}
	return ""
}

func listedHookRev(t *testing.T, s *Store, cwd, name string) string {
	t.Helper()
	v, err := s.ReadHooks(cwd)
	if err != nil {
		t.Fatal(err)
	}
	return hookRevOf(v, name)
}
