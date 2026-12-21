package chatpage

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

var cleanupRun = `{"id":"wf1","type":"local_workflow","kind":"agent","description":"按清单清理四个仓并审查返修","tool_use_id":"toolu_wf1",
 "started_at":` + ms(now.Add(-226*time.Second)) + `,"state":"running","running":true,"workflow":{"name":"history-cleanup-followups","tokens":715000,"phases":[
 {"title":"修改","total":4,"done":4},{"title":"审查","total":6,"done":2,"failed":1,"running":2,"queued":["审查:保留期安全"]},{"title":"返修","total":0}]}}`

var cleanupEnded = `"process":true,"tasks":[],"agent_tree":{"roots":[],"totalNodes":0,"workflows":[{"id":"wf1","toolUseId":"toolu_wf1",
 "title":"按清单清理四个仓并审查返修","status":"completed","startedAt":` + ms(now.Add(-320*time.Second)) + `,"endedAt":` + ms(now) + `,
 "workflow":{"name":"history-cleanup-followups","phases":[{"title":"修改","total":4,"done":4},{"title":"审查","total":6,"done":5,"failed":1}]}}]}`

func cleanupNode(id, phase, label, status, rest string, seconds int) string {
	from := now.Add(-200 * time.Second)
	return `{"id":"` + id + `","parentId":"wf1","depth":2,"phase":"` + phase + `","label":"` + label + `","model":"claude-haiku-5-5","status":"` + status + `",` + rest +
		`,"startedAt":` + ms(from) + `,"updatedAt":` + ms(from.Add(time.Duration(seconds)*time.Second)) + `}`
}

var cleanupAgents = `{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":0,"nodes":[` + strings.Join([]string{
	`{"id":"wf1","parentId":"s1","depth":1,"typeName":"workflow","status":"waiting"}`,
	cleanupNode("m1", "修改", "修改:文档仓", "completed", `"tokens":52000,"summary":"删掉 12 处过时说明"`, 92),
	cleanupNode("m2", "修改", "修改:人员库", "completed", `"tokens":88000,"summary":"迁移脚本已加回滚说明"`, 115),
	cleanupNode("m3", "修改", "修改:脚本仓", "completed", `"tokens":61000,"summary":"清理 3 个无人使用的脚本"`, 71),
	cleanupNode("m4", "修改", "修改:手册", "completed", `"tokens":44000,"summary":"章节编号已重排"`, 64),
	cleanupNode("r1", "审查", "审查:手册", "completed", `"tokens":98000,"summary":"没有发现要返修的问题"`, 90),
	cleanupNode("r2", "审查", "审查:文档配置一致", "failed", `"tokens":41000,"failure":{"kind":"error","text":"接口返回 400：请求内容过长"}`, 38),
	cleanupNode("r3", "审查", "审查:人员库迁移代码", "running", `"tokens":126000,"activity":"运行 go test ./roster/... -race"`, 112),
	cleanupNode("r4", "审查", "审查:代码与机制", "running", `"tokens":83000,"activity":"读取 internal/storage/migrate.go"`, 67),
	cleanupNode("r5", "审查", "审查:指纹与名册契约", "completed", `"tokens":62000,"summary":"一处注释过时，其余通过"`, 58),
}, ",") + `]}`

const cleanupChat = `[{"kind":"user","id":"u1","text":"按清单把四个仓清一遍，改完要审查"},
 {"kind":"work","id":"k1","steps":[{"kind":"tool","id":"toolu_wf1","name":"Workflow","status":"success","input":{"name":"history-cleanup-followups"}}]},
 {"kind":"answer","id":"a1","text":"已经开始，跑完我会告诉你结果。"},
 {"kind":"user","id":"u2","text":"发版脚本里的版本号是在哪改的？"},{"kind":"answer","id":"a2","text":"在 build.gradle.kts 里，发版流程会自动递增，不用手动改。"},
 {"kind":"user","id":"u3","text":"那顺便把旧的说明删掉"},{"kind":"answer","id":"a3","text":"已删掉，文档里另外两处引用也一起改了。"}]`

func powerMembers(board bool) string {
	var out []string
	for _, m := range [][5]string{
		{"coordinator", "coordinator", "", "waiting", ""},
		{"bg-power", "build", "后台耗电治理作者", "waiting", ""},
		{"hub-delta", "build", "Go 中枢与流式协议减负作者", "working", "正在运行 go test ./helper/conv"},
		{"ui-clock-focus", "build", "前台轻量化渲染作者", "waiting", ""},
		{"ui-blur-freeze", "build", "毛玻璃静止冻结作者", "waiting", ""},
		{"verifier", "review", "验证、代码审查与真机性能基准员", "working", "正在读取 ui/chat/ChatGlass.kt"},
		{"monitor", "monitor", "", "waiting", ""},
	} {
		role := "worker"
		if m[1] == "coordinator" || m[1] == "monitor" {
			role = m[1]
		}
		s := `{"name":"` + m[0] + `","role":"` + role + `","kind":"` + m[1] + `","identity":"` + m[2] + `","status":"` + m[3] + `","conversationId":"conv_` + m[0] + `"`
		if board && m[4] != "" {
			s += `,"activity":"` + m[4] + `"`
		}
		out = append(out, s+"}")
	}
	return strings.Join(out, ",")
}

var powerState = `"process":true,"swarm":{"title":"前后台耗电治理与渲染优化","workingCount":2,"members":[` + powerMembers(false) + `]},
 "agent_tree":{"totalNodes":0,"roots":[
 {"id":"conv_hub-delta","status":"running","swarm":true,"activity":"正在运行 go test ./helper/conv"},
 {"id":"conv_verifier","status":"running","swarm":true,"activity":"正在读取 ui/chat/ChatGlass.kt"}]}`

var powerBoard = `{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"前后台耗电治理与渲染优化","backend":"local",
 "head":21,"boardEpoch":1,"workingCount":2,"omitted":14,"total":21,"lastPostTime":"10:20",
 "plan":{"goal":{"title":"耗电治理","line":"降后台唤醒与协议放大，保玻璃观感压渲染功耗并真机实测"},
 "tasks":{"bg-power":"收窄唤醒锁、常亮、WebView 与账号空转","hub-delta":"消除中枢 7.5 倍 JSON 放大与流式重传","ui-clock-focus":"精简顶栏离屏、降时钟帧率、收键盘清焦点","ui-blur-freeze":"聊天页静止时冻结毛玻璃重录"},
 "threads":[{"id":"t1","title":"后台休眠与通信减负","tasks":["bg-power","hub-delta"]},{"id":"t2","title":"前台渲染减负","tasks":["ui-clock-focus","ui-blur-freeze"]},
 {"id":"t3","title":"审查与真机实测","tasks":["verifier","monitor"]}]},
 "members":[` + powerMembers(true) + `],"messages":[
 {"seq":15,"agent":"coordinator","text":"审查通过（#14），请直接合入，完成后报提交号。","time":"10:17","mentions":["bg-power"],"seqRefs":[14]},
 {"seq":16,"agent":"bg-power","text":"[done] 已合入并推送到主分支。","time":"10:18","mentions":["coordinator"]},
 {"seq":17,"agent":"verifier","text":"发现 1 处视觉问题要修，其余两项没问题，修完重审。","time":"10:18","mentions":["ui-clock-focus"]},
 {"seq":18,"agent":"hub-delta","text":"中枢与流式协议减负 3 项已提交，请审查。","time":"10:19","mentions":["verifier"]},
 {"seq":19,"agent":"ui-blur-freeze","text":"聊天页毛玻璃静止冻结已提交，请审查。","time":"10:19","mentions":["verifier"]},
 {"seq":20,"agent":"ui-clock-focus","text":"已修复 #17 指出的顶栏背景问题，合为单次提交，请复审。","time":"10:20","mentions":["verifier"],"seqRefs":[17]},
 {"seq":21,"agent":"verifier","text":"审查发现 3 处需修复的问题：退后台切回前台最多白等 2 秒；重连后会丢一次增量；测试没盖住断线。","time":"10:20","mentions":["hub-delta"]}]}`

const powerChat = `[{"kind":"user","id":"u1","text":"组个 swarm 治理前后台耗电"},
 {"kind":"work","id":"k1","steps":[{"kind":"tool","id":"s1","name":"run_command","status":"success","swarm":true,"input":{"CommandLine":"swarm add bg-power"}}]},
 {"kind":"answer","id":"a1","text":"队伍已经开工，有进展我会说。"},
 {"kind":"work","id":"k2","steps":[{"kind":"tool","id":"s2","name":"run_command","status":"success","swarm":true,"input":{"CommandLine":"swarm add monitor"}}]},
 {"kind":"user","id":"u2","text":"现在哪块最慢？"},{"kind":"answer","id":"a2","text":"中枢那块。刚审查出 3 处问题，hub-delta 正在改。"}]`

func (f *chatFixture) rows(name string) int { return len(uitest.Buttons(f.tt, name)) }

func TestWorkflowRunInRailAndStream(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.pushItems(cleanupChat)
	f.push(`"process":true,"tasks":[` + cleanupRun + `]`)
	f.see(t, "工作流 2", "3:46", "修改", "4/4", "审查", "3/6", "返修", "未开始", "查看每个子代理", "进行中")
	f.notSee(t, "后台运行", "查看后台任务")
	if n := f.rows("按清单清理四个仓并审查返修"); n != 1 {
		t.Fatalf("聊天里要正好一行记录，有 %d 行", n)
	}
	f.notSee(t, "运行工作流")
	// 用时每秒走字
	f.app.now = func() time.Time { return now.Add(time.Second) }
	f.tt.Advance(time.Second)
	f.see(t, "3:47")

	for _, open := range []string{"查看每个子代理", "按清单清理四个仓并审查返修"} {
		f.clickRole(t, ui.RoleButton, open)
		if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
			t.Fatalf("点「%s」要看着执行树：%v", open, got)
		}
		f.see(t, "history-cleanup-followups", "7/10")
		f.tt.Key(0, ui.KeyEscape)
		f.tt.Frame()
		if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":false}` {
			t.Fatalf("返回后不再看着：%v", got)
		}
	}

	f.push(cleanupEnded)
	f.notSee(t, "查看每个子代理", "工作流 2")
	f.see(t, "10 个子代理 · 1 个失败 · 5 分 20 秒")
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "工作流", "10 个子代理 · 1 个失败 · 5 分 20 秒", "已完成")
	f.notSee(t, "暂无后台任务")
	f.clickRole(t, ui.RoleButton, "按清单清理四个仓并审查返修")
	f.see(t, "10/10", "已结束", "用时 5 分 20 秒")
	f.notSee(t, "停止")
}

func TestWorkflowPageFoldsAgentsAndStop(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"codex","process":true,"tasks":[` + cleanupRun + `]`)
	f.click(t, "查看每个子代理")
	f.see(t, "正在读取…")
	f.pushEvent(cleanupAgents)
	f.see(t, "已结束", "2 个运行中", "1 个失败", "用时 3 分 46 秒", "共 715K Token",
		"审查:文档配置一致", "接口返回 400：请求内容过长", "Haiku 5.5 · 38 秒 · 41K Token", "审查:保留期安全", "排队中", "4/4 · 1 分 55 秒")
	for _, dup := range []string{"运行中", "出错", "已停止"} {
		if _, ok := f.tt.AccessByRole(ui.RoleText, dup); ok {
			t.Fatalf("工作流代理行有 StatusMark 时不应重复渲染可见 %q 文字：%q", dup, f.tt.Texts())
		}
	}
	f.notSee(t, "修改:手册", "正在读取…")
	f.pushEvent(strings.Replace(cleanupAgents, "读取 internal/storage/migrate.go", "运行 go vet ./...", 1))
	f.see(t, "运行 go vet ./...")
	f.push(`"models":[{"value":"claude-haiku-5-5","displayName":"小俳句"}]`)
	f.see(t, "小俳句 · 38 秒 · 41K Token")

	f.clickRole(t, ui.RoleButton, "修改")
	f.see(t, "修改:手册", "章节编号已重排")
	f.clickRole(t, ui.RoleButton, "审查")
	f.notSee(t, "审查:文档配置一致")
	f.clickRole(t, ui.RoleButton, "审查")
	if f.rows("审查:保留期安全") != 0 || f.rows("返修") != 0 {
		t.Error("排队的子代理和没开始的阶段点不了")
	}

	f.sent("")
	f.clickRole(t, ui.RoleButton, "审查:文档配置一致")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"r2","watch":true}` {
		t.Fatalf("点子代理看它的步骤：%v", got)
	}
	f.click(t, "返回")

	f.click(t, "停止")
	f.see(t, "停止这个任务？")
	f.clickButton(t, "停止", len(f.buttons("停止"))-1)
	if got := f.sent("conv.stop_task"); len(got) != 1 || !strings.Contains(got[0], `"wf1"`) {
		t.Fatalf("确认后停止这次工作流：%v", got)
	}
}

func TestWorkflowRepeatedPhaseFoldsAreIndependent(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"tasks":[{"id":"wf1","type":"local_workflow","kind":"agent","state":"running","running":true,"description":"重复核对","workflow":{"name":"check","phases":[
		{"key":"0","title":"核对","agentIds":["a"],"total":1,"done":1},
		{"key":"2","title":"核对","agentIds":["b"],"total":1,"running":1}]}}]`)
	f.click(t, "查看每个子代理")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","nodes":[{"id":"wf1","parentId":"s1","depth":1,"typeName":"workflow","status":"waiting"},` +
		cleanupNode("a", "核对", "第一次检查", "completed", `"tokens":20`, 5) + "," +
		cleanupNode("b", "核对", "第二次检查", "running", `"tokens":10`, 3) + `]}`)
	f.see(t, "第二次检查")
	f.notSee(t, "第一次检查")
	f.clickButton(t, "核对", 1)
	f.see(t, "第一次检查", "第二次检查")
	f.clickButton(t, "核对", 0)
	f.see(t, "第一次检查")
	f.notSee(t, "第二次检查")
}

func TestSwarmCrewInRailAndStream(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.pushItems(powerChat)
	f.push(powerState)
	f.see(t, "协同 2", "coordinator", "协调者", "bg-power", "后台耗电治理作者", "hub-delta", "正在运行 go test ./helper/conv", "monitor", "巡检员", "打开消息板与分工", "进行中")
	f.notSee(t, "后台运行", "工作中", "等待", "swarm add bg-power", "swarm add monitor")
	if n := f.rows("前后台耗电治理与渲染优化"); n != 1 {
		t.Fatalf("聊天里要正好一行记录，有 %d 行", n)
	}
	f.clickRole(t, ui.RoleButton, "前后台耗电治理与渲染优化")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("点记录打开协同工作板：%v", got)
	}
	f.click(t, "返回")

	f.push(`"swarm":{"title":"前后台耗电治理与渲染优化","workingCount":1,"alertCount":1,"members":[{"name":"hub-delta","role":"worker","kind":"build","status":"waiting","alertKind":"error"}]}`)
	f.see(t, "hub-delta", "出错")
}

func TestCrewDockWhenRailDoesNotFit(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"tasks":[` + cleanupRun + `],` + strings.TrimPrefix(powerState, `"process":true,`))
	f.see(t, "查看每个子代理", "打开消息板与分工")
	if f.app.pane.crews.openRuns || f.rows("按清单清理四个仓并审查返修") != 0 {
		t.Fatal("放得下右侧栏时没有固定条")
	}

	f.tt.Resize(900, 860)
	f.see(t, "审查", "3/6")
	f.notSee(t, "查看每个子代理", "打开消息板与分工", "修改", "3:46", "bg-power")
	f.clickRole(t, ui.RoleButton, "按清单清理四个仓并审查返修")
	f.see(t, "修改", "3:46", "返修", "未开始", "查看每个子代理")
	f.clickRole(t, ui.RoleButton, "按清单清理四个仓并审查返修")
	f.notSee(t, "查看每个子代理")
	f.clickRole(t, ui.RoleButton, "前后台耗电治理与渲染优化")
	f.see(t, "bg-power", "打开消息板与分工")
	f.clickRole(t, ui.RoleButton, "bg-power")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":true`) {
		t.Fatalf("展开态 SwarmDock 点成员应直达成员子对话：%v", got)
	}
	f.click(t, "返回")
	f.clickRole(t, ui.RoleButton, "前后台耗电治理与渲染优化")

	// 同时在跑几个工作流时收起成一行，展开各是各的
	second := strings.NewReplacer("wf1", "wf2", "按清单清理四个仓并审查返修", "核对三份手册").Replace(cleanupRun)
	f.push(`"tasks":[` + cleanupRun + `,` + second + `]`)
	f.see(t, "2 个工作流正在运行")
	f.notSee(t, "3/6")
	f.clickRole(t, ui.RoleButton, "2 个工作流正在运行")
	f.see(t, "按清单清理四个仓并审查返修", "核对三份手册")

	f.tt.Resize(summaryWindowWidth, 860)
	f.notSee(t, "2 个工作流正在运行")
}

func TestWorkflowListRowsStoppingAndPrefixDedup(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	// stopping 的运行中工作流、无当前阶段的运行中工作流，以及已失败工作流：行尾显示状态，副标题去掉重复前缀。
	f.push(`"process":true,"tasks":[` +
		`{"id":"wf-stop","type":"local_workflow","kind":"agent","description":"正在停下的流","state":"running","running":true,"stopping":true,"workflow":{"name":"stop-wf","phases":[]}},` +
		`{"id":"wf-run","type":"local_workflow","kind":"agent","description":"刚发起的流","state":"running","running":true,"workflow":{"name":"run-wf","phases":[]}}` +
		`],"agent_tree":{"roots":[],"workflows":[` +
		`{"id":"wf-fail","title":"挂掉的流","status":"failed","workflow":{"name":"fail-wf","phases":[{"title":"核对","total":2,"done":1,"failed":1}]}}` +
		`]}`)
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "正在停下的流", "正在停止", "刚发起的流", "运行中", "挂掉的流", "失败", "2 个子代理 · 1 个失败")
	for _, dup := range []string{"进行中", "失败 · 2 个子代理 · 1 个失败"} {
		for _, info := range f.tt.AccessAll() {
			if info.Bounds.X >= f.shell.width && info.Name == dup {
				t.Fatalf("工作流入口行副标题不应与行尾状态重复 %q：%q", dup, f.tt.Texts())
			}
		}
	}
}

func TestSwarmBoardLayoutAndOrder(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(powerState)
	f.click(t, "打开消息板与分工")
	f.pushEvent(powerBoard)
	f.see(t, "已交办 5 个成员", "降后台唤醒与协议放大，保玻璃观感压渲染功耗并真机实测", "后台休眠与通信减负", "消除中枢 7.5 倍 JSON 放大与流式重传", "审查与真机实测", "#21 · 10:20", "#15 · 10:17")
	f.notSee(t, "总览", "跟随最新")
	if texts := f.tt.Texts(); slices.Contains(texts, "工作中") || slices.Contains(texts, "等待") {
		t.Error("成员行不写「工作中」「等待」")
	}
	y := func(text string) float32 {
		t.Helper()
		r, ok := f.tt.Find(text)
		if !ok {
			t.Fatalf("没有「%s」", text)
		}
		return r.Y
	}
	if earlier := "加载更早消息（已省略 14 条）"; !(y("#21 · 10:20") < y("#20 · 10:20") && y("#20 · 10:20") < y("#15 · 10:17") && y("#15 · 10:17") < y(earlier)) {
		t.Error("消息要从新到旧，加载更早在最底下")
	}
	if f.rows("coordinator") != 1 {
		t.Error("协调者就是主对话，点不开（只有消息板的筛选按钮）")
	}

	f.tt.Resize(900, 860)
	f.see(t, "总览", "消息板", "21", "已交办 5 个成员")
	f.notSee(t, "#21 · 10:20")
	f.click(t, "消息板")
	f.see(t, "#21 · 10:20")
	f.notSee(t, "已交办 5 个成员")
}

func TestSwarmNewMessageKeepsPlace(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(powerState)
	f.click(t, "打开消息板与分工")
	post := func(seq int) string {
		n := ms(time.UnixMilli(int64(seq)))
		return `{"seq":` + n + `,"agent":"hub-delta","text":"第 ` + n + ` 条进展","time":"10:20"}`
	}
	board := func(last int) string {
		var msgs []string
		for seq := 1; seq <= last; seq++ {
			msgs = append(msgs, post(seq))
		}
		return `{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"耗电治理","backend":"local","head":30,"boardEpoch":1,"omitted":0,"total":30,
			"members":[` + powerMembers(true) + `],"messages":[` + strings.Join(msgs, ",") + `]}`
	}
	f.pushEvent(board(30))
	f.pushEvent(board(31))
	f.see(t, "第 31 条进展")
	top, _ := f.tt.Find("第 31 条进展")

	f.tt.Scroll(ui.Point{X: 900, Y: 500}, 0, 600)
	f.tt.Frame()
	f.notSee(t, "第 31 条进展")
	before, ok := f.tt.Find("第 20 条进展")
	if !ok {
		t.Fatalf("没滚到：%q", f.tt.Texts())
	}
	f.pushEvent(board(32))
	if after, _ := f.tt.Find("第 20 条进展"); after.Y != before.Y {
		t.Errorf("正看的那条从 %v 移到 %v（最上面是 %v）", before.Y, after.Y, top.Y)
	}
}

func TestSwarmBoardWithoutMembersStaysReachable(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"swarm":{"title":"Broken Swarm","readError":"invalid json","members":[]}`)
	f.click(t, "显示摘要")
	f.see(t, "Broken Swarm", "invalid json")
	f.click(t, "打开消息板与分工")
	f.see(t, "Broken Swarm")
}
