package mobile

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

func TestSwarmWatchUnifiedSeqFilterAndLocalization(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })

	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })

	// 建立增量基准，验证后续 swarm 推送走同一条序号且不破坏 state.delta 对齐。
	dc := newDeltaClient(t, c)
	baseSeq := dc.state.Seq

	// 未订阅前调用 swarm 返回 watched=false。
	if page := call[SwarmPage](t, c, "swarm", nil); page.Watched || page.Loaded || page.Messages == nil {
		t.Fatalf("未订阅时快照不对：%+v", page)
	}

	// watch kind="swarm" 订阅看板。
	call[OKReply](t, c, "watch", map[string]any{"kind": "swarm", "on": true})
	l := d.Chat(id)
	until(t, c, changed, func() bool { return took(l, coreapi.MethodConvSwarm) })

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })

	// 看板还没推来：先用对话状态里的成员占位，不给空页。
	l.Push(`{"type":"conv.state","conv":"` + convName + `","swarm":{"title":"协同发布","members":[{"name":"w1","status":"working","conversationId":"conv-w1"}]}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Swarm != nil })
	if page := call[SwarmPage](t, c, "swarm", nil); !page.Watched || page.Loaded || page.Title != "协同发布" || len(page.Lineup.Groups) != 1 {
		t.Fatalf("占位的页面：%+v", page)
	}
	seqBeforePush := c.Seq()
	l.Push(`{"type":"conv.swarm","conv":"` + convName + `","full":true,"id":"sw-1","title":"协同发布","backend":"local",` +
		`"head":12,"boardEpoch":1,"workingCount":1,"alertCount":1,"omitted":10,"total":12,"lastPostTime":"11:00:00",` +
		`"plan":{"goal":{"title":"完成阶段4","line":"中枢看板"},"tasks":{"w1":"单测"}},` +
		`"channels":[{"name":"hub","topic":"中枢"}],` +
		`"alerts":[{"id":"a1","kind":"quota","member":"w1","detail":"429"}],` +
		`"members":[` +
		`{"name":"coordinator","role":"coordinator","kind":"coordinator","model":"opus","status":"waiting","steps":3},` +
		`{"name":"w1","role":"worker","model":"sonnet","status":"working","conversationId":"conv-w1","steps":8,"channels":["hub"]}],` +
		`"messages":[` +
		`{"seq":11,"agent":"coordinator","text":"@all 开始","all":true},` +
		`{"seq":12,"agent":"w1","text":"@#hub 进度","channelMentions":["hub"],"viaChannel":["coordinator"]}]}`)

	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().Loaded })
	if c.Seq() <= seqBeforePush {
		t.Fatalf("conv.swarm 推送应递增统一序号：before=%d after=%d", seqBeforePush, c.Seq())
	}

	// state.delta 仍按旧 baseSeq + cursor 正常增量对齐，不误回退全量。
	delta := dc.pull(t, c)
	if delta.Full {
		t.Fatalf("swarm 推送不应破坏 state.delta 增量基准：%+v", delta)
	}
	if delta.Seq <= baseSeq {
		t.Fatalf("delta.Seq=%d 应大于 baseSeq=%d", delta.Seq, baseSeq)
	}

	// 中文界面取看板快照（活跃成员按工作中→等待排序，w1 在前，带告警严重度与展示状态、顶栏副摘要、正文词法切分与短时间）。
	assertSwarmZhPage(t, call[SwarmPage](t, c, "swarm", nil))

	// 按成员筛选。
	filtered := call[SwarmPage](t, c, "swarm", map[string]string{"member": "w1"})
	if filtered.MemberFilter != "w1" || len(filtered.Messages) != 2 {
		t.Fatalf("按 w1 筛选应保留 #11(@all) 与 #12(自发)：%+v", filtered.Messages)
	}
	filteredGhost := call[SwarmPage](t, c, "swarm", map[string]string{"member": "ghost"})
	if len(filteredGhost.Messages) != 1 || filteredGhost.Messages[0].Seq != 11 {
		t.Fatalf("按 ghost 筛选应只保留 @all：%+v", filteredGhost.Messages)
	}

	// 切英文界面再取，文案切为英文。
	i18n.SetLocaleFunc(func() string { return "en" })
	assertSwarmEnPage(t, call[SwarmPage](t, c, "swarm", nil))

	// 多机远端不支持说明（中英文）。
	l.Push(`{"type":"conv.swarm","conv":"` + convName + `","full":true,"id":"sw-remote","backend":"remote-box","remoteUnsupported":true,"members":[]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().RemoteUnsupported })
	enRemote := call[SwarmPage](t, c, "swarm", nil)
	if !enRemote.RemoteUnsupported || !strings.Contains(enRemote.RemoteNotice, "remote-box") || enRemote.Messages == nil {
		t.Fatalf("英文多机不支持提示不对：%+v", enRemote)
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	zhRemote := call[SwarmPage](t, c, "swarm", nil)
	if !strings.Contains(zhRemote.RemoteNotice, "remote-box") || !strings.Contains(zhRemote.RemoteNotice, "只能查看本机") {
		t.Fatalf("中文多机不支持提示不对：%+v", zhRemote)
	}

	// 退订。
	call[OKReply](t, c, "watch", map[string]any{"kind": "swarm", "on": false})
	until(t, c, changed, func() bool { return !c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().Watched })

	// conv.state.swarm 缺 members 时 state.delta 下发仍保证 members 为 []（界面按数组解码）。
	l.Push(`{"type":"conv.state","conv":"` + convName + `","swarm":{"title":"远端","remoteUnsupported":true,"backend":"cloud"}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Swarm != nil })
	rawState := c.Call("state.delta", []byte(`{"since":0}`))
	if !strings.Contains(string(rawState), `"members":[]`) {
		t.Fatalf("Chat.Swarm.Members 应序列化为空数组以兼容旧端：%s", rawState)
	}
}

func assertSwarmZhPage(t *testing.T, page SwarmPage) {
	t.Helper()
	if !page.Watched || !page.Loaded || page.Rev != 1 || page.Title != "协同发布" || page.Omitted != 10 || page.Total != 12 {
		t.Fatalf("中文看板快照不对：%+v", page)
	}
	coord := page.Lineup.Coordinator
	if coord == nil || coord.Name != "coordinator" || coord.Identity != "协调者" || len(page.Lineup.Groups) != 1 {
		t.Fatalf("中文成员分组不对：%+v", page.Lineup)
	}
	if m := page.Lineup.Groups[0].Members; len(m) != 1 || m[0].Name != "w1" || m[0].Alert != "额度用完" || m[0].AlertSeverity != "warning" {
		t.Fatalf("中文成员文案不对：%+v", m)
	}
	if !strings.Contains(page.Subtitle, "1 额度用完") || !strings.Contains(page.Subtitle, "1 等待") || !strings.Contains(page.Subtitle, "11:00") {
		t.Fatalf("中文顶栏副摘要不对：%q", page.Subtitle)
	}
	if len(page.Alerts) != 1 || !strings.Contains(page.Alerts[0].Text, "w1") || !strings.Contains(page.Alerts[0].Text, "额度") ||
		page.Alerts[0].Severity != "warning" || page.Alerts[0].ConversationID != "conv-w1" {
		t.Fatalf("中文告警文案/严重度/会话号不对：%+v", page.Alerts)
	}
	if len(page.VisibleChannels) != 1 || page.VisibleChannels[0].Name != "hub" {
		t.Fatalf("可见频道不对：%+v", page.VisibleChannels)
	}
	if len(page.Messages) != 2 || len(page.Messages[0].Tokens) < 2 || page.Messages[0].Tokens[0].Kind != "mention" || page.Messages[0].Tokens[0].Text != "@all" {
		t.Fatalf("消息正文词法切分不对：%+v", page.Messages)
	}
}

func assertSwarmEnPage(t *testing.T, enPage SwarmPage) {
	t.Helper()
	if enPage.Lineup.Groups[0].Members[0].Alert != "Out of quota" || enPage.Lineup.Coordinator.Identity != "Coordinator" ||
		!strings.Contains(enPage.Alerts[0].Text, "quota") || !strings.Contains(enPage.Subtitle, "out of quota") {
		t.Fatalf("英文文案不对：lineup=%+v alerts=%+v subtitle=%q", enPage.Lineup, enPage.Alerts, enPage.Subtitle)
	}
}

func TestSwarmEarlierPaginationLocateAndStale(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var mu sync.Mutex
	var earlierCalls []hubtest.Call
	var watchCalls []hubtest.Call
	var nextEarlier json.RawMessage

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			switch req.Method {
			case "conv.open":
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			case coreapi.MethodConvSwarm:
				mu.Lock()
				watchCalls = append(watchCalls, req)
				mu.Unlock()
			case coreapi.MethodConvSwarmEarlier:
				mu.Lock()
				earlierCalls = append(earlierCalls, req)
				res := nextEarlier
				mu.Unlock()
				return res, nil
			}
			return nil, nil
		})
	}

	id := addDevice(t, c, d)
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening && ch.Conv != nil })

	call[OKReply](t, c, "watch", map[string]any{"kind": "swarm", "on": true})
	until(t, c, changed, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(watchCalls) == 1
	})

	convName := ""
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	d.Chat(id).Push(`{"type":"conv.swarm","conv":"` + convName + `","full":true,"id":"sw-2","head":20,"boardEpoch":1,"omitted":18,"total":20,"members":[],` +
		`"messages":[{"seq":19,"agent":"coordinator","text":"p19"},{"seq":20,"agent":"w1","text":"see #6"}]}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.SwarmBoard().Loaded })

	// 1. locate_seq 命中已加载帖（#20）：不发 conv.swarm_earlier。
	loc := call[SwarmEarlierReply](t, c, "swarm.earlier", map[string]any{"locate_seq": 20})
	if !loc.Located || !loc.Found || loc.LocateSeq != 20 || loc.LocateIndex != 1 {
		t.Fatalf("已加载定位不对：%+v", loc)
	}
	mu.Lock()
	if len(earlierCalls) != 0 {
		mu.Unlock()
		t.Fatalf("已加载定位不应发请求：%v", earlierCalls)
	}
	mu.Unlock()

	// 2. locate_seq 落在省略区间（#6）：自动发 conv.swarm_earlier 并合并到看板。
	mu.Lock()
	nextEarlier = json.RawMessage(`{"messages":[{"seq":6,"agent":"coordinator","text":"p6"},{"seq":18,"agent":"w1","text":"p18"}],"omitted":5,"total":20,"boardEpoch":1}`)
	mu.Unlock()
	loc = call[SwarmEarlierReply](t, c, "swarm.earlier", map[string]any{"locate_seq": 6})
	if !loc.Located || !loc.Found || loc.LocateSeq != 6 || loc.LocateIndex != 0 || loc.Omitted != 5 {
		t.Fatalf("省略区间定位不对：%+v", loc)
	}
	gotSeqs := make([]int, len(loc.Board.Messages))
	for i, m := range loc.Board.Messages {
		gotSeqs[i] = m.Seq
	}
	if !reflect.DeepEqual(gotSeqs, []int{6, 18, 19, 20}) {
		t.Fatalf("合并后看板帖子不对：%v", gotSeqs)
	}

	// 3. 分页模式（before_seq + limit）。
	mu.Lock()
	nextEarlier = json.RawMessage(`{"messages":[{"seq":4,"agent":"w1","text":"p4"},{"seq":5,"agent":"w1","text":"p5"}],"omitted":3,"total":20,"boardEpoch":1}`)
	mu.Unlock()
	paged := call[SwarmEarlierReply](t, c, "swarm.earlier", map[string]any{"before_seq": 6, "limit": 2})
	if paged.Located || paged.Omitted != 3 || paged.Board.Omitted != 3 || len(paged.Board.Messages) != 6 {
		t.Fatalf("分页拉取结果不对：%+v", paged)
	}

	// 4. stale 响应自动触发 conv.swarm {watch: true} 重拉全量。
	mu.Lock()
	nextEarlier = json.RawMessage(`{"messages":[],"omitted":0,"total":4,"boardEpoch":2,"stale":true}`)
	mu.Unlock()
	staleRep := call[SwarmEarlierReply](t, c, "swarm.earlier", map[string]any{"before_seq": 4, "limit": 2})
	if !staleRep.Stale {
		t.Fatalf("预期返回 stale=true：%+v", staleRep)
	}
	mu.Lock()
	gotWatchCount := len(watchCalls)
	mu.Unlock()
	if gotWatchCount != 2 {
		t.Fatalf("stale 后应重新发一次 conv.swarm watch:true，got %d 次", gotWatchCount)
	}
}
