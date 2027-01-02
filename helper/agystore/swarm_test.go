package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSwarmReaderFixtureSample(t *testing.T) {
	const (
		coordID = "59484fb8-e546-44ff-bcc3-b24e1c5cbf57"
		alphaID = "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f"
		betaID  = "053cc6a0-0011-482d-8186-067e768c00e8"
	)
	agyDir := filepath.Join("testdata", "swarm_sample")
	r := NewSwarmReaderWithCache(nil, func() time.Time { return time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC) })
	snap := r.Read(agyDir, coordID)
	if snap == nil {
		t.Fatal("Read(testdata/swarm_sample) = nil")
	}
	assertFixtureHeaderAndMembers(t, snap, alphaID, betaID)
	assertFixtureMessages(t, snap)
	assertFixturePlanAndState(t, snap, alphaID)
}

func assertFixtureHeaderAndMembers(t *testing.T, snap *SwarmSnapshot, alphaID, betaID string) {
	t.Helper()
	if snap.Title != "Sample Swarm" || snap.Backend != "local" || snap.RemoteUnsupported || snap.Stale || snap.ReadError != "" {
		t.Fatalf("unexpected header: title=%q backend=%q remote=%v stale=%v err=%q",
			snap.Title, snap.Backend, snap.RemoteUnsupported, snap.Stale, snap.ReadError)
	}
	if snap.Head != 4 || len(snap.Messages) != 4 || snap.WorkingCount != 0 || snap.AlertCount != 0 {
		t.Fatalf("head=%d len=%d working=%d alerts=%d", snap.Head, len(snap.Messages), snap.WorkingCount, snap.AlertCount)
	}
	if len(snap.Members) != 3 || snap.Members[0].Name != "coordinator" || snap.Members[1].Name != "alpha" || snap.Members[2].Name != "beta" {
		t.Fatalf("unexpected members: %+v", snap.Members)
	}
	coord, alpha, beta := snap.Members[0], snap.Members[1], snap.Members[2]
	if coord.Status != "waiting" || coord.Steps != 20 || coord.Posts != 2 || coord.Unread != 0 {
		t.Fatalf("unexpected coordinator: %+v", coord)
	}
	if alpha.Status != "killed" || !alpha.Killed || alpha.Steps != 8 || alpha.Posts != 1 || alpha.Unread != 1 || alpha.ConversationID != alphaID {
		t.Fatalf("unexpected alpha: %+v", alpha)
	}
	if beta.Status != "killed" || !beta.Killed || beta.Steps != 8 || beta.Posts != 1 || beta.Unread != 0 || beta.ConversationID != betaID {
		t.Fatalf("unexpected beta: %+v", beta)
	}
}

func assertFixtureMessages(t *testing.T, snap *SwarmSnapshot) {
	t.Helper()
	// 提及与 #序号 引用解析（#1 与 #2 的 brief 正文里同时提到了目标成员与 @coordinator）
	if !slices.Equal(snap.Messages[0].Mentions, []string{"alpha", "coordinator"}) || len(snap.Messages[0].SeqRefs) != 0 {
		t.Fatalf("msg #1 parsed wrong: %+v", snap.Messages[0])
	}
	if !slices.Equal(snap.Messages[1].Mentions, []string{"beta", "coordinator"}) || !slices.Equal(snap.Messages[1].SeqRefs, []int{1}) {
		t.Fatalf("msg #2 parsed wrong: %+v", snap.Messages[1])
	}
	if !slices.Equal(snap.Messages[2].Mentions, []string{"coordinator"}) {
		t.Fatalf("msg #3 parsed wrong: %+v", snap.Messages[2])
	}
	if !slices.Equal(snap.Messages[3].Mentions, []string{"coordinator"}) || !slices.Equal(snap.Messages[3].SeqRefs, []int{1}) {
		t.Fatalf("msg #4 parsed wrong: %+v", snap.Messages[3])
	}
}

func assertFixturePlanAndState(t *testing.T, snap *SwarmSnapshot, alphaID string) {
	t.Helper()
	if snap.Plan == nil || snap.Plan.Goal == nil || snap.Plan.Goal.Title != "Run Sample Swarm verification test" {
		t.Fatalf("unexpected plan: %+v", snap.Plan)
	}
	if len(snap.Plan.Threads) != 1 || snap.Plan.Threads[0].ID != "t-sample" || snap.Plan.Tasks["alpha"] == "" {
		t.Fatalf("unexpected plan details: %+v", snap.Plan)
	}
	if m, ok := snap.MemberByConversationID(alphaID); !ok || m.Name != "alpha" {
		t.Fatalf("MemberByConversationID(alpha) = %+v, %v", m, ok)
	}
	st := snap.State()
	if st == nil || st.Title != "Sample Swarm" || len(st.Members) != 3 || st.WorkingCount != 0 || st.AlertCount != 0 {
		t.Fatalf("unexpected State(): %+v", st)
	}
}

func TestSwarmMentionsAndSeqRefs(t *testing.T) {
	names := []string{"coordinator", "worker-1", "worker-2", "alpha", "beta"}
	mentions, all := ParseSwarmMentions("Hello @WORKER, @Alpha and @all! Ignore foo@beta and @alpha-extra.", names)
	if !all {
		t.Fatal("expected @all to match")
	}
	want := []string{"worker-1", "worker-2", "alpha"}
	if !slices.Equal(mentions, want) {
		t.Fatalf("mentions = %v, want %v", mentions, want)
	}

	mentions2, all2 := ParseSwarmMentions("Only @worker-2 please, not @all-day.", names)
	if all2 || !slices.Equal(mentions2, []string{"worker-2"}) {
		t.Fatalf("mentions2=%v all2=%v", mentions2, all2)
	}

	chans := ParseSwarmChannelMentions("Ping @#Notes and @#main and @#notes again; skip @#all @#here foo@#bad @#UPPER-1")
	wantChans := []string{"notes", "main", "upper-1"}
	if !slices.Equal(chans, wantChans) {
		t.Fatalf("channelMentions = %v, want %v", chans, wantChans)
	}

	refs := ParseSwarmSeqRefs("See #1, (ref #42), `#3` and #1 again; ignore #0 &#39; foo/bar#12 ##5 #1abc word#2 #9999999999")
	wantRefs := []int{1, 42, 3}
	if !slices.Equal(refs, wantRefs) {
		t.Fatalf("seqRefs = %v, want %v", refs, wantRefs)
	}
}

func TestSwarmChannelsVisibilityAndUnread(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "11111111-1111-1111-1111-111111111111"
	dir := swarmDirPath(agyDir, sid)
	writeTestFile(t, filepath.Join(dir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+sid+`"}`)
	writeTestFile(t, filepath.Join(dir, "members.json"), `{
		"title": "Channels Test",
		"members": {
			"coordinator": {"conversation_id":"11111111-1111-1111-1111-111111111111","role":"coordinator","wake_mode":"mentions","last_read_seq":1},
			"alice": {"conversation_id":"22222222-2222-2222-2222-222222222222","role":"worker","wake_mode":"mentions","last_read_seq":1,"channels":["dev"]},
			"bob": {"conversation_id":"33333333-3333-3333-3333-333333333333","role":"worker","wake_mode":"mentions","last_read_seq":1,"channels":[]},
			"monitor": {"conversation_id":"44444444-4444-4444-4444-444444444444","role":"worker","wake_mode":"working","last_read_seq":0}
		}
	}`)
	board := strings.Join([]string{
		`{"seq":1,"agent":"coordinator","text":"before create @#dev","time":"2026-11-30 10:00:00"}`,
		`{"seq":2,"agent":"coordinator","text":"created #dev","time":"2026-11-30 10:00:01","control":{"op":"create","channel":"dev","topic":"dev work"}}`,
		`{"seq":3,"agent":"coordinator","text":"subscribing alice","time":"2026-11-30 10:00:02","control":{"op":"subscribe","channel":"dev","members":["alice"],"prev":{"alice":[]},"next":{"alice":["dev"]}}}`,
		`{"seq":4,"agent":"coordinator","text":"ping @#dev check #1","time":"2026-11-30 10:00:03"}`,
		`{"seq":5,"agent":"alice","text":"dev update","channel":"dev","time":"2026-11-30 10:00:04"}`,
		`{"seq":6,"agent":"coordinator","text":"archiving #dev","time":"2026-11-30 10:00:05","control":{"op":"archive","channel":"dev"}}`,
		`{"seq":7,"agent":"coordinator","text":"after archive @#dev","time":"2026-11-30 10:00:06"}`,
	}, "\n") + "\n"
	writeTestFile(t, filepath.Join(dir, "board.jsonl"), board)

	r := NewSwarmReaderWithCache(nil, func() time.Time { return time.Date(2026, 11, 30, 10, 1, 0, 0, time.UTC) })
	snap := r.Read(agyDir, sid)
	if snap == nil {
		t.Fatal("snap == nil")
	}
	if len(snap.Channels) != 1 || snap.Channels[0].Name != "dev" || !snap.Channels[0].Archived || snap.Channels[0].Topic != "dev work" {
		t.Fatalf("unexpected channels: %+v", snap.Channels)
	}
	if len(snap.Messages[0].ChannelMentions) != 0 || len(snap.Messages[0].ViaChannel) != 0 {
		t.Fatalf("msg #1 should not resolve @#dev before create: %+v", snap.Messages[0])
	}
	msg4 := snap.Messages[3]
	if !slices.Equal(msg4.ChannelMentions, []string{"dev"}) {
		t.Fatalf("msg #4 channelMentions = %v", msg4.ChannelMentions)
	}
	if !slices.Contains(msg4.ViaChannel, "alice") || slices.Contains(msg4.ViaChannel, "bob") {
		t.Fatalf("msg #4 viaChannel = %v", msg4.ViaChannel)
	}
	if len(snap.Messages[6].ChannelMentions) != 0 {
		t.Fatalf("msg #7 should not resolve @#dev after archive: %+v", snap.Messages[6])
	}

	byName := map[string]SwarmMemberDetail{}
	for _, m := range snap.Members {
		byName[m.Name] = m
	}
	if !byName["monitor"].IsRoleWorker || byName["monitor"].Role != "monitor" {
		t.Fatalf("monitor not recognized as role worker: %+v", byName["monitor"])
	}
	if snap.WorkingCount != 0 {
		t.Fatalf("role worker should not count toward WorkingCount: got %d", snap.WorkingCount)
	}
	if byName["alice"].Unread != 3 || byName["bob"].Unread != 2 || byName["coordinator"].Unread != 3 {
		t.Fatalf("unread counts wrong: alice=%d bob=%d coord=%d",
			byName["alice"].Unread, byName["bob"].Unread, byName["coordinator"].Unread)
	}
}

func TestSwarmMemberStatusAndActivity(t *testing.T) {
	agyDir := t.TempDir()
	const (
		coordID   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		workID    = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		thinkID   = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		waitID    = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		failWtID  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
		noTrWtID  = "ffffffff-ffff-ffff-ffff-ffffffffffff"
		noTrWrkID = "12121212-1212-1212-1212-121212121212"
	)
	dir := swarmDirPath(agyDir, coordID)
	writeTestFile(t, filepath.Join(dir, "members.json"), `{
		"title": "Status Test",
		"members": {
			"coordinator": {"conversation_id":"`+coordID+`","role":"coordinator","wake_mode":"working"},
			"worker-tool": {"conversation_id":"`+workID+`","role":"worker","wake_mode":"mentions"},
			"worker-think": {"conversation_id":"`+thinkID+`","role":"worker","wake_mode":"mentions"},
			"worker-wait": {"conversation_id":"`+waitID+`","role":"worker","wake_mode":"working"},
			"worker-failwait": {"conversation_id":"`+failWtID+`","role":"worker","wake_mode":"mentions"},
			"worker-notr-wait": {"conversation_id":"`+noTrWtID+`","role":"worker","wake_mode":"mentions"},
			"worker-notr-work": {"conversation_id":"`+noTrWrkID+`","role":"worker","wake_mode":"working"},
			"worker-phase-killed": {"conversation_id":"","role":"worker","phase":"KILLED","applied_model":"gemini-4"}
		}
	}`)

	writeTestFile(t, TranscriptPath(agyDir, coordID),
		`{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","content":"All dispatched."}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, workID),
		`{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"toolSummary":"\"Run integration suite\""}}]}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, thinkID),
		strings.Join([]string{
			`{"step_index":0,"type":"USER_INPUT","status":"DONE","content":"go"}`,
			`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","thinking":"Intro\n\n**Auditing auth middleware**\n\ndetails","tool_calls":[{"name":"read_file","args":{}}]}`,
			`{"step_index":2,"type":"GENERIC","status":"DONE"}`,
			`{"step_index":3,"type":"PLANNER_RESPONSE","status":"RUNNING","thinking":"Next step\n**Checking token expiry**"}`,
		}, "\n")+"\n")
	writeTestFile(t, TranscriptPath(agyDir, waitID),
		strings.Join([]string{
			`{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"toolSummary":"\"Bg server\""}},{"name":"swarm_wait","args":{"since":"1"}}]}`,
			`{"step_index":1,"type":"GENERIC","status":"RUNNING"}`,
			`{"step_index":2,"type":"GENERIC","status":"DONE"}`,
		}, "\n")+"\n")
	writeTestFile(t, TranscriptPath(agyDir, failWtID),
		strings.Join([]string{
			`{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm_wait","args":{}}]}`,
			`{"step_index":1,"type":"GENERIC","status":"ERROR","error":"bad cursor"}`,
		}, "\n")+"\n")

	r := NewSwarmReaderWithCache(nil, func() time.Time { return time.Now() })
	snap := r.Read(agyDir, coordID)
	if snap == nil {
		t.Fatal("snap == nil")
	}
	byName := map[string]SwarmMemberDetail{}
	for _, m := range snap.Members {
		byName[m.Name] = m
	}

	if byName["coordinator"].Status != "waiting" || byName["coordinator"].Activity != "" {
		t.Fatalf("coordinator: %+v", byName["coordinator"])
	}
	if byName["worker-tool"].Status != "working" || byName["worker-tool"].Activity != "Run integration suite" || byName["worker-tool"].ActivityKind != "tool" {
		t.Fatalf("worker-tool: %+v", byName["worker-tool"])
	}
	if byName["worker-think"].Status != "working" || byName["worker-think"].Activity != "Checking token expiry" || byName["worker-think"].ActivityKind != "thinking" {
		t.Fatalf("worker-think: %+v", byName["worker-think"])
	}
	if byName["worker-wait"].Status != "waiting" || byName["worker-wait"].Activity != "" {
		t.Fatalf("worker-wait: %+v", byName["worker-wait"])
	}
	if byName["worker-failwait"].Status != "working" {
		t.Fatalf("worker-failwait should stay working: %+v", byName["worker-failwait"])
	}
	if byName["worker-notr-wait"].Status != "waiting" || byName["worker-notr-work"].Status != "working" {
		t.Fatalf("wake_mode fallback wrong: wait=%s work=%s", byName["worker-notr-wait"].Status, byName["worker-notr-work"].Status)
	}
	if byName["worker-phase-killed"].Status != "killed" || !byName["worker-phase-killed"].Killed || byName["worker-phase-killed"].Model != "gemini-4" {
		t.Fatalf("phase KILLED member wrong: %+v", byName["worker-phase-killed"])
	}
	if snap.WorkingCount != 4 {
		t.Fatalf("WorkingCount = %d, want 4", snap.WorkingCount)
	}
}

func TestSwarmIncrementalBoardAndCaching(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "22222222-2222-2222-2222-222222222222"
	dir := swarmDirPath(agyDir, sid)
	boardPath := filepath.Join(dir, "board.jsonl")

	writeTestFile(t, filepath.Join(dir, "members.json"), `{
		"title": "Inc Test",
		"members": {
			"coordinator": {"conversation_id":"`+sid+`","role":"coordinator","wake_mode":"mentions"},
			"alpha": {"conversation_id":"33333333-3333-3333-3333-333333333333","role":"worker","wake_mode":"mentions"}
		}
	}`)
	writeTestFile(t, filepath.Join(dir, "plan.json"), `{"goal":{"title":"Goal","line":"Line"}}`)
	line1 := `{"seq":1,"agent":"coordinator","text":"@alpha first message with plenty of padding to exceed anchor check bytes 0123456789","time":"2026-11-30 10:00:00"}` + "\n"
	writeTestFile(t, boardPath, line1)

	r := NewSwarmReaderWithCache(nil, nil)
	s1 := r.Read(agyDir, sid)
	if s1 == nil || len(s1.Messages) != 1 || s1.Head != 1 {
		t.Fatalf("first read: %+v", s1)
	}
	m1 := r.stats()
	if m1.boardFullReads != 1 || m1.membersParses != 1 || m1.planParses != 1 || m1.derivedRebuilds != 1 {
		t.Fatalf("unexpected initial metrics: %+v", m1)
	}

	s2 := r.Read(agyDir, sid)
	if s2 == nil || len(s2.Messages) != 1 {
		t.Fatalf("second read: %+v", s2)
	}
	m2 := r.stats()
	if m2.boardCacheHits != 1 || m2.boardFullReads != 1 || m2.membersParses != 1 || m2.planParses != 1 || m2.derivedRebuilds != 1 {
		t.Fatalf("unchanged files should not re-parse: %+v", m2)
	}

	f, err := os.OpenFile(boardPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	line2 := `{"seq":2,"agent":"alpha","text":"@coordinator done ref #1","time":"2026-11-30 10:00:10"}` + "\n"
	if _, err := f.WriteString(line2); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	s3 := r.Read(agyDir, sid)
	if s3 == nil || len(s3.Messages) != 2 || s3.Head != 2 || s3.BoardEpoch != s1.BoardEpoch {
		t.Fatalf("append read: len=%d head=%d epoch=%d (want %d)", len(s3.Messages), s3.Head, s3.BoardEpoch, s1.BoardEpoch)
	}
	m3 := r.stats()
	if m3.boardAppendReads != 1 || m3.boardFullReads != 1 || m3.derivedRebuilds != 1 {
		t.Fatalf("append should stay incremental: %+v", m3)
	}

	// 原地重写头部字节（同 inode、长度变大但 headAnchor 改变）：退回全量重读并递增 epoch
	rewritten := `{"seq":1,"agent":"coordinator","text":"@alpha REWRITTEN prefix with plenty of padding to exceed anchor check bytes 0123456789","time":"2026-11-30 10:00:00"}` + "\n" + line2
	if err := os.WriteFile(boardPath, []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(boardPath, future, future)

	s4 := r.Read(agyDir, sid)
	if s4 == nil || len(s4.Messages) != 2 || !strings.Contains(s4.Messages[0].Text, "REWRITTEN") || s4.BoardEpoch == s3.BoardEpoch {
		t.Fatalf("rewrite fallback failed: msg0=%q epoch=%d prev=%d", s4.Messages[0].Text, s4.BoardEpoch, s3.BoardEpoch)
	}
	m4 := r.stats()
	if m4.boardFullReads != 2 {
		t.Fatalf("expected boardFullReads=2 after rewrite, got %+v", m4)
	}

	if err := os.WriteFile(boardPath, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}
	s5 := r.Read(agyDir, sid)
	if s5 == nil || len(s5.Messages) != 1 || s5.Head != 1 || s5.BoardEpoch == s4.BoardEpoch {
		t.Fatalf("truncate fallback failed: %+v", s5)
	}
	m5 := r.stats()
	if m5.boardFullReads != 3 {
		t.Fatalf("expected boardFullReads=3 after truncate, got %+v", m5)
	}

	// 原子替换（新 inode）：退回全量重读
	tmpPath := boardPath + ".tmp"
	writeTestFile(t, tmpPath, line1+line2)
	if err := os.Rename(tmpPath, boardPath); err != nil {
		t.Fatal(err)
	}
	s6 := r.Read(agyDir, sid)
	if s6 == nil || len(s6.Messages) != 2 || s6.BoardEpoch == s5.BoardEpoch {
		t.Fatalf("rename fallback failed: %+v", s6)
	}
	m6 := r.stats()
	if m6.boardFullReads != 4 {
		t.Fatalf("expected boardFullReads=4 after rename, got %+v", m6)
	}
}

func TestSwarmAlertsClockInjected(t *testing.T) {
	agyDir := t.TempDir()
	const (
		coordID = "10000000-0000-0000-0000-000000000001"
		modelID = "10000000-0000-0000-0000-000000000002"
		quotaID = "10000000-0000-0000-0000-000000000003"
		toolID  = "10000000-0000-0000-0000-000000000004"
		stuckID = "10000000-0000-0000-0000-000000000005"
		waitID  = "10000000-0000-0000-0000-000000000006"
		monID   = "10000000-0000-0000-0000-000000000007"
	)
	baseTime := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: baseTime}

	dir := swarmDirPath(agyDir, coordID)
	writeTestFile(t, filepath.Join(dir, "members.json"), `{
		"title": "Alerts Test",
		"members": {
			"coordinator": {"conversation_id":"`+coordID+`","role":"coordinator","wake_mode":"mentions"},
			"err-model": {"conversation_id":"`+modelID+`","role":"worker","wake_mode":"working"},
			"err-quota": {"conversation_id":"`+quotaID+`","role":"worker","wake_mode":"working"},
			"err-tool": {"conversation_id":"`+toolID+`","role":"worker","wake_mode":"working"},
			"stuck-worker": {"conversation_id":"`+stuckID+`","role":"worker","wake_mode":"working"},
			"wait-worker": {"conversation_id":"`+waitID+`","role":"worker","wake_mode":"mentions"},
			"monitor": {"conversation_id":"`+monID+`","role":"monitor","wake_mode":"working"}
		}
	}`)

	setTranscript := func(id, content string) {
		p := TranscriptPath(agyDir, id)
		writeTestFile(t, p, content+"\n")
		if err := os.Chtimes(p, baseTime, baseTime); err != nil {
			t.Fatal(err)
		}
	}
	setTranscript(coordID, `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","content":"ok"}`)
	setTranscript(modelID, `{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","error":"internal server failure"}`)
	setTranscript(quotaID, `{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","error":"HTTP 429 RESOURCE_EXHAUSTED quota exceeded"}`)
	setTranscript(toolID, `{"step_index":0,"type":"GENERIC","status":"ERROR","error":"command failed"}`)
	setTranscript(stuckID, `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"toolSummary":"\"Long build\""}}]}`)
	setTranscript(waitID, `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","content":"done"}`)
	setTranscript(monID, `{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","error":"monitor error ignored"}`)

	r := NewSwarmReaderWithCache(nil, clock.Now)

	alertMap := func(snap *SwarmSnapshot) map[string]SwarmAlert {
		out := map[string]SwarmAlert{}
		for _, a := range snap.Alerts {
			out[a.Member] = a
		}
		return out
	}

	s0 := r.Read(agyDir, coordID)
	a0 := alertMap(s0)
	if len(a0) != 2 || a0["err-model"].Kind != "error" || a0["err-quota"].Kind != "quota" {
		t.Fatalf("t0 alerts = %+v, want only err-model(error) and err-quota(quota)", s0.Alerts)
	}
	if s0.AlertCount != 2 {
		t.Fatalf("AlertCount = %d, want 2", s0.AlertCount)
	}

	clock.Advance(59 * time.Second)
	a59 := alertMap(r.Read(agyDir, coordID))
	if _, ok := a59["err-tool"]; ok {
		t.Fatalf("err-tool should not alert at 59s: %+v", a59["err-tool"])
	}

	clock.Advance(1 * time.Second)
	a60 := alertMap(r.Read(agyDir, coordID))
	if a60["err-tool"].Kind != "error" {
		t.Fatalf("err-tool should alert at 60s: %+v", a60)
	}

	clock.Advance(9 * time.Minute)
	a10m := alertMap(r.Read(agyDir, coordID))
	if _, ok := a10m["stuck-worker"]; ok {
		t.Fatalf("stuck-worker should not alert at exact 10m: %+v", a10m["stuck-worker"])
	}

	clock.Advance(1 * time.Second)
	sEnd := r.Read(agyDir, coordID)
	aEnd := alertMap(sEnd)
	if aEnd["stuck-worker"].Kind != "stuck" || aEnd["stuck-worker"].Since != baseTime.UnixMilli() {
		t.Fatalf("stuck-worker should alert at 10m1s: %+v", aEnd["stuck-worker"])
	}
	if _, ok := aEnd["wait-worker"]; ok {
		t.Fatalf("waiting member should not be marked stuck: %+v", aEnd["wait-worker"])
	}
	if _, ok := aEnd["monitor"]; ok {
		t.Fatalf("role worker should not trigger alerts: %+v", aEnd["monitor"])
	}
	if sEnd.AlertCount != 4 || sEnd.State().AlertCount != 4 {
		t.Fatalf("AlertCount = %d, want 4", sEnd.AlertCount)
	}
}

func TestSwarmRemoteUnsupported(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "30000000-0000-0000-0000-000000000001"
	dir := swarmDirPath(agyDir, sid)
	// 多机远端 swarm 目录里通常只有 swarm.json，没有 members.json
	writeTestFile(t, filepath.Join(dir, "swarm.json"), `{"version":1,"backend":"remote-db","swarm_id":"`+sid+`","db":"prod"}`)

	r := NewSwarmReaderWithCache(nil, nil)
	snap := r.Read(agyDir, sid)
	if snap == nil {
		t.Fatal("expected non-nil snapshot for remote swarm")
	}
	if !snap.RemoteUnsupported || snap.Backend != "remote-db" || snap.SwarmID != sid || len(snap.Members) != 0 {
		t.Fatalf("unexpected remote snapshot: %+v", snap)
	}
	st := snap.State()
	if !st.RemoteUnsupported || st.Backend != "remote-db" || st.WorkingCount != 0 {
		t.Fatalf("unexpected remote State(): %+v", st)
	}
}

func TestSwarmUntrustedInputsAndStaleFallback(t *testing.T) {
	agyDir := t.TempDir()
	r := NewSwarmReaderWithCache(nil, nil)
	r.maxBoardBytes = 2048 // 测试里缩小 board 上限避免频繁写 16MiB

	for _, bad := range []string{"", "../escape", "short", "bad/id", "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"} {
		if got := r.Read(agyDir, bad); got != nil {
			t.Fatalf("Read(%q) = %+v, want nil", bad, got)
		}
	}

	// 2. 建立正常基线（含一个带非法 conversation_id 的成员，不得越界读文件）
	const sid = "40000000-0000-0000-0000-000000000001"
	dir := swarmDirPath(agyDir, sid)
	writeTestFile(t, filepath.Join(agyDir, "brain", "escape-target", ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","error":"SECRET_LEAK"}`+"\n")
	membersGood := `{
		"title": "Good Swarm",
		"members": {
			"coordinator": {"conversation_id":"` + sid + `","role":"coordinator","wake_mode":"mentions"},
			"evil": {"conversation_id":"../escape-target","role":"worker","wake_mode":"mentions"}
		}
	}`
	planGood := `{"goal":{"title":"Plan OK","line":"Line OK"}}`
	boardGood := `{"seq":1,"agent":"coordinator","text":"@evil hi","time":"2026-11-30 10:00:00"}` + "\n"
	writeTestFile(t, filepath.Join(dir, "members.json"), membersGood)
	writeTestFile(t, filepath.Join(dir, "plan.json"), planGood)
	writeTestFile(t, filepath.Join(dir, "board.jsonl"), boardGood)

	good := r.Read(agyDir, sid)
	if good == nil || good.Stale || good.ReadError != "" || good.Title != "Good Swarm" || len(good.Members) != 2 {
		t.Fatalf("baseline read failed: %+v", good)
	}
	for _, m := range good.Members {
		if m.Name == "evil" && (m.Failure != nil || m.Status != "waiting" || m.Steps != 0) {
			t.Fatalf("invalid conversation_id should skip transcript and fall back to wake_mode: %+v", m)
		}
	}

	writeTestFile(t, filepath.Join(dir, "members.json"), `{broken json`)
	staleMembers := r.Read(agyDir, sid)
	if staleMembers == nil || !staleMembers.Stale || staleMembers.ReadError == "" {
		t.Fatalf("expected stale snapshot on corrupt members.json: %+v", staleMembers)
	}
	if staleMembers.Title != "Good Swarm" || len(staleMembers.Members) != 2 || len(staleMembers.Messages) != 1 {
		t.Fatalf("corrupt members.json should retain last good data: %+v", staleMembers)
	}
	if staleMembers.State().ReadError == "" {
		t.Fatalf("State().ReadError should be non-empty: %+v", staleMembers.State())
	}

	hugeMembers := `{"title":"` + strings.Repeat("x", int(maxSwarmMembersBytes)+128) + `","members":{}}`
	writeTestFile(t, filepath.Join(dir, "members.json"), hugeMembers)
	tooBigMembers := r.Read(agyDir, sid)
	if tooBigMembers == nil || !tooBigMembers.Stale || !strings.Contains(tooBigMembers.ReadError, "too large") || len(tooBigMembers.Members) != 2 {
		t.Fatalf("oversized members.json should retain last good data: %+v", tooBigMembers)
	}

	writeTestFile(t, filepath.Join(dir, "members.json"), membersGood)
	recovered := r.Read(agyDir, sid)
	if recovered == nil || recovered.Stale || recovered.ReadError != "" {
		t.Fatalf("recovered snapshot should clear Stale/ReadError: %+v", recovered)
	}

	writeTestFile(t, filepath.Join(dir, "plan.json"), `{"goal":{"title":"`+strings.Repeat("p", int(maxSwarmPlanBytes)+128)+`"}}`)
	badPlan := r.Read(agyDir, sid)
	if badPlan == nil || !badPlan.Stale || !strings.Contains(badPlan.ReadError, "plan.json") || badPlan.Plan == nil || badPlan.Plan.Goal.Title != "Plan OK" {
		t.Fatalf("oversized plan.json should keep last good plan: %+v", badPlan)
	}
	writeTestFile(t, filepath.Join(dir, "plan.json"), planGood)

	writeTestFile(t, filepath.Join(dir, "board.jsonl"), strings.Repeat(boardGood, 40))
	badBoard := r.Read(agyDir, sid)
	if badBoard == nil || !badBoard.Stale || !strings.Contains(badBoard.ReadError, "board.jsonl") || len(badBoard.Messages) != 1 {
		t.Fatalf("oversized board.jsonl should keep last good messages: %+v", badBoard)
	}
	writeTestFile(t, filepath.Join(dir, "board.jsonl"), boardGood)

	writeTestFile(t, filepath.Join(dir, "swarm.json"), `{"backend":"`+strings.Repeat("b", int(maxSwarmAnchorBytes)+128)+`"}`)
	badAnchor := r.Read(agyDir, sid)
	if badAnchor == nil || !badAnchor.Stale || !strings.Contains(badAnchor.ReadError, "swarm.json") {
		t.Fatalf("oversized swarm.json should mark ReadError: %+v", badAnchor)
	}
}

func TestSwarmUnreadableMemberTranscriptFollowsFileMtime(t *testing.T) {
	agyDir := t.TempDir()
	const (
		coordID = "20000000-0000-0000-0000-000000000001"
		bigID   = "20000000-0000-0000-0000-000000000002"
		waitID  = "20000000-0000-0000-0000-000000000003"
	)
	baseTime := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: baseTime}
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, coordID), "members.json"), `{
		"title": "Unreadable",
		"members": {
			"coordinator": {"conversation_id":"`+coordID+`","role":"coordinator","wake_mode":"mentions"},
			"big-worker": {"conversation_id":"`+bigID+`","role":"worker","wake_mode":"working"},
			"big-waiter": {"conversation_id":"`+waitID+`","role":"worker","wake_mode":"mentions"}
		}
	}`)
	// 没有 step_index 的行：尾窗推断不出步数；整份又超过 swarmTranscriptMaxFullBytes
	line := `{"type":"PLANNER_RESPONSE","status":"DONE","content":"` + strings.Repeat("x", 1<<20) + `"}` + "\n"
	big := strings.Repeat(line, swarmTranscriptMaxFullBytes/len(line)+2)
	for _, id := range []string{bigID, waitID} {
		p := TranscriptPath(agyDir, id)
		writeTestFile(t, p, big)
		if err := os.Chtimes(p, baseTime, baseTime); err != nil {
			t.Fatal(err)
		}
	}
	r := NewSwarmReaderWithCache(nil, clock.Now)
	status := func(snap *SwarmSnapshot) map[string]SwarmMemberDetail {
		out := map[string]SwarmMemberDetail{}
		for _, m := range snap.Members {
			out[m.Name] = m
		}
		return out
	}
	s0 := r.Read(agyDir, coordID)
	m0 := status(s0)
	if m0["big-worker"].Status != "working" || m0["big-waiter"].Status != "waiting" || s0.WorkingCount != 1 {
		t.Fatalf("状态：worker %q waiter %q working %d", m0["big-worker"].Status, m0["big-waiter"].Status, s0.WorkingCount)
	}
	if m0["big-worker"].TranscriptMtime != baseTime.UnixMilli() {
		t.Fatalf("读不出的记录也该带文件的修改时刻：%d", m0["big-worker"].TranscriptMtime)
	}
	if len(s0.Alerts) != 0 {
		t.Fatalf("刚开始不该有告警：%+v", s0.Alerts)
	}
	clock.Advance(10*time.Minute + time.Second)
	s1 := r.Read(agyDir, coordID)
	if len(s1.Alerts) != 1 || s1.Alerts[0].Member != "big-worker" || s1.Alerts[0].Kind != "stuck" || s1.Alerts[0].Since != baseTime.UnixMilli() {
		t.Fatalf("记录十分钟没动的 working 成员应报卡住：%+v", s1.Alerts)
	}
}

// agy 1.5.20 的真实样本（testdata/swarm_sample，脱敏）：成员记录里第一条是唤醒通知「[swarm] new board message #1」，
// 第二条才是交办「Your assignment (recorded on the board as #1 for @alpha):」加原文。
// MemberBrief 从消息板取的正文要和 agy 交给成员的那份一字不差。
func TestSwarmMemberBriefMatchesAssignment(t *testing.T) {
	const (
		coordID = "59484fb8-e546-44ff-bcc3-b24e1c5cbf57"
		alphaID = "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f"
		betaID  = "053cc6a0-0011-482d-8186-067e768c00e8"
	)
	agyDir := filepath.Join("testdata", "swarm_sample")
	snap := NewSwarmReaderWithCache(nil, nil).Read(agyDir, coordID)
	for name, id := range map[string]string{"alpha": alphaID, "beta": betaID} {
		data, err := os.ReadFile(filepath.Join(agyDir, "brain", id, ".system_generated", "logs", "transcript.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.SplitN(string(data), "\n", 3)
		var bodies []string
		for _, line := range lines[:2] {
			var step struct {
				Content string `json:"content"`
			}
			if err := json.Unmarshal([]byte(line), &step); err != nil {
				t.Fatal(err)
			}
			body, _ := ExtractSystemMessageBody(step.Content)
			bodies = append(bodies, body)
		}
		if !strings.HasPrefix(bodies[0], "[swarm] new board message #") {
			t.Fatalf("%s 记录的第一条应是唤醒通知：%q", name, bodies[0])
		}
		_, assignment, ok := strings.Cut(bodies[1], "for @"+name+"):\n\n")
		if !ok {
			t.Fatalf("%s 记录的第二条应是交办：%q", name, bodies[1])
		}
		if m, ok := snap.MemberByConversationID(id); !ok || m.Kind != "member" {
			t.Fatalf("%s 的归类：%+v", name, m)
		}
		if got := snap.MemberBrief(name); got != assignment {
			t.Fatalf("%s 的交办帖正文不对：\n got %q\nwant %q", name, got, assignment)
		}
	}
	if got := snap.MemberBrief("coordinator"); got != "" {
		t.Fatalf("没有交办帖的成员应为空：%q", got)
	}
}

func TestSwarmMemberBriefOnlyCountsLeadingMention(t *testing.T) {
	snap := &SwarmSnapshot{Messages: []SwarmMessage{
		{Seq: 1, Agent: "coordinator", Kind: "brief", Text: "@alpha first task", Mentions: []string{"alpha"}},
		{Seq: 2, Agent: "coordinator", Text: "@alpha not a brief", Mentions: []string{"alpha"}},
		{Seq: 3, Agent: "coordinator", Kind: "brief", Text: "@beta report to @alpha", Mentions: []string{"alpha", "beta"}},
		{Seq: 4, Agent: "coordinator", Kind: "brief", Text: "@Gamma\nsecond line", Mentions: []string{"gamma"}},
		{Seq: 5, Agent: "coordinator", Kind: "brief", Text: "@deltas go", Mentions: []string{"delta"}},
		{Seq: 6, Agent: "coordinator", Kind: "brief", Text: "@beta newer task", Mentions: []string{"beta"}},
	}}
	cases := map[string]string{
		"alpha": "first task",
		"beta":  "newer task",
		"gamma": "second line",
		"delta": "",
		"omega": "",
	}
	for name, want := range cases {
		if got := snap.MemberBrief(name); got != want {
			t.Fatalf("MemberBrief(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSwarmMemberStopFromParentAndDB(t *testing.T) {
	requireSQLite(t)
	const (
		coordID  = "59484fb8-e546-44ff-bcc3-b24e1c5cbf91"
		alphaID  = "b7bf66b7-9073-48c4-9f85-40ebeb98eb91"
		betaID   = "053cc6a0-0011-482d-8186-067e768c0091"
		gammaID  = "153cc6a0-0011-482d-8186-067e768c0092"
		swarmDir = "sw-stop"
	)
	agyDir := t.TempDir()
	sdir := swarmDirPath(agyDir, coordID)
	writeTestFile(t, filepath.Join(sdir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+swarmDir+`"}`)
	writeTestFile(t, filepath.Join(sdir, "members.json"), `{
		"title": "Stop Sync",
		"members": {
			"coordinator": {"conversation_id":"`+coordID+`","role":"coordinator","wake_mode":"mentions"},
			"alpha": {"conversation_id":"`+alphaID+`","role":"worker","wake_mode":"working"},
			"beta": {"conversation_id":"`+betaID+`","role":"worker","wake_mode":"working"},
			"gamma": {"conversation_id":"`+gammaID+`","role":"worker","wake_mode":"working"}
		}
	}`)
	// alpha 自己记录仍停在 tool_calls（看似工作中），实际已被父会话报错停止；beta 尚无自身记录，随后会被 kill/报错
	writeTestFile(t, TranscriptPath(agyDir, alphaID),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:00Z","content":"hi"}`+"\n"+
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:00:05Z","tool_calls":[{"name":"read_file","args":{}}]}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, coordID),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:00Z","content":"/swarm"}`+"\n"+
			`{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-07T10:01:01Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-07T10:01:00Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent Swarm Worker (alpha) (worker) with id \"`+alphaID+`\" encountered an error and has either stopped or failed to start execution: RESOURCE_EXHAUSTED (code 429): quota reached\n</SYSTEM_MESSAGE>"}`+"\n")

	r := NewSwarmReaderWithCache(nil, nil)
	byName := func(snap *SwarmSnapshot) map[string]SwarmMemberDetail {
		out := map[string]SwarmMemberDetail{}
		for _, m := range snap.Members {
			out[m.Name] = m
		}
		return out
	}

	s0 := r.Read(agyDir, coordID)
	m0 := byName(s0)
	if m0["alpha"].Status != "waiting" || m0["alpha"].Failure == nil || m0["alpha"].Failure.Kind != "quota" {
		t.Fatalf("alpha 报错停止后应脱离 working 并带 quota 告警：%#v", m0["alpha"])
	}
	if s0.WorkingCount != 2 || s0.AlertCount != 1 {
		t.Fatalf("WorkingCount=%d AlertCount=%d，应为 2 / 1", s0.WorkingCount, s0.AlertCount)
	}

	f, err := os.OpenFile(TranscriptPath(agyDir, coordID), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:02:00Z","tool_calls":[{"name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"` + gammaID + `\"]"}}]}` + "\n" +
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-07T10:02:01Z","content":"Successfully killed 1 subagent(s) and their descendants."}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	s1 := r.Read(agyDir, coordID)
	m1 := byName(s1)
	if m1["gamma"].Status != "killed" || !m1["gamma"].Killed || s1.WorkingCount != 1 {
		t.Fatalf("gamma 被 kill 后应标 killed 且 WorkingCount=1：gamma=%#v working=%d", m1["gamma"], s1.WorkingCount)
	}

	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+betaID+`','beta','',1,'2026-12-07T10:03:00Z','','CASCADE_RUN_STATUS_IDLE','`+coordID+`',0,1,'');`)
	s2 := r.Read(agyDir, coordID)
	m2 := byName(s2)
	if m2["beta"].Status != "killed" || !m2["beta"].Killed || s2.WorkingCount != 0 {
		t.Fatalf("beta 在摘要库 killed=1 时应标 killed 且 WorkingCount=0：beta=%#v working=%d", m2["beta"], s2.WorkingCount)
	}

	fa, err := os.OpenFile(TranscriptPath(agyDir, alphaID), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fa.WriteString(
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:04:00Z","tool_calls":[{"name":"read_file","args":{}}]}` + "\n")
	fa.Close()
	if err != nil {
		t.Fatal(err)
	}
	s3 := r.Read(agyDir, coordID)
	m3 := byName(s3)
	if m3["alpha"].Status != "working" || m3["alpha"].Failure != nil || s3.WorkingCount != 1 {
		t.Fatalf("alpha 写入新步骤后应清除报错恢复 working：alpha=%#v working=%d", m3["alpha"], s3.WorkingCount)
	}
}

func TestSwarmReaderMessagesSignalsAndRetryableErrors(t *testing.T) {
	const (
		coordID = "59484fb8-e546-44ff-bcc3-b24e1c5cbf71"
		retryID = "b7bf66b7-9073-48c4-9f85-40ebeb98eb71"
		fatalID = "053cc6a0-0011-482d-8186-067e768c0071"
		msgErr  = "153cc6a0-0011-482d-8186-067e768c0072"
		noticeW = "253cc6a0-0011-482d-8186-067e768c0073"
	)
	agyDir := t.TempDir()
	sdir := swarmDirPath(agyDir, coordID)
	writeTestFile(t, filepath.Join(sdir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"sw-msg"}`)
	writeTestFile(t, filepath.Join(sdir, "members.json"), `{
		"title": "Msg Signals",
		"members": {
			"coordinator": {"conversation_id":"`+coordID+`","role":"coordinator","wake_mode":"mentions"},
			"retry-w": {"conversation_id":"`+retryID+`","role":"worker","wake_mode":"working"},
			"fatal-w": {"conversation_id":"`+fatalID+`","role":"worker","wake_mode":"working"},
			"msg-err-w": {"conversation_id":"`+msgErr+`","role":"worker","wake_mode":"working"},
			"notice-w": {"conversation_id":"`+noticeW+`","role":"worker","wake_mode":"working"}
		}
	}`)
	base := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	writeTestFile(t, TranscriptPath(agyDir, coordID), `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T11:00:00Z","content":"wait"}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, retryID), `{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T11:03:00Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): retry"}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, fatalID), `{"step_index":0,"type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T11:03:00Z","error":"fatal upstream failure"}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, msgErr), `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T11:00:05Z","tool_calls":[{"name":"read_file","args":{}}]}`+"\n")
	writeTestFile(t, TranscriptPath(agyDir, noticeW), `{"step_index":0,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T11:00:05Z","tool_calls":[{"name":"read_file","args":{}}]}`+"\n")

	msgDir := messagesDirPath(agyDir, coordID)
	writeTestFile(t, filepath.Join(msgDir, "err.json"), `{
		"id":"err","sender":"system","recipient":"`+coordID+`",
		"timestamp":"2026-12-08T11:01:00Z",
		"content":"The subagent msg-err-w encountered an error: RESOURCE_EXHAUSTED 429",
		"sourceMetadata":{"conversationId":"`+msgErr+`"}
	}`)
	writeTestFile(t, filepath.Join(msgDir, "stop.json"), `{
		"id":"stop","sender":"system","recipient":"`+coordID+`",
		"timestamp":"2026-12-08T11:02:00Z",
		"content":"[Notice] All your subagents and background tasks have been stopped."
	}`)

	r := NewSwarmReaderWithCache(nil, func() time.Time { return base.Add(5 * time.Minute) })
	snap := r.Read(agyDir, coordID)
	byName := map[string]SwarmMemberDetail{}
	for _, m := range snap.Members {
		byName[m.Name] = m
	}
	if byName["retry-w"].Status != "working" || byName["retry-w"].Failure != nil {
		t.Fatalf("API error (attempt 1) 应保持 working 且无告警: %+v", byName["retry-w"])
	}
	if byName["fatal-w"].Status != "waiting" || byName["fatal-w"].Failure == nil || byName["fatal-w"].Failure.Kind != "error" {
		t.Fatalf("非重试 ERROR_MESSAGE 应脱离 working 转为 waiting 并告警: %+v", byName["fatal-w"])
	}
	if byName["msg-err-w"].Status != "waiting" || byName["msg-err-w"].Failure == nil || byName["msg-err-w"].Failure.Kind != "quota" {
		t.Fatalf("messages/*.json 系统报错应使成员脱离 working 并归类 quota: %+v", byName["msg-err-w"])
	}
	if byName["notice-w"].Status != "waiting" {
		t.Fatalf("messages/*.json 全停通知应使未恢复成员转为 waiting: %+v", byName["notice-w"])
	}
	if snap.WorkingCount != 1 {
		t.Fatalf("仅 retry-w 仍在工作中，WorkingCount = %d, want 1", snap.WorkingCount)
	}
}

func TestExtractThinkingHeadingFallback(t *testing.T) {
	// 优先提取加粗标题
	if got := extractThinkingHeading("先看上下文。\n**检查缓存键**\n再看并发锁。"); got != "检查缓存键" {
		t.Fatalf("expected bold heading, got %q", got)
	}
	// 无 **标题** 时回退自然语言思考最新句
	if got := extractThinkingHeading("First inspect the WAL path. Then verify the read-only DSN parameters."); got != "Then verify the read-only DSN parameters." {
		t.Fatalf("expected prose fallback, got %q", got)
	}
	// 超过 96 字符截断
	longLine := strings.Repeat("长思考句子", 30)
	gotLong := extractThinkingHeading(longLine)
	if utf8 := len([]rune(gotLong)); utf8 > 96 || !strings.HasSuffix(gotLong, "…") {
		t.Fatalf("expected <=96 rune clipped line with ellipsis, got len=%d %q", utf8, gotLong)
	}
	// 纯空白与仅代码围栏返回空串
	for _, blank := range []string{"", "   \n\t  ", "```\n```", "```go\n```"} {
		if got := extractThinkingHeading(blank); got != "" {
			t.Fatalf("expected empty heading for %q, got %q", blank, got)
		}
	}
}

func TestSwarmReaderConcurrentReadAndForgetRaceFree(t *testing.T) {
	const (
		coordID  = "86000000-0000-4000-8000-000000000001"
		memberID = "86000000-0000-4000-8000-000000000002"
	)
	agyDir := t.TempDir()
	base := time.Date(2026, 12, 21, 5, 50, 0, 0, time.UTC)
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, coordID), "swarm.json"), `{"version":1,"backend":"local","swarm_id":"sw-race"}`)
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, coordID), "members.json"), `{
		"title":"并发读测试",
		"members":{
			"coordinator":{"conversation_id":"`+coordID+`","role":"coordinator","phase":"RUNNING","wake_mode":"mentions"},
			"worker":{"conversation_id":"`+memberID+`","role":"worker","phase":"RUNNING","wake_mode":"none"}
		}
	}`)
	dbPath := convDBPath(agyDir, memberID)
	writer := openTestConvWAL(t, dbPath)
	insertConvStep(t, writer, 1, convDBStepTypePlanner, convDBStepStatusActive, convDBStepFormatProto,
		buildPlannerPayload("正在并发读取", ""))

	r := NewSwarmReaderWithCache(nil, func() time.Time { return base })
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = r.Read(agyDir, coordID)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 10 {
			r.Forget(agyDir, coordID)
		}
	}()
	wg.Wait()
}
