package chatpage

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

// TestRedesignPreviews 在设了 ZETA_PREVIEW_DIR 时渲染会话详情轨与流尾状态新布局的两张浅色中文整窗预览 PNG；
// 在 -short 且未设目录时由 uitest.PreviewDir 自动跳过，全量检查下快速完成布局断言：
//   - desktop-redesign-rail-open.png（右侧会话详情轨展开）
//   - desktop-redesign-rail-collapsed.png（右侧轨收起，顶栏右上角显示紧凑徽标，底部零堆叠）
func TestRedesignPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	look := uitest.Look{Lang: "zh-Hans", Dark: false}

	save := func(t *testing.T, f *chatFixture, filename string) {
		t.Helper()
		look.Speak(t, f.tt)
		f.tt.SetSize(uitest.PreviewWidth, 800)
		f.tt.SetTitleBar(uitest.WindowTitleBar)
		f.tt.SetDark(look.Dark)
		uitest.SettlePreview(f.tt, dir, 2*time.Second)
		f.tt.Frame()
		uitest.SavePreview(t, dir, filename, func() image.Image {
			return uitest.WithCaptionButtons(f.tt.Image(), look.Dark)
		})
	}

	setup := func(t *testing.T) *chatFixture {
		t.Helper()
		i18n.SetLocaleFunc(nil)
		f := newChatFixture(t)
		f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
			{ID: "s2", Title: "排查 SSH 隧道超时", Cwd: "/home/box/Zeta", Updated: at(12)},
		}})
		f.newChat(t)
		started18m := ms(now.Add(-18 * time.Minute))
		itemsJSON := `[` +
			`{"kind":"user","id":"u1","text":"请排查 Go Hub 与 SSH Transport 的并发重连竞争问题，并把复现与修复拆成多代理协同推进。"},` +
			`{"kind":"work","id":"w1","steps":[` +
			`{"kind":"thinking","id":"th1","text":"先检索 hub/ 与 client/sshlink/ 中会话恢复和断线重连的关键路径。","seconds":4},` +
			`{"kind":"tool","id":"s1","name":"Grep","icon":"search","title":"检索 Reconnect 与 KeepAlive 调用点","status":"success"},` +
			`{"kind":"tool","id":"s2","name":"Read","icon":"file","title":"读取 hub/chat/conv.go","status":"success"}` +
			`]},` +
			`{"kind":"answer","id":"a1","text":"已完成初步定位并拆分任务：\n\n- **对抗验证子代理** 正在构造并发重连与半开连接压力用例\n- **主会话** 同步整理待办清单，逐条复跑核验发现的问题","streaming":false},` +
			`{"kind":"user","id":"u2","text":"先按清单推进第 3 项，盯住子代理进展。"},` +
			`{"kind":"work","id":"w2","steps":[` +
			`{"kind":"tool","id":"s3","name":"TodoWrite","icon":"todo","title":"更新任务进度（3/4）","status":"success"},` +
			`{"kind":"tool","id":"s4","name":"Agent","icon":"agent","title":"派遣 Go Hub & SSH Transport Adversary","status":"success"}` +
			`]},` +
			`{"kind":"answer","id":"a2","text":"已将第 3 项切为进行中，当前由对抗验证子代理执行端到端消息回放与传输校验。","streaming":false}` +
			`]`
		f.pushItems(itemsJSON)
		stateJSON := fmt.Sprintf(
			`"session":"s-redesign","cwd":"/home/box/Zeta","title":"重构 Hub 重连状态机与预览布局","reported_model":"claude-opus-4-6",`+
				`"process":true,"busy":true,"key":"k-redesign",`+
				`"usage":{"context_tokens":68400,"context_window":200000,"model":"claude-opus-4-6","fraction":0.342,"level":"normal","total":{"input":18200,"output":4300},"turns":[{"tokens":{"input":9000,"output":2100},"cost_usd":0.18,"duration_ms":12000},{"tokens":{"input":9200,"output":2200},"cost_usd":0.24,"duration_ms":15000}]},`+
				`"todos":[`+
				`{"key":"t1","content":"梳理桌面端状态栏与堆叠组件现状","active_form":"梳理桌面端状态栏与堆叠组件现状","status":"completed"},`+
				`{"key":"t2","content":"收口底部输入区并移除非输入态堆叠","active_form":"收口底部输入区并移除非输入态堆叠","status":"completed"},`+
				`{"key":"t3","content":"主会话逐条复跑核验发现","active_form":"主会话逐条复跑核验发现","status":"in_progress"},`+
				`{"key":"t4","content":"完成三栏布局回归测试与整窗预览验收","active_form":"完成三栏布局回归测试与整窗预览验收","status":"pending"}`+
				`],`+
				`"tasks":[`+
				`{"id":"ag-hub-adv","type":"local_agent","kind":"agent","description":"Go Hub & SSH Transport Adversary","agent_type":"DeepCoder","tool_use_id":"ag-hub-adv","started_at":%s,"state":"running","running":true,"readable":false}`+
				`],`+
				`"agent_tree":{"totalNodes":3,"activeCount":1,"activeLabel":"Go Hub & SSH Transport Adversary","activeAction":"send_message","roots":[{"id":"ag-hub-adv","typeName":"DeepCoder","role":"Go Hub & SSH Transport Adversary","label":"Go Hub & SSH Transport Adversary","status":"running"}]}`,
			started18m,
		)
		f.push(stateJSON)
		return f
	}

	t.Run("rail-open", func(t *testing.T) {
		f := setup(t)
		f.see(t,
			"1 代理 · 3/4", "收起会话详情",
			"任务进度", "后台运行", "上下文与工作区",
			"Go Hub & SSH Transport Adversary", "主会话逐条复跑核验发现", "查看多代理执行树",
			"正在等待子代理 · Go Hub & SSH Transport Adversary · send_message", "18 分", "查看",
		)
		save(t, f, "desktop-redesign-rail-open.png")
	})

	t.Run("rail-collapsed", func(t *testing.T) {
		f := setup(t)
		f.click(t, "收起会话详情")
		f.see(t, "1 代理 · 3/4", "展开会话详情", "正在等待子代理 · Go Hub & SSH Transport Adversary · send_message")
		f.notSee(t, "任务进度", "上下文与工作区", "查看多代理执行树")
		save(t, f, "desktop-redesign-rail-collapsed.png")
	})
}
