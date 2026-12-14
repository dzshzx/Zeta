package chatpage

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 只延迟发送结果到达窗口的时机，其他请求照常同步完成。
func pendingSend(t *testing.T, rewrite, fail bool) (*chatFixture, func()) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	hubfix.ServeChats(d, nil)
	sync := func(fn func()) { fn() }
	hold := false
	var pending []func()
	var f *chatFixture
	post := func(fn func()) {
		if f == nil {
			fn()
			return
		}
		tester.Post(f.tt, fn)
	}
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, sync, func(fn func()) {
		if hold {
			pending = append(pending, fn)
			return
		}
		post(fn)
	})
	f = &chatFixture{fixture: newWindow(t, h, sync, post, 860)}
	f.devices = d
	f.app.now = func() time.Time { return now }
	h.Start()
	f.id = f.withHosts(t, "box")[0].ID
	d.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s1", Title: "修登录页", Updated: at(14)}}})
	tester.Refresh(f.tt)
	f.click(t, "修登录页")
	f.push(`"session":"s1","can_rewind":true`)
	method := "conv.send"
	if rewrite {
		method = "conv.rewrite"
		f.click(t, locales.ComposerMessage())
		f.tt.Type("原来的草稿")
		if err := f.tt.RightClick("看看有什么文件"); err != nil {
			t.Fatal(err)
		}
		if err := f.tt.ChooseMenuItem("编辑"); err != nil {
			t.Fatal(err)
		}
		tester.Refresh(f.tt)
	}
	d.Handle(method, func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		hold = true
		if fail {
			return nil, errors.New("测试网络中断")
		}
		return nil, nil
	})
	p := f.app.pane
	p.draft = "正在提交"
	p.att.EntryFile("@README.md", "")
	tester.Refresh(f.tt)
	f.click(t, "发送")
	hold = false
	if len(pending) == 0 || p.draft != "" {
		t.Fatalf("没有发起请求 %s，草稿 %q", method, p.draft)
	}
	return f, func() {
		for _, fn := range pending {
			post(fn)
		}
		tester.Refresh(f.tt)
	}
}

func TestSendFailureAfterSwitch(t *testing.T) {
	for _, rewrite := range []bool{false, true} {
		name := "发送"
		want := "正在提交"
		if rewrite {
			name = "改写"
			want += "\n原来的草稿"
		}
		t.Run(name, func(t *testing.T) {
			f, deliver := pendingSend(t, rewrite, true)
			f.newChat(t)
			f.tt.Type("另一页")
			deliver()
			if f.app.pane.draft != "另一页" || len(f.app.pane.att.Files) != 0 {
				t.Fatal("失败的消息混入了别的对话")
			}
			f.click(t, "修登录页")
			p := f.app.pane
			if p.draft != want || len(p.att.Files) != 1 || p.failed == nil {
				t.Fatalf("切回后草稿 %q，文件 %d，失败提示 %v", p.draft, len(p.att.Files), p.failed)
			}
			f.app.SaveDrafts()
			if got, ok := f.app.draftBook().Record("s1"); !ok || got.Text != want || len(got.Files) != 1 {
				t.Fatalf("草稿未保留到草稿簿 %q", got.Text)
			}
		})
	}
}

func TestSendFailureAfterReopening(t *testing.T) {
	f, deliver := pendingSend(t, false, true)
	f.newChat(t)
	f.click(t, "修登录页")
	f.tt.Key(ui.Alt, ui.KeyL)
	f.tt.Type("接着写的")
	deliver()
	if got := f.app.pane.draft; got != "正在提交\n接着写的" {
		t.Fatalf("失败覆盖了新草稿 %q", got)
	}
}

func TestSendFailureAfterDeletion(t *testing.T) {
	f, deliver := pendingSend(t, false, true)
	f.newChat(t)
	if wait := f.app.ForgetDrafts([]string{"s1"}); wait != nil {
		wait()
	}
	deliver()
	if _, ok := f.app.draftBook().Record("s1"); ok {
		t.Fatal("已删除的草稿复活")
	}
}

func TestSendSuccessfulRewriteAfterSwitch(t *testing.T) {
	f, deliver := pendingSend(t, true, false)
	f.newChat(t)
	deliver()
	f.click(t, "修登录页")
	if p := f.app.pane; p.draft != "原来的草稿" || p.failed != nil || len(p.att.Files) != 0 {
		t.Fatalf("改写已成功，草稿 %q，错误 %v", p.draft, p.failed)
	}
}

func TestRewriteKeepsNextDraftWhenLeaving(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "成功"
		if fail {
			name = "失败"
		}
		t.Run(name, func(t *testing.T) {
			f, deliver := pendingSend(t, true, fail)
			f.tt.Key(ui.Alt, ui.KeyL)
			f.tt.Type("下一条")
			f.app.pane.att.EntryFile("@NEXT.md", "")
			f.app.SaveDrafts()
			want := "原来的草稿\n下一条"
			if rec, ok := f.app.draftBook().Record("s1"); !ok || rec.Text != want || len(rec.Files) != 1 || rec.Files[0].Entry != "@NEXT.md" {
				t.Errorf("窗口保存的草稿 %q，附件 %v", rec.Text, rec.Files)
			}
			f.newChat(t)
			deliver()
			f.click(t, "修登录页")
			p := f.app.pane
			files := p.att.Entries()
			if fail {
				want = "正在提交\n" + want
			}
			if p.draft != want || !slices.Contains(files, "@NEXT.md") || slices.Contains(files, "@README.md") != fail || (p.failed != nil) != fail {
				t.Fatalf("切回会话后草稿 %q，附件 %v，错误 %v", p.draft, files, p.failed)
			}
		})
	}
}

func TestRewriteFailureKeepsNextDraftSeparate(t *testing.T) {
	for _, action := range []string{"取消", "重试", "切走"} {
		t.Run(action, func(t *testing.T) {
			f, deliver := pendingSend(t, true, true)
			f.link().Took()
			f.tt.Key(ui.Alt, ui.KeyL)
			f.tt.Type("下一条")
			p := f.app.pane
			p.att.EntryFile("@NEXT.md", "")
			deliver()
			if p.draft != "正在提交" || !slices.Equal(p.att.Entries(), []string{"@README.md"}) || p.failed == nil {
				t.Fatalf("改写失败后草稿 %q，附件 %v，错误 %v", p.draft, p.att.Entries(), p.failed)
			}
			want := "原来的草稿\n下一条"
			f.app.SaveDrafts()
			if rec, ok := f.app.draftBook().Record("s1"); !ok || rec.Text != want || len(rec.Files) != 1 || rec.Files[0].Entry != "@NEXT.md" {
				t.Errorf("失败后保存的草稿 %q，附件 %v", rec.Text, rec.Files)
			}
			switch action {
			case "取消":
				f.click(t, "取消编辑")
			case "重试":
				f.devices.Reply("conv.rewrite", "{}")
				f.click(t, "发送")
				calls := f.sent("conv.rewrite")
				if len(calls) != 1 || !strings.Contains(calls[0], "正在提交") || !strings.Contains(calls[0], "@README.md") || strings.Contains(calls[0], "下一条") || strings.Contains(calls[0], "@NEXT.md") {
					t.Fatalf("重试带错了内容：%v", calls)
				}
				want = "下一条"
			case "切走":
				f.newChat(t)
				f.click(t, "修登录页")
			}
			p = f.app.pane
			if p.draft != want || !slices.Equal(p.att.Entries(), []string{"@NEXT.md"}) || p.acts.editing != nil {
				t.Fatalf("%s后草稿 %q，附件 %v，仍在编辑 %t", action, p.draft, p.att.Entries(), p.acts.editing != nil)
			}
		})
	}
}

func TestRewriteKeepsFoldedNextDraft(t *testing.T) {
	for _, tc := range []struct {
		name         string
		fail, reopen bool
	}{
		{"成功", false, false},
		{"失败", true, false},
		{"切回后失败", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, deliver := pendingSend(t, true, tc.fail)
			f.tt.Key(ui.Alt, ui.KeyL)
			raw := strings.Repeat("日志\n", 2000)
			f.tt.SetClipboard(raw)
			f.tt.Key(ui.Cmd, ui.KeyV)
			if f.app.pane.input.doc.Text().Len() != 1 {
				t.Fatal("长日志未折叠")
			}
			f.tt.Key(0, ui.KeyLeft)
			f.newChat(t)
			if tc.reopen {
				f.click(t, "修登录页")
				deliver()
			} else {
				deliver()
				f.click(t, "修登录页")
			}
			p := f.app.pane
			prefix := "原来的草稿\n"
			if tc.fail {
				prefix = "正在提交\n" + prefix
			}
			anchor, caret := p.input.doc.Selection()
			if p.draft != prefix+raw || p.input.visible != prefix+"\uFFFC" || anchor != len([]rune(prefix)) || caret != anchor {
				t.Fatalf("切回会话后正文 %d 字节，显示 %d 字节，选区 %d..%d", len(p.draft), len(p.input.visible), anchor, caret)
			}
		})
	}
}
