package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 「对话状态 × 入口」对照表的中枢一侧：每种对话状态下，泳道（Active/Lane/Tone/Activity）、「⋮」菜单项（HasEntries/Total）、
// 抽屉执行树卡片（标题与副标题、逐根进度句）各给什么。执行树取自 testdata/agenttree 下三种工具的真实会话快照。
// 「有虚拟屏」与「没有标题」两种状态的输入只在端上（本机虚拟屏、顶栏），中枢投影与「全部空闲」相同，由 Compose 侧对照表覆盖。

func loadTreeFixture(t *testing.T, name string) (*coreapi.AgentTreeState, []sessionproto.AgentTreeNode) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "agenttree", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap sessionproto.AgentTreeSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	return snap.State(), snap.Nodes
}

type turnFixture struct {
	TurnStartedAt int64 `json:"turnStartedAt"`
}

func loadTurnFixture(t *testing.T, name string) turnFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "agenttree", name+".turn.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tf turnFixture
	if err := json.Unmarshal(raw, &tf); err != nil {
		t.Fatal(err)
	}
	return tf
}

var inProgressTodo = []sessionproto.Todo{{Key: "1", Content: "改泳道", Status: sessionproto.TodoInProgress}}

type entryWant struct {
	active     bool
	lane       int
	tone       string
	hasEntries bool
	total      int
}

func checkEntries(t *testing.T, st State, nodes []sessionproto.AgentTreeNode, bg BackgroundStatus, want entryWant) {
	t.Helper()
	if bg.Active != want.active || bg.Rest != want.lane || bg.Tone != want.tone || bg.HasEntries != want.hasEntries || bg.Total != want.total {
		t.Fatalf("后台投影不符：want %+v，got %+v", want, bg)
	}
	if bg.Active && bg.Kind == BackgroundKindAgents && bg.Rest == 0 {
		t.Fatalf("泳道活跃时不显示「代理 0」：%+v", bg)
	}
	if bg.Active && bg.Running > 0 && bg.Activity == "" {
		t.Fatalf("有在跑的代理时泳道应带当前在做的事：%+v", bg)
	}
	entry := st.AgentTreeEntry("zh-Hans")
	if !want.hasEntries {
		if entry != nil {
			t.Fatalf("无后台入口时不应有执行树卡片：%+v", entry)
		}
		return
	}
	if entry == nil {
		t.Fatalf("有执行树时抽屉应有执行树卡片")
	}
	if entry.Title == "" || entry.CardSubtitle == "" || entry.Title == entry.CardSubtitle {
		t.Fatalf("执行树卡片标题与副标题须各自非空且不重复：%q / %q", entry.Title, entry.CardSubtitle)
	}
	if entry.Running != (bg.Running > 0) && st.Swarm == nil && len(st.Tasks) == 0 {
		t.Fatalf("卡片运行态应与泳道一致：entry.Running=%v，bg=%+v", entry.Running, bg)
	}
	// 每个根节点带自己子树的进度句（抽屉子项行读它）：刚派出还没动作的可以为空，有就得是自己子树里在跑节点的那句。
	own := subtreeActivities(nodes)
	withActivity := 0
	for _, r := range st.AgentTree.Roots {
		if r.Activity == "" {
			continue
		}
		withActivity++
		if !own[r.ID][r.Activity] {
			t.Fatalf("根节点 %s 的进度句 %q 不在它自己子树的运行节点里", r.ID, r.Activity)
		}
	}
	if bg.Running > 0 && withActivity == 0 {
		t.Fatalf("有在跑的根节点时至少应有一句进度")
	}
}

func TestEntryTableHub(t *testing.T) {
	t.Run("全部空闲", func(t *testing.T) {
		st := State{Process: true}
		checkEntries(t, st, nil, st.BackgroundStatus(false), entryWant{tone: BackgroundToneNeutral})
	})
	t.Run("只有待办", func(t *testing.T) {
		st := State{Process: true, Busy: true, Todos: inProgressTodo}
		checkEntries(t, st, nil, st.BackgroundStatus(true), entryWant{tone: BackgroundToneNeutral})
	})
	for _, tool := range []struct {
		name    string
		running int
	}{{"claude", 4}, {"codex", 3}, {"agy", 4}} {
		tree, nodes := loadTreeFixture(t, tool.name+"-parallel-running")
		want := entryWant{active: true, lane: tool.running, tone: BackgroundToneRunning, hasEntries: true, total: len(nodes)}
		t.Run("只有运行中代理/"+tool.name, func(t *testing.T) {
			st := State{Process: true, Busy: true, AgentTree: tree}
			checkEntries(t, st, nodes, st.BackgroundStatus(true), want)
		})
		t.Run("两者都有/"+tool.name, func(t *testing.T) {
			st := State{Process: true, Busy: true, AgentTree: tree, Todos: inProgressTodo}
			checkEntries(t, st, nodes, st.BackgroundStatus(true), want)
		})
	}
	for _, tool := range []string{"claude", "codex", "agy"} {
		tree, nodes := loadTreeFixture(t, tool+"-failed")
		t.Run("有失败且空闲/"+tool, func(t *testing.T) {
			st := State{Process: true, AgentTree: tree}
			checkEntries(t, st, nodes, st.BackgroundStatus(false), entryWant{tone: BackgroundToneNeutral, hasEntries: true, total: len(nodes)})
		})
		t.Run("有失败、本轮在忙但没派出/"+tool, func(t *testing.T) {
			st := State{Process: true, Busy: true, AgentTree: tree}
			checkEntries(t, st, nodes, st.BackgroundStatus(true), entryWant{tone: BackgroundToneNeutral, hasEntries: true, total: len(nodes)})
		})
	}
	// 上一轮派过、本轮没派：经 Conversation 走真实的轮次事件，核心报的本轮开始时刻取夹具里主会话记录的本轮开始。
	for _, tc := range []struct {
		tool string
		want func(nodes int) entryWant
	}{
		{"claude", func(n int) entryWant { return entryWant{tone: BackgroundToneNeutral, hasEntries: true, total: n} }},
		{"codex", func(n int) entryWant { return entryWant{tone: BackgroundToneNeutral, hasEntries: true, total: n} }},
		// Antigravity 这份快照里上一轮派出的 3 个节点到本轮仍在跑：按在跑算活跃，泳道数字是在跑的个数。
		{"agy", func(n int) entryWant {
			return entryWant{active: true, lane: 3, tone: BackgroundToneRunning, hasEntries: true, total: n}
		}},
	} {
		t.Run("上一轮派过本轮没派/"+tc.tool, func(t *testing.T) {
			tree, nodes := loadTreeFixture(t, tc.tool+"-earlier-turn")
			conv := turnThrough(t, tree, loadTurnFixture(t, tc.tool+"-earlier-turn").TurnStartedAt)
			checkEntries(t, conv.state, nodes, conv.Background(), tc.want(len(nodes)))
		})
	}
	// 对照组：同一份 Claude 快照，若本轮开始早于全部根节点（根节点都是本轮派出的），本轮未结束时即使都已跑完也算活跃。
	t.Run("本轮派出且已跑完/claude", func(t *testing.T) {
		tree, nodes := loadTreeFixture(t, "claude-earlier-turn")
		earliest := tree.Roots[0].StartedAt
		for _, r := range tree.Roots {
			earliest = min(earliest, r.StartedAt)
		}
		conv := turnThrough(t, tree, earliest)
		checkEntries(t, conv.state, nodes, conv.Background(),
			entryWant{active: true, lane: len(tree.Roots), tone: BackgroundToneRunning, hasEntries: true, total: len(nodes)})
	})
}

// subtreeActivities 按根节点归拢其子树（含自身）里运行节点的进度句。
func subtreeActivities(nodes []sessionproto.AgentTreeNode) map[string]map[string]bool {
	parent := make(map[string]string, len(nodes))
	for _, n := range nodes {
		parent[n.ID] = n.ParentID
	}
	// 根节点是父节点不在快照里的那个（父节点是主会话）。
	rootOf := func(id string) string {
		for {
			p := parent[id]
			if _, ok := parent[p]; !ok {
				return id
			}
			id = p
		}
	}
	out := map[string]map[string]bool{}
	for _, n := range nodes {
		if n.Status != sessionproto.AgentNodeRunning || n.Activity == "" {
			continue
		}
		r := rootOf(n.ID)
		if out[r] == nil {
			out[r] = map[string]bool{}
		}
		out[r][n.Activity] = true
	}
	return out
}

// turnThrough 让对话先看到只含 prev 根节点的执行树，再开始一轮，随后推来完整执行树。
func turnThrough(t *testing.T, tree *coreapi.AgentTreeState, turnStartedAt int64) *Conversation {
	t.Helper()
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"busy":true,"turn_started_at":` + strconv.FormatInt(turnStartedAt, 10) + `,"agent_tree":` + mustJSON(t, tree) + `}`))
	return conv
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 底栏模型按钮按图标键绘制：三种工具真实快照里出现的模型都要落到各自的图标，不落到 generic。
func TestEntryTableModelIconFromFixtures(t *testing.T) {
	want := map[string]string{"claude": "claude.", "codex": "codex.", "agy": "agy."}
	for _, name := range []string{"claude-parallel-running", "claude-failed", "codex-parallel-running", "codex-failed", "agy-parallel-running", "agy-failed"} {
		_, nodes := loadTreeFixture(t, name)
		tool, _, _ := strings.Cut(name, "-")
		for _, n := range nodes {
			if n.Model == "" {
				continue
			}
			if got := ModelIconKey(n.Model); !strings.HasPrefix(got, want[tool]) {
				t.Errorf("%s 的模型 %q 图标键应以 %q 开头，got %q", name, n.Model, want[tool], got)
			}
		}
	}
}

// 等待中的根节点（在等子代理或工作板）算活跃：泳道数字在没有在跑、也没本轮派出时取等待中的根节点数。
func TestBackgroundWaitingRootCountsActive(t *testing.T) {
	tree := &coreapi.AgentTreeState{TotalNodes: 1, Roots: []coreapi.AgentTreeRootSummary{{ID: "r", Status: sessionproto.AgentNodeWaiting}}}
	bg := State{Process: true, AgentTree: tree}.BackgroundStatus(false)
	if !bg.Active || bg.Rest != 1 || bg.Tone != BackgroundToneRunning {
		t.Fatalf("等待中的根节点应算活跃，got %+v", bg)
	}
	if bg := (State{AgentTree: tree}).BackgroundStatus(false); bg.Active {
		t.Fatalf("进程不在时等待中的根节点不算活跃，got %+v", bg)
	}
}
