package chatpage

import (
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// slashCommands 是测试里核心报的几个命令（还没起进程时是它记着的那份）。
const slashCommands = `"commands":[{"name":"compact","description":"压缩上下文","argumentHint":"<说明>"},` +
	`{"name":"clear","description":"清空对话","argumentHint":""},{"name":"review","description":"审查改动","argumentHint":""}]`

func TestSlashCommandsFilterAndInsert(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(slashCommands + `,"process":true`)
	f.click(t, "消息")
	f.tt.Type("/")
	f.see(t, "/compact", "/clear", "/review", "压缩上下文", "<说明>")
	if got := f.link().Methods(); len(got) != 0 {
		t.Fatalf("已经接着进程，打 / 时不用另外请求：%v", got)
	}
	// 以 c 开头的排前面，名字里含 c 的跟在后面
	f.tt.Type("c")
	f.see(t, "/compact", "/clear")
	f.notSee(t, "/review")
	f.tt.Key(0, ui.KeyDown)
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.pane.draft != "/clear " {
		t.Fatalf("回车填进去的：%q", f.app.pane.draft)
	}
	if got := f.sent("conv.send"); got != nil {
		t.Fatalf("选命令的回车发出去了：%v", got)
	}
	f.notSee(t, "/compact") // 打了空格就收起
	// 有了空格以后回车照常发
	f.tt.Type("全部")
	f.tt.Key(0, ui.KeyEnter)
	if got := f.sent("conv.send"); len(got) != 1 || !strings.Contains(got[0], `"text":"/clear 全部"`) {
		t.Fatalf("发出：%v", got)
	}
	// 点一条也填进去；上键从第一条绕到最后一条；Esc 收起
	f.tt.Type("/re")
	f.click(t, "/review")
	if f.app.pane.draft != "/review " {
		t.Fatalf("点了填进去的：%q", f.app.pane.draft)
	}
	f.tt.Key(0, ui.KeyBackspace) // 去掉空格又列出来
	f.see(t, "/review")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, "/review")
}

// 句中空一格再打 / 也提示（同 Claude Code 终端界面），选了只换掉那个词；紧挨着别的字时不提示；光标挪回那个词又列出来。
func TestSlashCommandsMidText(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(slashCommands)
	f.click(t, "消息")
	f.tt.Type("帮我 /co")
	f.see(t, "/compact")
	f.notSee(t, "/review")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.pane.draft != "帮我 /compact " {
		t.Fatalf("回车填进去的：%q", f.app.pane.draft)
	}
	f.tt.Type("你好/c")
	f.notSee(t, "/clear")
	f.tt.Type(" 再 /re")
	f.see(t, "/review")
	// 光标挪到「/」前面收起，挪回「/r」后面按 r 列出来
	// （只按下、先不松开就看：松开键也会建一帧，盖住只挪了光标时没要下一帧的错）
	f.tt.Key(0, ui.KeyLeft)
	f.tt.Key(0, ui.KeyLeft)
	f.tt.KeyDown(ui.KeyLeft)
	f.notSee(t, "/review")
	f.tt.KeyUp(ui.KeyLeft)
	f.tt.Key(0, ui.KeyRight)
	f.tt.KeyDown(ui.KeyRight)
	f.see(t, "/review", "/clear")
	f.tt.KeyUp(ui.KeyRight)
	f.tt.Key(0, ui.KeyTab)
	f.tt.Frame()
	if want := "帮我 /compact 你好/c 再 /review "; f.app.pane.draft != want {
		t.Fatalf("Tab 填进去的：%q，要 %q", f.app.pane.draft, want)
	}
	f.tt.Type("x")
	f.tt.Frame()
	if want := "帮我 /compact 你好/c 再 /review x"; f.app.pane.draft != want {
		t.Fatalf("光标不在命令后面：%q", f.app.pane.draft)
	}
}

// 列表比输入框先建、按键时的字可能比草稿新：光标按上一帧的加上多打、删掉的字数算。
func TestSlashCaretFollowsTyping(t *testing.T) {
	m := slashMenu{caret: 3, caretText: "ab/"}
	if got := m.caretIn("ab/co"); got != 5 {
		t.Fatalf("多打两个字：%d", got)
	}
	if got := m.caretIn("ab"); got != 2 {
		t.Fatalf("删一个字：%d", got)
	}
	if got := (&slashMenu{caret: -1}).caretIn("x"); got != -1 {
		t.Fatalf("选中一段时不提示：%d", got)
	}
}

// 还没接着 Claude Code 进程时开始打 /，让核心先起好进程（conv.prepare）：一个词只问一次，起好后列的是 Claude Code 报的命令，
// 模型菜单换成它报的模型；已经接着进程时不再问。
func TestSlashPreparesTheProcess(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":false,"commands":null,"models":null`)
	f.click(t, "模型：默认")
	f.see(t, "Opus", "Sonnet", "Haiku") // 还没报清单时的后备
	f.clickMenuItem(t, "Fable")
	if got := f.link().Took(); len(got) != 1 || got[0].Method != "conv.model" || got[0].JSON() != `{"conv":"w1","value":"fable"}` {
		t.Fatalf("新对话选 Fable：%+v", got)
	}
	f.click(t, "消息")
	f.tt.Type("看一下")
	if got := f.link().Methods(); len(got) != 0 {
		t.Fatalf("没打 / 就问了：%v", got)
	}
	f.tt.Type(" /")
	f.tt.Type("re")
	if got := f.link().Methods(); len(got) != 1 || got[0] != "conv.prepare" {
		t.Fatalf("打 / 时：%v", got)
	}
	// 起好了：命令和模型随 conv.state 推来
	f.push(`"process":true,` + slashCommands + `,"models":[{"value":"default","displayName":"默认"},` +
		`{"value":"claude-opus-5-5","displayName":"Opus 5.5"},{"value":"claude-sonnet-5","displayName":"Sonnet 5"}]`)
	f.see(t, "/review", "审查改动")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Type(" /c")
	if got := f.link().Methods(); len(got) != 0 {
		t.Fatalf("已经接着进程又问了：%v", got)
	}
	f.click(t, "模型：默认")
	f.see(t, "Opus 5.5", "Sonnet 5")
	f.notSee(t, "Fable", "Haiku")
	f.tt.CloseMenu()
	// 进程结束了（/exit、主机上闲置超时）：光标停在「/c」后面时不自己问（不然放着的草稿会让进程一直起着），下一个 / 才问
	f.click(t, "消息")
	f.tt.Key(0, ui.KeyEnd)
	f.push(`"process":false`)
	f.tt.Advance(time.Second)
	if got := f.link().Methods(); len(got) != 0 {
		t.Fatalf("没打字就问了：%v", got)
	}
	f.tt.Type(" ")
	f.tt.Type("/")
	if got := f.link().Methods(); len(got) != 1 || got[0] != "conv.prepare" {
		t.Fatalf("进程结束后再打 /：%v", got)
	}
}

func TestSlashSettingsSuggestions(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	_, got := f.app.suggestions(p, "/", 1)
	if len(got) != 2 || got[0].Name != "config" || got[1].Name != "permissions" {
		t.Fatalf("核心没报命令时的补全：%+v", got)
	}
	f.push(`"commands":[{"name":"config","description":"native config"},{"name":"permissions","description":"native permissions"}]`)
	_, got = f.app.suggestions(p, "/", 1)
	if len(got) != 2 || got[0].Name != "config" || got[0].Description != locales.ClaudecfgConfigTitle(Harness(f.hub, "", "").Names.Title) ||
		got[1].Name != "permissions" || got[1].Description != locales.ClaudecfgPermissions() {
		t.Fatalf("同名时应只列本地补全：%+v", got)
	}
}

func TestSlashSettingsOpenForCurrentChat(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		permissions bool
	}{
		{name: "config", input: "/config"},
		{name: "permissions", input: "  /permissions  ", permissions: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.withHosts(t, "other") // 侧栏所选的不是对话所在的那台
			f.click(t, "修登录页")
			f.push(`"cwd":"/home/box/this-chat"`)
			p := f.app.pane
			file := &comp.QueuedFile{ID: 1, Name: "note.txt", Entry: "/home/box/note.txt"}
			p.att.Files = []*comp.QueuedFile{file}
			f.tt.Frame()
			f.link().Took()
			f.click(t, "消息")
			f.tt.Type(tc.input)
			if tc.permissions {
				f.click(t, locales.ComposerSend())
			} else {
				f.tt.Key(0, ui.KeyEnter)
			}
			// 设备页那一半（直达权限页、按对话的工作目录读、返回时设备首页只读一次）在 ui 包的 TestChatOpensDeviceSettings
			want := settingsOpened{id: f.id, tool: sessionproto.HarnessClaude, permissions: tc.permissions, cwd: "/home/box/this-chat"}
			if len(f.shell.settings) != 1 || f.shell.settings[0] != want {
				t.Fatalf("应打开当前对话设备的设置，实际为 %+v", f.shell.settings)
			}
			if got := f.sent("conv.send"); got != nil {
				t.Fatalf("裸命令不应发给 Claude Code：%v", got)
			}
			if f.app.pane != p || p.draft != "" || len(p.att.Files) != 1 || p.att.Files[0] != file {
				t.Fatal("只应清除命令文字，保留对话与附件")
			}
		})
	}
}

func TestSlashSettingsPreserveNormalSendAndEdit(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	for _, text := range []string{"/config theme=dark", "/permissions extra", "看看 /config 怎么用"} {
		if !f.app.sendWith(text, nil) || len(f.shell.settings) != 0 {
			t.Fatalf("没有按原路径发送 %q", text)
		}
		if got := f.sent("conv.send"); len(got) != 1 || !strings.Contains(got[0], `"text":"`+text+`"`) {
			t.Fatalf("发送请求：%v", got)
		}
	}
	f.app.pane.acts.editing = &edit{user: items.Item{ID: "u1"}}
	if !f.app.sendWith("/permissions", nil) || len(f.shell.settings) != 0 {
		t.Fatal("编辑旧消息时不应打开设置")
	}
	if got := f.sent("conv.rewrite"); len(got) != 1 || !strings.Contains(got[0], `"text":"/permissions"`) {
		t.Fatalf("编辑请求：%v", got)
	}
}

func TestCodexDollarSkillSuggestionsAndShellVarPassthrough(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","process":true,"commands":[` +
		`{"name":"compact","description":"压缩上下文"},` +
		`{"name":"grill-me","description":"深度访谈","kind":"skill"},` +
		`{"name":"simplify","description":"精简代码","kind":"skill"}]`)
	f.click(t, "消息")

	// Codex 下打 / 同时列内置命令与技能
	f.tt.Type("/")
	f.see(t, "/compact", "/grill-me", "/simplify")
	f.tt.Key(0, ui.KeyBackspace)

	// 打 $ 只列技能且显示 $ 前缀，不列内置 /compact 与本地 /config
	f.tt.Type("$")
	f.see(t, "$grill-me", "$simplify")
	f.notSee(t, "$compact", "/compact", "$config", "/config")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.app.pane.draft != "$grill-me " {
		t.Fatalf("$ 补全结果 = %q，要 \"$grill-me \"", f.app.pane.draft)
	}

	// 输入不匹配技能的 shell 变量 $HOME 时，不拦截回车，直接发送
	f.tt.Type("$HOME")
	f.notSee(t, "$grill-me")
	f.tt.Key(0, ui.KeyEnter)
	if got := f.sent("conv.send"); len(got) != 1 || !strings.Contains(got[0], `"text":"$grill-me $HOME"`) {
		t.Fatalf("$HOME 应直接发出：%+v", got)
	}
}
