package chatpage

import (
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// todoList 是核心归并好的清单（conv.state 的 todos）：三项里做完一项、正在做一项。
const todoList = `"todos":[
 {"key":"todo-0","content":"读登录页的代码","active_form":"正在读登录页的代码","status":"completed"},
 {"key":"todo-1","content":"修表单校验","active_form":"正在修表单校验","status":"in_progress"},
 {"key":"todo-2","content":"跑测试","active_form":"正在跑测试","status":"pending"}]`

// todoItems 是清单那一轮的条目（预览里画在清单条上面）。
const todoItems = `[{"kind":"user","id":"u1","text":"把登录页修好"},
{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"TodoWrite","status":"success","input":{"todos":[
 {"content":"读登录页的代码","status":"completed","activeForm":"正在读登录页的代码"},
 {"content":"修表单校验","status":"in_progress","activeForm":"正在修表单校验"},
 {"content":"跑测试","status":"pending","activeForm":"正在跑测试"}]}}]}]`

// pushItems 推一份整份的条目。
func (f *chatFixture) pushItems(list string) {
	f.link().Push(uitest.ToolLooks(`{"type":"conv.items","conv":"w1","full":true,"items":` + list + `}`))
	f.tt.Frame()
}

// 清单条照 conv.state 的 todos 画，不看条目里的清单工具调用。
func TestTodoStripFollowsTheList(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(todoItems)
	f.notSee(t, "正在修表单校验") // 条目里有 TodoWrite，核心没给清单时不画
	f.push(`"busy":true,` + todoList)
	f.see(t, "2/3", "正在修表单校验")
	f.notSee(t, "跑测试")
	// 点开是整份清单
	f.click(t, "展开任务清单")
	f.see(t, "读登录页的代码", "跑测试", "正在修表单校验")
	f.click(t, "收起任务清单")
	f.notSee(t, "跑测试")
	// 收掉以后，同一份再推来也不出来；清单变了再出来
	f.click(t, "关闭任务清单")
	f.notSee(t, "正在修表单校验")
	f.push(todoList)
	f.notSee(t, "正在修表单校验")
	f.push(`"todos":[{"key":"todo-0","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"todo-1","content":"修表单校验","active_form":"修表单校验","status":"completed"},
		{"key":"todo-2","content":"跑测试","active_form":"跑测试","status":"pending"}]`)
	f.see(t, "2/3", "下一项：跑测试")
	// 全部做完：这一轮还在进行时显示「全部完成」，结束了就不显示
	f.push(`"todos":[{"key":"1","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"2","content":"修表单校验","active_form":"修表单校验","status":"completed"}]`)
	f.see(t, "2/2", "全部完成")
	f.push(`"busy":false`)
	f.notSee(t, "全部完成")
	// 空清单不画
	f.push(`"busy":true,"todos":[]`)
	f.notSee(t, "展开任务清单")
}

func init() {
	// 预览：回答中的任务清单条，点开的样子
	chatScenes["todo-strip"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		f.push(`"busy":true,` + todoList)
		f.pushItems(todoItems[:len(todoItems)-1] + `,{"kind":"answer","id":"a1","text":"先看了登录页的代码，表单校验漏掉了邮箱为空的情况，正在补上。"}]`)
		f.click(t, "展开任务清单")
		f.tt.Move(1, 1) // 指针挪开，保留未悬停常态
	}
	// 预览：鼠标悬停在展开的任务清单标题行上（检查悬停胶囊圆角、图标对齐与提示气泡间距）
	chatScenes["todo-strip-hover"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		f.push(`"busy":true,` + todoList)
		f.pushItems(todoItems[:len(todoItems)-1] + `,{"kind":"answer","id":"a1","text":"先看了登录页的代码，表单校验漏掉了邮箱为空的情况，正在补上。"}]`)
		f.click(t, "展开任务清单")
		head, ok := f.tt.Find("收起任务清单")
		if !ok {
			t.Fatal("缺少收起任务清单按钮")
		}
		f.tt.Move(head.X+head.W/2, head.Y+head.H/2)
	}
}

// 悬停标题行时，悬停胶囊与关闭按钮在面板内对称留白、与列表图标左对齐，且提示气泡不压在卡片上边框。
func TestTodoStripLayoutAndHover(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,` + todoList)
	f.click(t, "展开任务清单")

	head, ok := f.tt.Find("收起任务清单")
	if !ok {
		t.Fatal("缺少收起任务清单按钮")
	}
	closeBtn, ok := f.tt.Find("关闭任务清单")
	if !ok {
		t.Fatal("缺少关闭任务清单按钮")
	}
	doneMark, ok := f.tt.Find("已完成")
	if !ok {
		t.Fatal("缺少列表项状态标记")
	}

	// 标题按钮与关闭按钮等高（均为 FlatMD）且顶部齐平
	if math.Abs(float64(head.H-closeBtn.H)) > 1 || math.Abs(float64(head.Y-closeBtn.Y)) > 1 {
		t.Errorf("标题按钮 %v 与关闭按钮 %v 未等高齐平", head, closeBtn)
	}
	if math.Abs(float64(head.H-widget.FlatMD)) > 1 {
		t.Errorf("标题按钮高度 %.1f 应贴合 %.1f", head.H, widget.FlatMD)
	}
	// 头部进度环左缘（head.X + (stripContentX - stripEdgeX)）与下方列表项状态标记（16x16 槽居中 15x15 圆）中心对齐
	headRingCenter := head.X + (stripContentX - stripEdgeX) + 8
	rowMarkCenter := doneMark.X + doneMark.W/2
	if math.Abs(float64(headRingCenter-rowMarkCenter)) > 1 {
		t.Errorf("头部进度环中心 %.1f 与列表图标中心 %.1f 未对齐（head=%v mark=%v）", headRingCenter, rowMarkCenter, head, doneMark)
	}
	// 标题按钮与关闭按钮在面板左右两侧对称留白（相对聊天列表中心对称）
	if list, ok := f.tt.Find("对话内容"); ok {
		stripCenter := (head.X + closeBtn.X + closeBtn.W) / 2
		listCenter := list.X + list.W/2
		if math.Abs(float64(stripCenter-listCenter)) > 1 {
			t.Errorf("标题行未水平居中：中点 %.1f，内容区中点 %.1f（head=%v close=%v）", stripCenter, listCenter, head, closeBtn)
		}
	}
	// 悬停后提示气泡出现且底边严格高于面板上边框（head.Y - stripPadY）
	f.tt.Move(head.X+head.W/2, head.Y+head.H/2)
	f.tt.Advance(time.Second)
	tip, ok := f.tt.Find("已完成 1 项，共 3 项")
	if !ok {
		t.Fatalf("悬停标题行后未出现进度提示：%q", f.tt.Texts())
	}
	panelTop := head.Y - stripPadY
	if tip.Y+tip.H > panelTop-4 {
		t.Errorf("进度提示 %v 过近或压住卡片顶边 %.1f", tip, panelTop)
	}
}

// 清单条一行里的说法和「第几项/共几项」：正在做的那一项优先，没在做时是下一项，全部做完是「全部完成」。
func TestTodoSummaryAndPosition(t *testing.T) {
	todo := func(status string) sessionproto.Todo {
		return sessionproto.Todo{Content: status, ActiveForm: "正在 " + status, Status: status}
	}
	for _, c := range []struct {
		list              []sessionproto.Todo
		summary, position string
		ring              float32
	}{
		{[]sessionproto.Todo{todo("completed"), todo("in_progress"), todo("pending")}, "正在 in_progress", "2/3", float32(2) / 3},
		{[]sessionproto.Todo{todo("completed"), todo("pending")}, "下一项：pending", "1/2", 0.5},
		{[]sessionproto.Todo{todo("completed"), todo("completed")}, "全部完成", "2/2", 1},
	} {
		if s, p, r := todoSummary(c.list), todoPosition(c.list), todoRingFraction(c.list); s != c.summary || p != c.position || r != c.ring {
			t.Errorf("%+v：%q %q %v", c.list, s, p, r)
		}
	}
	if todosDone(nil) != 0 || todoAt(nil, sessionproto.TodoPending) != -1 || todoRingFraction(nil) != 0 {
		t.Error("空清单")
	}
}
