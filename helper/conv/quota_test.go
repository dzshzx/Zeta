package conv

import (
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestQuota(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	if _, err := h.m.Request(1, "conv.quota", []byte(`{"conv":"a"}`)); err != errNoProcess {
		t.Fatalf("没有进程时：%v", err)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := h.m.Request(1, "conv.quota", []byte(`{"conv":"a"}`))
		done <- result{v, err}
	}()
	_, id := waitRequest(t, l, "get_usage", 1)
	h.respond(c, l, id, `{"five_hour":{"utilization":42}}`, "")
	r := <-done
	b, _ := json.Marshal(r.v)
	if r.err != nil || string(b) != `{"five_hour":{"utilization":42}}` {
		t.Fatalf("应答 %s，出错 %v", b, r.err)
	}
}

type fakeQuota struct {
	mu      sync.Mutex
	allow   int
	relay   bool
	claims  int
	dropped int
	events  []bridgeproto.RateLimitBody
	usages  []accounts.Snapshot
}

func (q *fakeQuota) RateLimit(ev bridgeproto.RateLimitBody) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.events = append(q.events, ev)
}

func (q *fakeQuota) ClaimQuery() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.claims++
	return q.claims <= q.allow
}

func (q *fakeQuota) Subscribed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.relay
}

func (q *fakeQuota) Usage(snap accounts.Snapshot) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.usages = append(q.usages, snap)
}

func (q *fakeQuota) got() (events []bridgeproto.RateLimitBody, usages []accounts.Snapshot) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.events), slices.Clone(q.usages)
}

func TestRateLimitEventToQuota(t *testing.T) {
	h := newHarness(t)
	q := &fakeQuota{}
	toolOf(&h.m.deps, sessionproto.HarnessAgy).Quota = q
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	ev1 := bridgeproto.RateLimitBody{
		Windows: []bridgeproto.RateLimitWindow{{
			Kind:          "session",
			Group:         "session",
			LimitID:       "five_hour",
			WindowMinutes: 300,
			Step:          1,
			Used:          0.81,
			ResetsAt:      time.Unix(1795057510, 0).UTC(),
			Severity:      "warning",
		}},
		Blocked: new(false),
	}
	ev2 := bridgeproto.RateLimitBody{Blocked: new(false)}
	h.feed(c, l, initLine("s1"),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s1"}, ev1),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s1", ParentAgentID: "toolu_1"}, ev2),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s1"}, bridgeproto.RateLimitBody{}))
	h.feed(c, l, answerLines("m1", "回答")...)
	events, usages := q.got()
	if !reflect.DeepEqual(events, []bridgeproto.RateLimitBody{ev1, ev2}) || usages != nil {
		t.Fatalf("交给额度存储的：%+v，get_usage %+v", events, usages)
	}
}

func TestQuotaAskedWhenProcessStarts(t *testing.T) {
	h := newHarness(t)
	q := &fakeQuota{allow: 1}
	toolOf(&h.m.deps, sessionproto.HarnessAgy).Quota = q
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	asks := l.lines("control_request/get_usage")
	if len(asks) != 1 {
		t.Fatalf("问额度的请求：%v", asks)
	}
	if order := requestOrder(l); slices.Index(order, "initialize") > slices.Index(order, "get_usage") {
		t.Fatalf("请求的先后：%v", order)
	}
	usage := `{"subscription":"antigravity","windows":[]}`
	h.respond(c, l, asks[0]["request_id"].(string), usage, "")
	if _, usages := q.got(); len(usages) != 1 || usages[0].Subscription != "antigravity" {
		t.Fatalf("交给额度存储的应答：%+v", usages)
	}

	h.call(2, "conv.open", map[string]any{"conv": "b", "cwd": "/w"})
	h.call(2, "conv.send", map[string]any{"conv": "b", "text": "二"})
	h.settle(h.conv(2, "b"))
	if n := len(h.link(1).lines("control_request/get_usage")); n != 0 || q.claimed() != 2 {
		t.Fatalf("刚问过还问了 %d 次（问额度存储 %d 次）", n, q.claims)
	}

	q.mu.Lock()
	q.allow = 3
	q.mu.Unlock()
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	l = h.link(2)
	h.settle(c)
	ask := l.lines("control_request/get_usage")[0]
	h.respond(c, l, ask["request_id"].(string), "", "no subscription")
	if _, usages := q.got(); len(usages) != 1 {
		t.Fatalf("出错的应答也交了：%+v", usages)
	}
}

func requestOrder(l *fakeLink) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, b := range l.sent {
		_, body, err := bridgeproto.DecodeLenient(b)
		if err != nil {
			continue
		}
		if req, ok := body.(bridgeproto.ControlRequestBody); ok && req.Action != "" {
			out = append(out, string(req.Action))
		}
	}
	return out
}

func (q *fakeQuota) claimed() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.claims
}

func TestQuotaNotAskedOnRelay(t *testing.T) {
	h := newHarness(t)
	q := &fakeQuota{relay: true}
	toolOf(&h.m.deps, sessionproto.HarnessAgy).Quota = q
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.settle(c)
	if _, err := h.m.Request(1, "conv.quota", []byte(`{"conv":"a"}`)); err != errNoSubscription {
		t.Fatalf("中转上问额度：%v", err)
	}
	if n := len(l.lines("control_request/get_usage")); n != 0 {
		t.Fatalf("中转上发了 %d 次 get_usage", n)
	}

	q.mu.Lock()
	q.relay = false
	q.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.quota", []byte(`{"conv":"a"}`))
		done <- err
	}()
	_, id := waitRequest(t, l, "get_usage", 1)
	h.respond(c, l, id, `{}`, "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNoSubscriptionCode(t *testing.T) {
	if errNoSubscription.Code() != sessionproto.CodeNoSubscription {
		t.Fatalf("code %q", errNoSubscription.Code())
	}
}

func (q *fakeQuota) QueryDropped() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.dropped++
}

func (q *fakeQuota) NotifyChanged() {}

func (q *fakeQuota) droppedCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

func TestQuotaAskDroppedWhenProcessEndsUnanswered(t *testing.T) {
	h := newHarness(t)
	q := &fakeQuota{allow: 2}
	toolOf(&h.m.deps, sessionproto.HarnessAgy).Quota = q
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c := h.conv(1, "a")
	h.settle(c)
	if n := len(h.link(0).lines("control_request/get_usage")); n != 1 {
		t.Fatalf("起进程时问了 %d 次", n)
	}
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	if n := q.droppedCount(); n != 1 {
		t.Fatalf("没等到应答就结束：报没问成 %d 次，要 1 次", n)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l := h.link(1)
	h.settle(c)
	ask := l.lines("control_request/get_usage")[0]
	h.respond(c, l, ask["request_id"].(string), `{"subscription":"antigravity","windows":[]}`, "")
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	if n := q.droppedCount(); n != 1 {
		t.Fatalf("答过以后结束也报了没问成：%d 次", n)
	}
}

func TestQuotaAnswersNoProcessWhenProcessEndsFirst(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	done := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.quota", []byte(`{"conv":"a"}`))
		done <- err
	}()
	waitRequest(t, l, "get_usage", 1)
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	select {
	case err := <-done:
		if err != errNoProcess {
			t.Fatalf("进程先结束时：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("进程结束了，conv.quota 还在等")
	}
}
