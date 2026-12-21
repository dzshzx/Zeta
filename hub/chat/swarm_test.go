package chat

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestSwarmWatchFullIncrementalAndReconnect(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()

	*notified = 0
	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"未订阅","members":[],"messages":[]}`))
	if b := conv.SwarmBoard(); b.Watched || b.Loaded || b.Rev != 0 || *notified != 0 {
		t.Fatalf("未订阅时不应接收推送：%+v notified=%d", b, *notified)
	}

	if err := conv.Watch(ctx, SwarmTarget(), true); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0].method != coreapi.MethodConvSwarm || got[0].params != `{"conv":"w1","watch":true}` {
		t.Fatalf("订阅请求不对：%+v", got)
	}
	if b := conv.SwarmBoard(); !b.Watched || b.Loaded || b.Rev != 0 {
		t.Fatalf("首推到达前状态不对：%+v", b)
	}

	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"协作任务","backend":"local",
		"head":12,"boardEpoch":1,"workingCount":1,"alertCount":1,"omitted":10,"total":12,"lastPostTime":"10:02:00",
		"plan":{"goal":{"title":"完成接入","line":"中枢看板"},"tasks":{"worker-1":"写单测"}},
		"channels":[{"name":"backend","topic":"后端"}],
		"alerts":[{"id":"a1","kind":"stuck","member":"worker-1"}],
		"members":[
			{"name":"coordinator","role":"coordinator","model":"opus","status":"waiting","steps":5,"posts":1},
			{"name":"worker-1","role":"worker","model":"sonnet","status":"working","conversationId":"c-w1","steps":12,"activity":"go test","posts":1,"unread":0,"channels":["backend"]}
		],
		"messages":[
			{"seq":12,"agent":"worker-1","text":"汇报 #11","time":"10:02:00","seqRefs":[11]},
			{"seq":11,"agent":"coordinator","text":"@worker-1 开工","time":"10:01:00","mentions":["worker-1"]}
		]}`))
	b := conv.SwarmBoard()
	if !b.Watched || !b.Loaded || b.Rev != 1 || b.ID != "sw-1" || b.Title != "协作任务" ||
		b.Omitted != 10 || b.Total != 12 || b.Head != 12 || b.BoardEpoch != 1 ||
		b.WorkingCount != 1 || b.AlertCount != 1 || b.LastPostTime != "10:02:00" ||
		b.Plan == nil || b.Plan.Goal == nil || b.Plan.Goal.Title != "完成接入" ||
		len(b.Channels) != 1 || len(b.Alerts) != 1 || len(b.Members) != 2 {
		t.Fatalf("全量快照不对：%+v", b)
	}
	if got := swarmSeqs(b.Messages); !reflect.DeepEqual(got, []int{11, 12}) {
		t.Fatalf("全量帖子应升序排列：%v", got)
	}
	firstSnap := b.Messages

	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":false,"id":"sw-1","title":"协作任务","backend":"local",
		"head":13,"boardEpoch":1,"workingCount":0,"alertCount":0,"omitted":999,"total":13,"lastPostTime":"10:03:00",
		"members":[
			{"name":"coordinator","role":"coordinator","model":"opus","status":"waiting"},
			{"name":"worker-1","role":"worker","model":"sonnet","status":"waiting"}
		],
		"messages":[
			{"seq":13,"agent":"worker-1","text":"完成","time":"10:03:00"},
			{"seq":12,"agent":"worker-1","text":"汇报 #11（更新）","time":"10:02:00"}
		]}`))
	b = conv.SwarmBoard()
	if b.Rev != 2 || b.Omitted != 10 || b.Total != 13 || b.Head != 13 || b.WorkingCount != 0 || b.AlertCount != 0 {
		t.Fatalf("增量合并元数据不对：%+v", b)
	}
	if got := swarmSeqs(b.Messages); !reflect.DeepEqual(got, []int{11, 12, 13}) {
		t.Fatalf("增量帖子序号不对：%v", got)
	}
	if b.Messages[1].Text != "汇报 #11（更新）" {
		t.Fatalf("同序号应保留新推内容：%q", b.Messages[1].Text)
	}
	if len(firstSnap) != 2 || firstSnap[1].Text != "汇报 #11" {
		t.Fatalf("旧快照切片被修改：%+v", firstSnap)
	}

	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":false,"id":"sw-1","title":"新标题","backend":"local",
		"head":13,"boardEpoch":1,"total":13,"readError":"plan.json: bad json","stale":true,"members":[]}`))
	b = conv.SwarmBoard()
	if b.Rev != 3 || b.Title != "新标题" || b.Omitted != 10 || !b.Stale || b.ReadError != "plan.json: bad json" || len(b.Messages) != 3 {
		t.Fatalf("仅元数据增量不对：%+v", b)
	}

	if err := conv.Watch(ctx, SubagentTarget("tu-1"), true); err != nil {
		t.Fatal(err)
	}
	link.took()
	client.Disconnected()
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	got := link.took()
	if len(got) > 0 && got[0].method == "conv.open" {
		got[0].params = ""
	}
	want := []call{
		{"conv.open", ""},
		{"conv.subagent", `{"conv":"w1","tool_use_id":"tu-1","watch":true}`},
		{"conv.swarm", `{"conv":"w1","watch":true}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("重连重订顺序不对：\ngot:  %v\nwant: %v", got, want)
	}

	if err := conv.Watch(ctx, SwarmTarget(), false); err != nil {
		t.Fatal(err)
	}
	if b := conv.SwarmBoard(); b.Watched || b.Loaded {
		t.Fatalf("退订后不应仍标记为看着：%+v", b)
	}
	*notified = 0
	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","members":[],"messages":[]}`))
	if *notified != 0 || conv.SwarmBoard().Loaded {
		t.Fatal("退订后仍接收了推送")
	}
}

func TestSwarmLoadEarlierAndLocateSeq(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()
	if err := conv.Watch(ctx, SwarmTarget(), true); err != nil {
		t.Fatal(err)
	}
	link.took()

	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","head":12,"boardEpoch":2,"omitted":10,"total":12,"members":[],
		"messages":[{"seq":11,"agent":"coordinator","text":"p11"},{"seq":12,"agent":"worker-1","text":"see #4"}]}`))
	*notified = 0

	loc, err := conv.LocateSwarmSeq(ctx, 12)
	if err != nil || !loc.Found || loc.Index != 1 || loc.Seq != 12 {
		t.Fatalf("定位已加载序号失败：%+v err=%v", loc, err)
	}
	if got := link.took(); len(got) != 0 {
		t.Fatalf("已在已加载帖子中不应发请求：%v", got)
	}

	link.results[coreapi.MethodConvSwarmEarlier] = `{"messages":[
		{"seq":4,"agent":"coordinator","text":"target #4"},
		{"seq":5,"agent":"worker-1","text":"p5"},
		{"seq":10,"agent":"worker-1","text":"p10"}
	],"omitted":3,"total":12,"boardEpoch":2}`
	loc, err = conv.LocateSwarmSeq(ctx, 4)
	if err != nil || !loc.Found || loc.Index != 0 || loc.Board.Omitted != 3 || loc.Board.Rev != 2 {
		t.Fatalf("省略区间定位失败：%+v err=%v", loc, err)
	}
	if got := swarmSeqs(loc.Board.Messages); !reflect.DeepEqual(got, []int{4, 5, 10, 11, 12}) {
		t.Fatalf("合并后帖子序号不对：%v", got)
	}
	if *notified != 1 {
		t.Fatalf("合并更早帖子应触发通知，got %d", *notified)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != coreapi.MethodConvSwarmEarlier {
		t.Fatalf("预期一次 conv.swarm_earlier，got %v", calls)
	}
	var gotParams map[string]int
	if err := json.Unmarshal([]byte(calls[0].params), &gotParams); err != nil && !strings.Contains(calls[0].params, `"beforeSeq":11`) {
		t.Fatalf("参数异常：%s", calls[0].params)
	}
	if !strings.Contains(calls[0].params, `"beforeSeq":11`) || !strings.Contains(calls[0].params, `"fromSeq":4`) || !strings.Contains(calls[0].params, `"boardEpoch":2`) {
		t.Fatalf("定位参数不对：%s", calls[0].params)
	}

	loc, err = conv.LocateSwarmSeq(ctx, 7)
	if err != nil || loc.Found || loc.Index != -1 || len(link.took()) != 0 {
		t.Fatalf("区间内缺失序号不应发请求：%+v err=%v", loc, err)
	}

	link.results[coreapi.MethodConvSwarmEarlier] = `{"messages":[
		{"seq":1,"agent":"coordinator","text":"p1"},
		{"seq":2,"agent":"worker-1","text":"p2"},
		{"seq":3,"agent":"worker-1","text":"p3"}
	],"omitted":0,"total":12,"boardEpoch":2}`
	res, err := conv.LoadSwarmEarlier(ctx, 0, 50, 0)
	if err != nil || res.Omitted != 0 || len(res.Messages) != 3 {
		t.Fatalf("分页拉取失败：%+v err=%v", res, err)
	}
	if b := conv.SwarmBoard(); b.Omitted != 0 || !reflect.DeepEqual(swarmSeqs(b.Messages), []int{1, 2, 3, 4, 5, 10, 11, 12}) {
		t.Fatalf("分页合并后不对：%+v", b)
	}
	calls = link.took()
	if len(calls) != 1 || !strings.Contains(calls[0].params, `"beforeSeq":4`) || !strings.Contains(calls[0].params, `"limit":50`) {
		t.Fatalf("分页参数不对：%v", calls)
	}

	link.results[coreapi.MethodConvSwarmEarlier] = `{"messages":[],"omitted":0,"total":5,"boardEpoch":3,"stale":true}`
	res, err = conv.LoadSwarmEarlier(ctx, 4, 20, 0)
	if err != nil || !res.Stale {
		t.Fatalf("stale 应原样返回：%+v err=%v", res, err)
	}
	calls = link.took()
	if len(calls) != 2 || calls[0].method != coreapi.MethodConvSwarmEarlier || calls[1].method != coreapi.MethodConvSwarm ||
		calls[1].params != `{"conv":"w1","watch":true}` {
		t.Fatalf("stale 后应自动重订全量：%v", calls)
	}
}

func TestSwarmFilterMessages(t *testing.T) {
	msgs := ToSwarmBoardMessages([]coreapi.SwarmMessage{
		{Seq: 1, Agent: "coordinator", Text: "@all 开会", All: true},
		{Seq: 2, Agent: "worker-1", Text: "我先做后端"},
		{Seq: 3, Agent: "coordinator", Text: "@worker-2 写前端", Mentions: []string{"worker-2"}},
		{Seq: 4, Agent: "coordinator", Text: "@#backend 同步接口", ChannelMentions: []string{"backend"}, ViaChannel: []string{"worker-1"}},
		{Seq: 5, Agent: "worker-2", Text: "@worker-1 联调一下", Mentions: []string{"worker-1"}},
		{Seq: 6, Agent: "coordinator", Text: "频道控制", Control: &coreapi.SwarmControl{Op: "create", Channel: "backend"}},
	})

	if got := swarmSeqs(FilterSwarmMessages(msgs, "")); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("空筛选应返回全部：%v", got)
	}
	if got := swarmSeqs(FilterSwarmMessages(msgs, "worker-1")); !reflect.DeepEqual(got, []int{1, 2, 4, 5}) {
		t.Fatalf("按 worker-1 筛选结果不对：%v", got)
	}
	if got := swarmSeqs(FilterSwarmMessages(msgs, "WORKER-2")); !reflect.DeepEqual(got, []int{1, 3, 5}) {
		t.Fatalf("按 worker-2 筛选结果不对：%v", got)
	}
	if got := swarmSeqs(FilterSwarmMessages(msgs, "ghost")); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("按未知成员筛选结果不对：%v", got)
	}
}

func TestSwarmMemberLocalizedTexts(t *testing.T) {
	statusCases := []struct {
		raw, zh, en string
	}{
		{"working", "工作中", "Working"},
		{"waiting", "等待", "Waiting"},
		{"killed", "已终止", "Terminated"},
		{"stopped", "已停止", "Stopped"},
		{"custom", "custom", "custom"},
	}
	for _, tc := range statusCases {
		if got := SwarmStatusText(tc.raw, "zh-Hans"); got != tc.zh {
			t.Fatalf("status %q zh = %q, want %q", tc.raw, got, tc.zh)
		}
		if got := SwarmStatusText(tc.raw, "en"); got != tc.en {
			t.Fatalf("status %q en = %q, want %q", tc.raw, got, tc.en)
		}
	}

	roleCases := []struct {
		raw, zh, en string
	}{
		{"coordinator", "协调者", "Coordinator"},
		{"worker", "执行成员", "Worker"},
		{"narrator", "播报员", "Narrator"},
		{"monitor", "巡检员", "Monitor"},
		{"reviewer", "reviewer", "reviewer"},
	}
	for _, tc := range roleCases {
		if got := SwarmRoleText(tc.raw, "zh-Hans"); got != tc.zh {
			t.Fatalf("role %q zh = %q, want %q", tc.raw, got, tc.zh)
		}
		if got := SwarmRoleText(tc.raw, "en"); got != tc.en {
			t.Fatalf("role %q en = %q, want %q", tc.raw, got, tc.en)
		}
	}
}

func TestSwarmAlertAndNoticeTexts(t *testing.T) {
	quotaAlert := coreapi.SwarmAlert{Kind: "quota", Member: "w1", Detail: "429"}
	if got := SwarmAlertText(quotaAlert, "zh-Hans"); !strings.Contains(got, "w1") || !strings.Contains(got, "额度") || !strings.Contains(got, "429") {
		t.Fatalf("quota zh = %q", got)
	}
	if got := SwarmAlertText(quotaAlert, "en"); !strings.Contains(got, "w1") || !strings.Contains(got, "quota") || !strings.Contains(got, "429") {
		t.Fatalf("quota en = %q", got)
	}
	stuckAlert := coreapi.SwarmAlert{Kind: "stuck", Member: "w2"}
	if got := SwarmAlertText(stuckAlert, "zh-Hans"); !strings.Contains(got, "w2") || !strings.Contains(got, "10 分钟") {
		t.Fatalf("stuck zh = %q", got)
	}
	if got := SwarmAlertText(stuckAlert, "en"); !strings.Contains(got, "w2") || !strings.Contains(got, "10 minutes") {
		t.Fatalf("stuck en = %q", got)
	}
	errAlert := coreapi.SwarmAlert{Kind: "error", Member: "w3"}
	if got := SwarmAlertText(errAlert, "zh-Hans"); !strings.Contains(got, "w3") || !strings.Contains(got, "出错") {
		t.Fatalf("error zh = %q", got)
	}
	if got := SwarmAlertText(errAlert, "en"); !strings.Contains(got, "w3") || !strings.Contains(got, "error") {
		t.Fatalf("error en = %q", got)
	}

	localBoard := SwarmBoard{Backend: "local"}
	if localBoard.RemoteNotice("zh-Hans") != "" || localBoard.RemoteNotice("en") != "" {
		t.Fatal("本机 swarm 不应有远端不支持提示")
	}
	remoteWithBackend := SwarmBoard{RemoteUnsupported: true, Backend: "cloud-vm"}
	if got := remoteWithBackend.RemoteNotice("zh-Hans"); !strings.Contains(got, "cloud-vm") || !strings.Contains(got, "只能查看本机") {
		t.Fatalf("remote zh = %q", got)
	}
	if got := remoteWithBackend.RemoteNotice("en"); !strings.Contains(got, "cloud-vm") || !strings.Contains(got, "only show") {
		t.Fatalf("remote en = %q", got)
	}
	remoteNoBackend := SwarmBoard{RemoteUnsupported: true}
	if remoteNoBackend.RemoteNotice("zh-Hans") == "" || remoteNoBackend.RemoteNotice("en") == "" {
		t.Fatal("无后端名的多机 swarm 应返回通用提示")
	}

	staleBoard := SwarmBoard{ReadError: "bad json", Stale: true, Members: []SwarmBoardMember{{}}}
	if !strings.Contains(staleBoard.ReadNotice("zh-Hans"), "上次快照") || !strings.Contains(staleBoard.ReadNotice("en"), "previous snapshot") {
		t.Fatalf("readNotice stale: zh=%q en=%q", staleBoard.ReadNotice("zh-Hans"), staleBoard.ReadNotice("en"))
	}
}

func swarmSeqs(msgs []SwarmBoardMessage) []int {
	out := make([]int, len(msgs))
	for i, m := range msgs {
		out[i] = m.Seq
	}
	return out
}

func TestSwarmRosterGroupingAlertsSubtitleAndTokens(t *testing.T) {
	board := buildSwarmBoardFromPush(&SwarmBoard{}, coreapi.SwarmPush{
		Full:         true,
		ID:           "sw-1",
		LastPostTime: "21:53:09",
		Alerts: []coreapi.SwarmAlert{
			{ID: "a1", Kind: "quota", Member: "beta"},
			{ID: "a2", Kind: "error", Member: "beta"},
			{ID: "a3", Kind: "quota", Member: "gamma"},
			{ID: "a4", Kind: "error", Member: "dead"},
			{ID: "a5", Kind: "stuck", Member: "alpha"},
		},
		Members: []coreapi.SwarmBoardMember{
			{Name: "dead", Status: "killed", ConversationID: "c-dead"},
			{Name: "beta", Role: "worker", Status: "waiting", ConversationID: "c-beta"},
			{Name: "coord", Role: "coordinator", Status: "waiting", ConversationID: "c-coord"},
			{Name: "stopped", Status: "stopped"},
			{Name: "alpha", Role: "worker", Status: " Working ", ConversationID: "c-alpha"},
			{Name: "gamma", Role: "worker", Status: "waiting"},
			{Name: "other", Role: "worker", Status: "idle"},
		},
		Messages: []coreapi.SwarmMessage{
			{Seq: 1, Agent: "coord", Text: "@alpha Run `echo #1 @ignored` then check #1 and #99 with @#hub @all", Time: "2026-12-03T19:24:05+08:00", SeqRefs: []int{1}},
		},
	})

	var terminated []string
	for _, m := range board.Members {
		if m.Terminated {
			terminated = append(terminated, m.Name)
		}
	}
	if !reflect.DeepEqual(terminated, []string{"dead", "stopped"}) {
		t.Fatalf("已终止的成员不对：%v", terminated)
	}

	byName := map[string]SwarmBoardMember{}
	for _, m := range board.Members {
		byName[m.Name] = m
	}
	if byName["beta"].AlertSeverity != SwarmAlertSeverityError {
		t.Fatalf("beta 严重度不对：%+v", byName["beta"])
	}
	if byName["gamma"].AlertSeverity != SwarmAlertSeverityWarning {
		t.Fatalf("gamma 严重度不对：%+v", byName["gamma"])
	}
	if byName["alpha"].AlertSeverity != SwarmAlertSeverityStuck {
		t.Fatalf("alpha stuck 严重度应为 stuck：%+v", byName["alpha"])
	}
	if mergeSwarmSeverity(SwarmAlertSeverityStuck, SwarmAlertSeverityWarning) != SwarmAlertSeverityWarning ||
		mergeSwarmSeverity(SwarmAlertSeverityWarning, SwarmAlertSeverityError) != SwarmAlertSeverityError ||
		mergeSwarmSeverity("", SwarmAlertSeverityStuck) != SwarmAlertSeverityStuck {
		t.Fatal("mergeSwarmSeverity 优先级应为 error > warning > stuck > empty")
	}
	if board.Alerts[4].ConversationID != "c-alpha" || board.Alerts[1].Severity != SwarmAlertSeverityError {
		t.Fatalf("告警解析不对：%+v", board.Alerts)
	}

	zhSub := board.Subtitle("zh-Hans")
	wantZh := "1 工作中 · 1 等待 · 1 出错 · 1 额度用完 · 2 已终止 · 最新消息 21:53"
	if zhSub != wantZh {
		t.Fatalf("zh Subtitle = %q, want %q", zhSub, wantZh)
	}
	enSub := board.Subtitle("en")
	if !strings.Contains(enSub, "1 working") || !strings.Contains(enSub, "1 errored") || !strings.Contains(enSub, "1 out of quota") || !strings.Contains(enSub, "2 ended") || !strings.Contains(enSub, "Latest 21:53") {
		t.Fatalf("en Subtitle = %q", enSub)
	}

	if board.Messages[0].ShortTime != time.Date(2026, 12, 3, 11, 24, 5, 0, time.UTC).Local().Format("01-02 15:04") {
		t.Fatalf("ShortTime = %q", board.Messages[0].ShortTime)
	}
	wantTokens := []SwarmTextToken{
		{Kind: SwarmTokenMention, Text: "@alpha"},
		{Kind: SwarmTokenPlain, Text: " Run "},
		{Kind: SwarmTokenInlineCode, Text: "echo #1 @ignored"},
		{Kind: SwarmTokenPlain, Text: " then check "},
		{Kind: SwarmTokenSeqRef, Text: "#1", Seq: 1},
		{Kind: SwarmTokenPlain, Text: " and #99 with "},
		{Kind: SwarmTokenMention, Text: "@#hub"},
		{Kind: SwarmTokenPlain, Text: " "},
		{Kind: SwarmTokenMention, Text: "@all"},
	}
	if !reflect.DeepEqual(board.Messages[0].Tokens, wantTokens) {
		t.Fatalf("Tokens = %+v\nwant   = %+v", board.Messages[0].Tokens, wantTokens)
	}
	punct := TokenizeSwarmBody("mention @coordinator. ask @node-2.b-", nil)
	wantPunct := []SwarmTextToken{
		{Kind: SwarmTokenPlain, Text: "mention "},
		{Kind: SwarmTokenMention, Text: "@coordinator"},
		{Kind: SwarmTokenPlain, Text: ". ask "},
		{Kind: SwarmTokenMention, Text: "@node-2.b"},
		{Kind: SwarmTokenPlain, Text: "-"},
	}
	if !reflect.DeepEqual(punct, wantPunct) {
		t.Fatalf("punct Tokens = %+v", punct)
	}

	for _, m := range board.Members {
		if m.Terminated && m.AlertSeverity != "" {
			t.Fatalf("已终止成员 %q 不应保留 AlertSeverity=%q", m.Name, m.AlertSeverity)
		}
	}

	choices := board.FilterChoices()
	if len(choices) == 0 || choices[0] != "coord" {
		t.Fatalf("FilterChoices 应将协调者排在首位：%v", choices)
	}
	fallbackBoard := SwarmBoard{
		Messages: ToSwarmBoardMessages([]coreapi.SwarmMessage{
			{Seq: 1, Agent: "alpha", Text: "hi"},
			{Seq: 2, Agent: "beta", Control: &coreapi.SwarmControl{Op: "create", Channel: "hub"}},
		}),
	}
	if got := fallbackBoard.FilterChoices(); !reflect.DeepEqual(got, []string{"alpha", "beta"}) {
		t.Fatalf("空名册 FilterChoices 兜底不对：%v", got)
	}
	if fallbackBoard.Messages[1].Text != "create #hub" {
		t.Fatalf("空正文 Control 消息应由中枢投影标准文本：got=%q", fallbackBoard.Messages[1].Text)
	}
}

func TestBoardShortTimeInViewerZone(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stamp int64
		raw   string
		zone  *time.Location
		want  string
	}{
		{1797250387000, "2026-12-14T12:13:07Z", shanghai, "12-14 20:13"},
		{1797250387000, "", newYork, "12-14 07:13"},
		{1797250387000, "12:13:07", shanghai, "20:13"},
		{0, "2026-07-01T12:13:07.123Z", newYork, "07-01 08:13"},
		{0, "2026-01-01T02:03:04+08:00", newYork, "12-31 13:03"},
		{0, "2026-12-14 20:13:07+08:00", shanghai, "12-14 20:13"},
		{0, "2026-12-14 20:13:07", newYork, "12-14 20:13"},
		{0, "09:15:09", shanghai, "09:15"},
		{0, " 进行中 ", shanghai, "进行中"},
		{0, "", newYork, ""},
	} {
		if got := BoardShortTime(tc.stamp, tc.raw, tc.zone); got != tc.want {
			t.Errorf("%q %d 在 %s 显示 %q，期望 %q", tc.raw, tc.stamp, tc.zone, got, tc.want)
		}
	}
}

func TestSwarmSubtitleUsesPostTimestamp(t *testing.T) {
	const raw = "2026-12-14 12:13:07"
	post := coreapi.SwarmMessage{Seq: 1, Time: raw, Timestamp: 1797250387000}
	control := coreapi.SwarmMessage{Seq: 2, Time: "2026-12-14 12:14:00", Timestamp: 1797250440000, Control: &coreapi.SwarmControl{}}
	zone := time.FixedZone("UTC+8", 8*60*60)
	for _, tc := range []struct {
		name       string
		messages   []coreapi.SwarmMessage
		last, want string
	}{
		{"普通帖子", []coreapi.SwarmMessage{post}, raw, "12-14 20:13"},
		{"末尾是控制消息", []coreapi.SwarmMessage{post, control}, raw, "12-14 20:13"},
		{"只有控制消息", []coreapi.SwarmMessage{control}, control.Time, "12-14 20:14"},
		{"当前页没有最新帖子", []coreapi.SwarmMessage{control}, raw, "12-14 12:13"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			board := SwarmBoard{
				Loaded: true, LastPostTime: tc.last,
				Messages: ToSwarmBoardMessages(tc.messages),
			}
			if got := board.SubtitleIn("zh-Hans", zone); !strings.Contains(got, tc.want) {
				t.Fatalf("最新帖子时间 %q，期望包含 %s", got, tc.want)
			}
		})
	}
}
