package conv

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func (h *harness) swarmPushes(client int) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, m := range h.client(client).other {
		if m["type"] == coreapi.EventConvSwarm {
			out = append(out, m)
		}
	}
	return out
}

func decodeSwarmPush(t *testing.T, m map[string]any) coreapi.SwarmPush {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var p coreapi.SwarmPush
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("unmarshal SwarmPush: %v (%s)", err, string(b))
	}
	return p
}

func buildBoardLines(startSeq, endSeq int) string {
	var b strings.Builder
	for seq := startSeq; seq <= endSeq; seq++ {
		agent := "coordinator"
		text := fmt.Sprintf("@alpha task #%d", seq)
		kind := "brief"
		if seq%2 == 0 {
			agent = "alpha"
			text = fmt.Sprintf("@all done #%d", seq-1)
			kind = ""
		}
		fmt.Fprintf(&b, `{"seq":%d,"agent":%q,"text":%q,"time":"2026-11-30 12:%02d:%02d","kind":%q}`+"\n",
			seq, agent, text, (seq/60)%60, seq%60, kind)
	}
	return b.String()
}

func appendFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func assertInitialSwarmSnapshot(t *testing.T, first coreapi.SwarmPush, sid, alphaID string) {
	t.Helper()
	if !first.Full || first.ID != sid || first.Title != "Board Protocol" || first.Backend != "local" {
		t.Fatalf("首推元信息不对：%+v", first)
	}
	if first.Total != 235 || first.Omitted != 35 || len(first.Messages) != 200 || first.Head != 235 || first.BoardEpoch != 1 {
		t.Fatalf("首推分页窗口不对：total=%d omitted=%d len=%d head=%d epoch=%d",
			first.Total, first.Omitted, len(first.Messages), first.Head, first.BoardEpoch)
	}
	if first.Messages[0].Seq != 36 || first.Messages[199].Seq != 235 {
		t.Fatalf("首推起止序号不对：%d..%d", first.Messages[0].Seq, first.Messages[199].Seq)
	}
	if first.LastPostTime == "" || first.Plan == nil || first.Plan.Goal == nil || first.Plan.Goal.Title != "Ship Watch" {
		t.Fatalf("首推 lastPostTime 或 plan 缺失：lastPostTime=%q plan=%+v", first.LastPostTime, first.Plan)
	}
	if len(first.Messages[0].SeqRefs) == 0 || !first.Messages[0].All {
		t.Fatalf("帖子 36 应保留 all 与 seqRefs：%+v", first.Messages[0])
	}
	if len(first.Messages[1].Mentions) != 1 || first.Messages[1].Mentions[0] != "alpha" || first.Messages[1].Kind != "brief" {
		t.Fatalf("帖子 37 应保留 mentions 与 kind：%+v", first.Messages[1])
	}
	var alpha *coreapi.SwarmBoardMember
	for i := range first.Members {
		if first.Members[i].Name == "alpha" {
			alpha = &first.Members[i]
		}
	}
	if alpha == nil || alpha.Steps != 1 || alpha.Activity == "" || alpha.Posts == 0 || alpha.Unread != 5 || alpha.ConversationID != alphaID {
		t.Fatalf("alpha 快变成员字段不对：%+v", alpha)
	}
}

func TestConvSwarmWatchSnapshotTruncates200AndDeltaAppend(t *testing.T) {
	agyDir := t.TempDir()
	const (
		sid     = "91111111-1111-1111-1111-111111111111"
		alphaID = "92222222-2222-2222-2222-222222222222"
	)
	swarmDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "swarm")
	boardPath := filepath.Join(swarmDir, "board.jsonl")
	planPath := filepath.Join(swarmDir, "plan.json")
	alphaTranscript := filepath.Join(agyDir, "brain", alphaID, ".system_generated", "logs", "transcript.jsonl")

	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+sid+`"}`)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "members.json"), `{
		"title": "Board Protocol",
		"members": {
			"coordinator": {"conversation_id":"`+sid+`","role":"coordinator","model":"gemini-4-pro","wake_mode":"mentions","last_read_seq":235},
			"alpha": {"conversation_id":"`+alphaID+`","role":"worker","model":"gemini-4-neon-high","wake_mode":"working","last_read_seq":230}
		}
	}`)
	writeSwarmFixtureFile(t, boardPath, buildBoardLines(1, 235))
	writeSwarmFixtureFile(t, planPath, `{"goal":{"title":"Ship Watch","line":"Protocol layer"},"tasks":{"alpha":"Implement watcher"}}`)
	writeSwarmFixtureFile(t, alphaTranscript, `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"RUNNING","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Run tests\""}}]}`+"\n")

	reader := agystore.NewSwarmReader(nil)
	polled := make(chan struct{}, 128)
	h := newAgyHarness(t, func(d *Deps) {
		d.SwarmWatchPoll = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			snap := reader.Read(agyDir, session)
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")

	// 1. 首次订阅：同步推全量（截断为最新 200 条，omitted=35，保留已解析提及和引用与快变字段）
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	pushes := h.swarmPushes(1)
	if len(pushes) != 1 {
		t.Fatalf("首次订阅应收到 1 条 conv.swarm，实际 %d", len(pushes))
	}
	assertInitialSwarmSnapshot(t, decodeSwarmPush(t, pushes[0]), sid, alphaID)

	// 2. 追加 2 条新帖 -> 推增量（full: false，仅带新增 2 条，omitted 保持 35）
	appendFile(t, boardPath, buildBoardLines(236, 237))
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) >= 2
	}, "追加 2 条新帖后收到增量推送")
	pushes = h.swarmPushes(1)
	delta := decodeSwarmPush(t, pushes[len(pushes)-1])
	if delta.Full || len(delta.Messages) != 2 || delta.Messages[0].Seq != 236 || delta.Messages[1].Seq != 237 || delta.Total != 237 || delta.Omitted != 35 {
		t.Fatalf("追加新帖增量推送不对：%+v", delta)
	}

	// 3. 仅修改 plan.json（无新帖）-> 推增量且省略 messages 字段
	beforePlanCount := len(h.swarmPushes(1))
	writeSwarmFixtureFile(t, planPath, `{"goal":{"title":"Updated Goal","line":"Phase 2"},"tasks":{"alpha":"Verify"}}`)
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforePlanCount
	}, "plan.json 变更后收到增量推送")
	pushes = h.swarmPushes(1)
	planRaw := pushes[len(pushes)-1]
	if _, hasMessages := planRaw["messages"]; hasMessages {
		t.Fatalf("无新帖的增量推送应省略 messages 字段：%v", planRaw)
	}
	planDelta := decodeSwarmPush(t, planRaw)
	if planDelta.Full || planDelta.Plan == nil || planDelta.Plan.Goal.Title != "Updated Goal" {
		t.Fatalf("plan 增量不对：%+v", planDelta)
	}

	// 4. 追加控制消息 -> 退回全量推送（full: true）
	beforeCtrlCount := len(h.swarmPushes(1))
	appendFile(t, boardPath, `{"seq":238,"agent":"coordinator","text":"created channel design","time":"2026-11-30 12:10:00","control":{"op":"create","channel":"design","topic":"Architecture"}}`+"\n")
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforeCtrlCount
	}, "追加控制消息后退回全量推送")
	pushes = h.swarmPushes(1)
	ctrlPush := decodeSwarmPush(t, pushes[len(pushes)-1])
	if !ctrlPush.Full || ctrlPush.Total != 238 || ctrlPush.Omitted != 38 || len(ctrlPush.Messages) != 200 || len(ctrlPush.Channels) == 0 || ctrlPush.Channels[0].Name != "design" {
		t.Fatalf("控制消息应触发全量推送并带 channels：%+v", ctrlPush)
	}

	// 5. 文件重写/截断 -> boardEpoch 变化，退回全量推送
	beforeRewriteCount := len(h.swarmPushes(1))
	writeSwarmFixtureFile(t, boardPath, buildBoardLines(1, 3))
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforeRewriteCount
	}, "board.jsonl 重写后退回全量推送")
	pushes = h.swarmPushes(1)
	rewritten := decodeSwarmPush(t, pushes[len(pushes)-1])
	if !rewritten.Full || rewritten.BoardEpoch <= ctrlPush.BoardEpoch || rewritten.Total != 3 || rewritten.Omitted != 0 || len(rewritten.Messages) != 3 {
		t.Fatalf("文件重写后应退回全量且 epoch 递增：prevEpoch=%d got=%+v", ctrlPush.BoardEpoch, rewritten)
	}
}

func TestConvSwarmWatchMultiClientUnwatchAndDisconnect(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "93333333-3333-3333-3333-333333333333"
	swarmDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "swarm")
	boardPath := filepath.Join(swarmDir, "board.jsonl")
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+sid+`"}`)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "members.json"), `{"title":"Multi","members":{"coordinator":{"conversation_id":"`+sid+`","role":"coordinator","wake_mode":"mentions"}}}`)
	writeSwarmFixtureFile(t, boardPath, buildBoardLines(1, 2))

	reader := agystore.NewSwarmReader(nil)
	polled := make(chan struct{}, 128)
	h := newAgyHarness(t, func(d *Deps) {
		d.SwarmWatchPoll = 5 * time.Millisecond
		d.SwarmPoll = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			snap := reader.Read(agyDir, session)
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": sid, "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")

	// 客户端 1 订阅 -> 收全量
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	if len(h.swarmPushes(1)) != 1 {
		t.Fatalf("客户端 1 应收到 1 条首推，实际 %d", len(h.swarmPushes(1)))
	}
	// 客户端 2 订阅 -> 客户端 2 收全量，客户端 1 不重复收
	h.call(2, "conv.swarm", map[string]any{"conv": "b", "watch": true})
	if len(h.swarmPushes(2)) != 1 || len(h.swarmPushes(1)) != 1 {
		t.Fatalf("客户端 2 首推不应打扰客户端 1：c1=%d c2=%d", len(h.swarmPushes(1)), len(h.swarmPushes(2)))
	}

	// 追加帖子 -> 两个客户端都收到增量
	appendFile(t, boardPath, buildBoardLines(3, 3))
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) >= 2 && len(h.swarmPushes(2)) >= 2
	}, "两客户端同时收到增量")

	// 客户端 1 取消订阅 -> 追加帖子只推给客户端 2
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": false})
	c1Count := len(h.swarmPushes(1))
	c2Count := len(h.swarmPushes(2))
	appendFile(t, boardPath, buildBoardLines(4, 4))
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(2)) > c2Count
	}, "仅客户端 2 收到新帖")
	if len(h.swarmPushes(1)) != c1Count {
		t.Fatalf("客户端 1 取消订阅后不应再收到推送：%d -> %d", c1Count, len(h.swarmPushes(1)))
	}

	// 客户端 2 断开连接，客户端 1 放开对话 -> 轮询完全停止
	h.m.Gone(2)
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	c.bg.Wait()
	v, _ := c.Call(func() (any, error) {
		return len(c.swarmWatch.watchers) == 0 && c.swarmWatch.timer == nil && !c.swarmWatch.reading, nil
	})
	if v != true {
		t.Fatal("所有客户端放开/断开后，swarm 订阅与轮询应完全停掉")
	}
}

func TestConvSwarmWatchRemoteUnsupportedAndCorruptStale(t *testing.T) {
	// 1. 多机远端不支持
	remoteDir := t.TempDir()
	const remoteSID = "94444444-4444-4444-4444-444444444444"
	writeSwarmFixtureFile(t, filepath.Join(remoteDir, "brain", remoteSID, ".system_generated", "swarm", "swarm.json"),
		`{"version":1,"backend":"remote-cluster","swarm_id":"`+remoteSID+`"}`)
	remoteReader := agystore.NewSwarmReader(nil)
	hr := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot { return remoteReader.Read(remoteDir, session) }
	})
	hr.call(1, "conv.open", map[string]any{"conv": "a", "session": remoteSID, "cwd": "/w", "harness": "agy"})
	hr.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	rp := decodeSwarmPush(t, hr.swarmPushes(1)[0])
	if !rp.Full || !rp.RemoteUnsupported || rp.Backend != "remote-cluster" {
		t.Fatalf("远端 swarm 推送不对：%+v", rp)
	}

	// 2. 损坏落盘保留上一份良好快照并带 readError / stale，恢复后自动清除
	localDir := t.TempDir()
	const localSID = "95555555-5555-5555-5555-555555555555"
	swarmDir := filepath.Join(localDir, "brain", localSID, ".system_generated", "swarm")
	membersPath := filepath.Join(swarmDir, "members.json")
	validMembers := `{"title":"Healthy","members":{"coordinator":{"conversation_id":"` + localSID + `","role":"coordinator","wake_mode":"mentions"}}}`
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+localSID+`"}`)
	writeSwarmFixtureFile(t, membersPath, validMembers)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "board.jsonl"), buildBoardLines(1, 2))

	localReader := agystore.NewSwarmReader(nil)
	polled := make(chan struct{}, 128)
	hl := newAgyHarness(t, func(d *Deps) {
		d.SwarmWatchPoll = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			snap := localReader.Read(localDir, session)
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})
	hl.call(1, "conv.open", map[string]any{"conv": "a", "session": localSID, "cwd": "/w", "harness": "agy"})
	c := hl.conv(1, "a")
	hl.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})

	// 损坏 members.json -> 保留上一份成员与帖子总数，推送 readError + stale
	writeSwarmFixtureFile(t, membersPath, "{corrupt json")
	waitForCondition(t, polled, func() bool {
		hl.settle(c)
		ps := hl.swarmPushes(1)
		if len(ps) < 2 {
			return false
		}
		last := decodeSwarmPush(t, ps[len(ps)-1])
		return last.Stale && last.ReadError != ""
	}, "损坏落盘后收到 stale 与 readError 推送")

	ps := hl.swarmPushes(1)
	stalePush := decodeSwarmPush(t, ps[len(ps)-1])
	if stalePush.Title != "Healthy" || stalePush.Total != 2 || len(stalePush.Members) != 1 {
		t.Fatalf("损坏落盘未保留上一份快照：%+v", stalePush)
	}

	// 修复 members.json -> 清除 stale 与 readError
	writeSwarmFixtureFile(t, membersPath, validMembers)
	waitForCondition(t, polled, func() bool {
		hl.settle(c)
		ps := hl.swarmPushes(1)
		last := decodeSwarmPush(t, ps[len(ps)-1])
		return !last.Stale && last.ReadError == ""
	}, "修复落盘后清除 stale 与 readError")
}

func TestConvSwarmEarlierPaginationAndFromSeqAndStale(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "96666666-6666-6666-6666-666666666666"
	swarmDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "swarm")
	boardPath := filepath.Join(swarmDir, "board.jsonl")
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+sid+`"}`)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "members.json"), `{"title":"Big Board","members":{"coordinator":{"conversation_id":"`+sid+`","role":"coordinator"}}}`)
	writeSwarmFixtureFile(t, boardPath, buildBoardLines(1, 600))

	reader := agystore.NewSwarmReader(nil)
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot { return reader.Read(agyDir, session) }
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})

	callEarlier := func(params map[string]any) coreapi.SwarmEarlier {
		t.Helper()
		params["conv"] = "a"
		rawRes := h.call(1, "conv.swarm_earlier", params)
		b, err := json.Marshal(rawRes)
		if err != nil {
			t.Fatal(err)
		}
		var out coreapi.SwarmEarlier
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. 缺 beforeSeq 报错
	if err := callConvErr(t, h, "conv.swarm_earlier", map[string]any{"conv": "a"}); err == nil {
		t.Fatal("缺 beforeSeq 应报错")
	}

	// 2. 默认分页 limit=200
	p1 := callEarlier(map[string]any{"beforeSeq": 401})
	if len(p1.Messages) != 200 || p1.Messages[0].Seq != 201 || p1.Messages[199].Seq != 400 || p1.Omitted != 200 || p1.Total != 600 || p1.BoardEpoch != 1 || p1.Stale {
		t.Fatalf("默认分页结果不对：len=%d range=%d..%d omitted=%d total=%d epoch=%d stale=%v",
			len(p1.Messages), p1.Messages[0].Seq, p1.Messages[len(p1.Messages)-1].Seq, p1.Omitted, p1.Total, p1.BoardEpoch, p1.Stale)
	}

	// 3. 自定义 limit=50 与超上限 limit=9999（截顶到 500）
	p2 := callEarlier(map[string]any{"beforeSeq": 201, "limit": 50})
	if len(p2.Messages) != 50 || p2.Messages[0].Seq != 151 || p2.Messages[49].Seq != 200 || p2.Omitted != 150 {
		t.Fatalf("limit=50 结果不对：len=%d omitted=%d", len(p2.Messages), p2.Omitted)
	}
	p3 := callEarlier(map[string]any{"beforeSeq": 601, "limit": 9999})
	if len(p3.Messages) != 500 || p3.Messages[0].Seq != 101 || p3.Messages[499].Seq != 600 || p3.Omitted != 100 {
		t.Fatalf("limit=9999 应截顶到 500：len=%d omitted=%d", len(p3.Messages), p3.Omitted)
	}

	// 4. fromSeq 一次拉取跨 >200 条的定位区间 [120, 401)
	p4 := callEarlier(map[string]any{"beforeSeq": 401, "fromSeq": 120})
	if len(p4.Messages) != 281 || p4.Messages[0].Seq != 120 || p4.Messages[280].Seq != 400 || p4.Omitted != 119 || p4.Total != 600 {
		t.Fatalf("fromSeq 区间拉取不对：len=%d first=%d last=%d omitted=%d",
			len(p4.Messages), p4.Messages[0].Seq, p4.Messages[len(p4.Messages)-1].Seq, p4.Omitted)
	}

	// 5. 传入过期 boardEpoch（落盘已重写）时返回 stale: true
	writeSwarmFixtureFile(t, boardPath, buildBoardLines(1, 5))
	p5 := callEarlier(map[string]any{"beforeSeq": 5, "boardEpoch": p1.BoardEpoch})
	if !p5.Stale || p5.BoardEpoch <= p1.BoardEpoch || p5.Total != 5 || len(p5.Messages) != 4 {
		t.Fatalf("boardEpoch 失配应标记 stale：%+v", p5)
	}
}

func TestConvSubagentRecognizesSwarmMemberAndRejectsNonRoster(t *testing.T) {
	const (
		sid        = "97777777-7777-7777-7777-777777777777"
		alphaID    = "98888888-8888-8888-8888-888888888888"
		betaID     = "99999999-9999-9999-9999-999999999999"
		intruderID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	)

	var mu sync.Mutex
	snap := &agystore.SwarmSnapshot{
		SessionID:    sid,
		SwarmID:      sid,
		Title:        "Member Watch",
		Backend:      "local",
		WorkingCount: 1,
		Plan: &agystore.SwarmPlan{
			Tasks: map[string]string{"alpha": "Build watch API"},
		},
		Members: []agystore.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Model: "gemini-4-pro", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Model: "gemini-4-neon-high", Status: "working", ConversationID: alphaID},
			{Name: "beta", Role: "worker", Model: "gemini-4-flash", Status: "killed", Killed: true, ConversationID: betaID},
		},
	}

	subDone := make(chan struct{}, 16)
	fake := &fakeSubagent{
		reply: func(_ int, req SubagentRequest) (SubagentResult, error) {
			defer func() {
				select {
				case subDone <- struct{}{}:
				default:
				}
			}()
			return SubagentResult{
				File:   "/tmp/" + req.AgentID + ".jsonl",
				Meta:   SubagentMeta{AgentID: req.AgentID},
				Offset: 120,
				Line:   2,
				IdleMs: 5000,
				Events: []SubagentEvent{promptEvent, reportEvent},
			}, nil
		},
	}

	h := newAgyHarness(t, func(d *Deps) {
		d.Subagent = fake.run
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)
	fastPace(c)

	// 1. 拒绝不在本对话 swarm 名册里的任意会话号，且绝不调用 Deps.Subagent
	if err := callConvErr(t, h, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": intruderID, "watch": true}); err == nil {
		t.Fatal("非本对话名册的会话号必须被拒绝")
	}
	if fake.count() != 0 {
		t.Fatalf("被拒绝的会话号不应触发 Deps.Subagent，实际调用 %d 次", fake.count())
	}

	// 2. 命中本对话名册成员 alpha：用成员会话号增量读取，并补齐 Description（含任务）、AgentType、Model
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": alphaID, "watch": true})
	waitForCondition(t, subDone, func() bool {
		h.settle(c)
		_, last := h.subagentView(1, alphaID)
		return last != nil && last["loaded"] == true
	}, "alpha 子代理加载完成")

	callReq := fake.call(0)
	if callReq.ToolUse != alphaID || callReq.AgentID != alphaID || len(callReq.Sessions) == 0 || callReq.Sessions[0] != sid {
		t.Fatalf("传给 Deps.Subagent 的请求不对：%+v", callReq)
	}
	items, last := h.subagentView(1, alphaID)
	if len(items) == 0 || last["state"] != "running" {
		t.Fatalf("alpha 状态或条目不对：items=%d state=%v", len(items), last["state"])
	}
	meta, _ := last["meta"].(map[string]any)
	if meta["description"] != "alpha · Build watch API" || meta["agent_type"] != "worker" || meta["model"] != "gemini-4-neon-high" || meta["agent_id"] != alphaID {
		t.Fatalf("alpha meta 未从名册补齐：%v", meta)
	}

	// 3. 命中无任务的已终止成员 beta：Description 仅用成员名，State 为 stopped
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": betaID, "watch": true})
	waitForCondition(t, subDone, func() bool {
		h.settle(c)
		_, last := h.subagentView(1, betaID)
		return last != nil && last["loaded"] == true
	}, "beta 子代理加载完成")
	_, betaLast := h.subagentView(1, betaID)
	betaMeta, _ := betaLast["meta"].(map[string]any)
	if betaMeta["description"] != "beta" || betaMeta["agent_type"] != "worker" || betaMeta["model"] != "gemini-4-flash" {
		t.Fatalf("beta meta 不对：%v", betaMeta)
	}
	if betaLast["state"] != "stopped" || betaLast["outcome"] != "stopped" {
		t.Fatalf("beta 已终止状态不对：state=%v outcome=%v", betaLast["state"], betaLast["outcome"])
	}

	// 4. 非 agy（Claude Code）对话传入任意会话号也必须被拒绝
	hc := newHarness(t)
	fakeClaude := &fakeSubagent{reply: fake.reply}
	hc.m.deps.Subagent = fakeClaude.run
	hc.call(1, "conv.open", map[string]any{"conv": "c", "cwd": "/w", "session": "s1"})
	if err := callConvErr(t, hc, "conv.subagent", map[string]any{"conv": "c", "tool_use_id": intruderID, "watch": true}); err == nil {
		t.Fatal("Claude Code 对话传入任意 UUID 应被拒绝")
	}
	if fakeClaude.count() != 0 {
		t.Fatalf("Claude Code 对话被拒绝的 UUID 不应调用 Deps.Subagent，实际调用 %d 次", fakeClaude.count())
	}
}

// swarm 成员页：指令取消息板上交给它的那一帖（成员记录里第一条是唤醒通知），状态照看板：
// 等着被唤醒时是 waiting，干活时是 running，看板状态另放在 swarm_status 里。
func TestConvSwarmMemberPageUsesBriefAndBoardStatus(t *testing.T) {
	const (
		sid     = "9b777777-7777-7777-7777-777777777777"
		alphaID = "9b888888-8888-8888-8888-888888888888"
	)
	wake := SubagentEvent{
		Type:   "user",
		Prompt: true,
		Message: transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "[swarm] new board message #1"}}},
		},
	}
	var mu sync.Mutex
	alphaStatus := "waiting"
	read := make(chan struct{}, 16)
	h := newAgyHarness(t, func(d *Deps) {
		d.SwarmPoll = time.Hour
		d.SwarmIdlePoll = time.Hour
		d.Subagent = (&fakeSubagent{reply: func(_ int, req SubagentRequest) (SubagentResult, error) {
			defer func() {
				select {
				case read <- struct{}{}:
				default:
				}
			}()
			return SubagentResult{
				File:   "/tmp/" + req.AgentID + ".jsonl",
				Meta:   SubagentMeta{AgentID: req.AgentID},
				Offset: 120,
				Line:   2,
				IdleMs: 5000,
				Events: []SubagentEvent{wake, reportEvent},
			}, nil
		}}).run
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			working := 0
			if alphaStatus == "working" {
				working = 1
			}
			return &agystore.SwarmSnapshot{
				SessionID:    sid,
				WorkingCount: working,
				Members: []agystore.SwarmMemberDetail{
					{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
					{Name: "alpha", Role: "worker", Status: alphaStatus, ConversationID: alphaID},
				},
				Messages: []agystore.SwarmMessage{
					{Seq: 1, Agent: "coordinator", Kind: "brief", Text: "@alpha Build the watch API", Mentions: []string{"alpha"}},
					{Seq: 2, Agent: "alpha", Text: "@coordinator [done]", Mentions: []string{"coordinator"}},
				},
			}
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)

	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": alphaID, "watch": true})
	<-read
	// 读完的结果排回对话的 goroutine 后 reading 才放下：等到它放下，推送就已经发出
	for done := false; !done; runtime.Gosched() {
		v, _ := c.Call(func() (any, error) {
			l := c.subagents.logs[alphaID]
			return l != nil && !l.reading && l.t.loaded, nil
		})
		done = v == true
	}
	h.settle(c)
	_, last := h.subagentView(1, alphaID)
	if last["prompt"] != "Build the watch API" {
		t.Fatalf("指令应取交办帖的正文，不是唤醒通知：%q", last["prompt"])
	}
	if last["state"] != "waiting" || last["swarm_status"] != "waiting" || last["running"] != false {
		t.Fatalf("等着被唤醒的成员状态不对：state=%v swarm_status=%v running=%v", last["state"], last["swarm_status"], last["running"])
	}

	mu.Lock()
	alphaStatus = "working"
	mu.Unlock()
	_, _ = c.Call(func() (any, error) { c.refreshSwarm(); return nil, nil })
	h.settle(c)
	_, last = h.subagentView(1, alphaID)
	if last["state"] != "running" || last["swarm_status"] != "working" || last["prompt"] != "Build the watch API" {
		t.Fatalf("干活的成员状态不对：state=%v swarm_status=%v prompt=%q", last["state"], last["swarm_status"], last["prompt"])
	}
}
