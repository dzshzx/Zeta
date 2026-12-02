package conv

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestAgyLiveUsagePollsSwarmAndDeduplicatesHistory(t *testing.T) {
	var (
		mu       sync.Mutex
		curUsage = usage.ExternalUsage{
			MainTotal:       usage.Tokens{Input: 1000, Output: 100, CacheRead: 2000},
			MainLatestModel: "gemini-4-neon-high",
			Children: map[string]usage.Tokens{
				"gemini-4-hydrogen-high": {Input: 500, Output: 50, CacheRead: 1000},
			},
		}
		working = true
	)

	updates := make(chan usage.Usage, 32)
	send := func(_ int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			return
		}
		var env struct {
			Type  string       `json:"type"`
			Usage *usage.Usage `json:"usage"`
		}
		if json.Unmarshal(b, &env) == nil && env.Type == "conv.state" && env.Usage != nil {
			select {
			case updates <- *env.Usage:
			default:
			}
		}
	}

	historyOut := `{"type":"zeta_history","skipped":0,"model":"gemini-4-neon-high","usage_baseline":{"main":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":2000,"cache_creation_input_tokens":0},"children":{"gemini-4-hydrogen-high":{"input_tokens":500,"output_tokens":50,"cache_read_input_tokens":1000,"cache_creation_input_tokens":0}}}}` + "\n" +
		`{"type":"user","message":{"content":[{"type":"text","text":"start"}]}}` + "\n" +
		`{"type":"assistant","message":{"id":"a1","model":"gemini-4-neon-high","usage":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":2000,"cache_creation_input_tokens":0},"content":[{"type":"text","text":"ok"}]}}` + "\n" +
		`{"type":"subagent_usage","tool_use_id":"agy-children","models":[{"model":"gemini-4-hydrogen-high","usage":{"input_tokens":500,"output_tokens":50,"cache_read_input_tokens":1000,"cache_creation_input_tokens":0}}]}` + "\n"

	c := New("c-live-usage", Spec{
		Harness: sessionproto.HarnessAgy,
		Session: "11111111-1111-1111-1111-111111111111",
		File:    "/tmp/fake-transcript.jsonl",
	}, Deps{
		History: func(_ ...string) ([]byte, error) { return []byte(historyOut), nil },
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				Swarm: func(session string) *agystore.SwarmSnapshot {
					mu.Lock()
					w := working
					mu.Unlock()
					status, wc := "waiting", 0
					if w {
						status, wc = "working", 1
					}
					return &agystore.SwarmSnapshot{
						SwarmID:      session,
						WorkingCount: wc,
						Members:      []agystore.SwarmMemberDetail{{Name: "alpha", Status: status}},
					}
				},
				LiveUsage: func(_ string) *usage.ExternalUsage {
					mu.Lock()
					cp := usage.ExternalUsage{
						MainTotal:       curUsage.MainTotal,
						MainLatestModel: curUsage.MainLatestModel,
						Children:        map[string]usage.Tokens{},
					}
					for k, v := range curUsage.Children {
						cp.Children[k] = v
					}
					mu.Unlock()
					return &cp
				},
			},
		},
		SwarmPoll:     20 * time.Millisecond,
		LiveUsagePoll: 15 * time.Millisecond,
	}, send)
	defer func() {
		c.close()
		c.bg.Wait()
	}()

	if err := c.Hold(1, "w1", Options{}); err != nil {
		t.Fatal(err)
	}

	waitForTotal := func(want usage.Tokens) usage.Usage {
		t.Helper()
		deadline := time.After(3 * time.Second)
		var last usage.Usage
		for {
			select {
			case u := <-updates:
				last = u
				if u.Total == want {
					return u
				}
			case <-deadline:
				t.Fatalf("等待用量 total=%+v 超时，最后收到 %+v", want, last)
			}
		}
	}

	// 1. 历史载入后与基线一致，不应重复计算（1000+500=1500）
	base := waitForTotal(usage.Tokens{Input: 1500, Output: 150, CacheRead: 3000})
	if base.TotalCost == nil || !base.CostEstimated {
		t.Fatalf("历史基线费用异常：%+v", base)
	}

	// 2. 模拟存活进程下 swarm 成员实时产出新步数，主会话用量应自动轮询并实时累加
	if _, err := c.Call(func() (any, error) {
		c.proc = &process{link: &fakeLink{key: "k1"}}
		c.refreshSwarm()
		c.syncLiveUsagePoll()
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	curUsage.Children["gemini-4-hydrogen-high"] = usage.Tokens{Input: 1500, Output: 150, CacheRead: 5000}
	mu.Unlock()

	updated := waitForTotal(usage.Tokens{Input: 2500, Output: 250, CacheRead: 7000})
	if updated.TotalCost == nil || *updated.TotalCost <= *base.TotalCost {
		t.Fatalf("实时子会话更新后费用应增长：before=%v after=%v", base.TotalCost, updated.TotalCost)
	}

	if _, err := c.Call(func() (any, error) {
		c.proc = nil
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	working = false
	mu.Unlock()
}

func TestAgyLiveUsageRetriesPendingRefreshWhenInFlight(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var (
		mu    sync.Mutex
		calls int
		value = usage.ExternalUsage{
			MainTotal:       usage.Tokens{Input: 100, Output: 10, CacheRead: 0},
			MainLatestModel: "gemini-4-neon-high",
		}
	)

	updates := make(chan usage.Usage, 16)
	send := func(_ int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			return
		}
		var env struct {
			Type  string       `json:"type"`
			Usage *usage.Usage `json:"usage"`
		}
		if json.Unmarshal(b, &env) == nil && env.Type == "conv.state" && env.Usage != nil {
			select {
			case updates <- *env.Usage:
			default:
			}
		}
	}

	c := New("c-live-pending", Spec{
		Harness: sessionproto.HarnessAgy,
		Session: "88888888-8888-8888-8888-888888888888",
	}, Deps{
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				LiveUsage: func(_ string) *usage.ExternalUsage {
					mu.Lock()
					calls++
					n := calls
					cp := value
					mu.Unlock()
					if n == 1 {
						close(firstStarted)
						<-releaseFirst
					}
					return &cp
				},
			},
		},
		LiveUsagePoll: time.Hour,
	}, send)
	defer func() {
		c.close()
		c.bg.Wait()
	}()

	if err := c.Hold(1, "w1", Options{}); err != nil {
		t.Fatal(err)
	}

	// 启动第一次异步读取并卡在读盘途中
	if _, err := c.Call(func() (any, error) {
		c.refreshLiveUsage()
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	<-firstStarted

	// 磁盘已写入最终步数，且会话空闲并触发终态 refreshLiveUsage（此时 reading == true，应挂起 pending）
	mu.Lock()
	value.MainTotal = usage.Tokens{Input: 450, Output: 45, CacheRead: 900}
	mu.Unlock()
	if _, err := c.Call(func() (any, error) {
		c.refreshLiveUsage()
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	// 放行第一次在途旧读取；回调完成后应自动补读一次，拿到最终 450/45/900
	close(releaseFirst)

	want := usage.Tokens{Input: 450, Output: 45, CacheRead: 900}
	deadline := time.After(3 * time.Second)
	var last usage.Usage
	for {
		select {
		case u := <-updates:
			last = u
			if u.Total == want {
				return
			}
		case <-deadline:
			t.Fatalf("等待终态补刷 total=%+v 超时，最后收到 %+v", want, last)
		}
	}
}

func TestProcessStartedIgnoresCompactPercentWhenHarnessLacksAutoCompact(t *testing.T) {
	c := New("c-agy-compact", Spec{
		Harness: sessionproto.HarnessAgy,
	}, Deps{}, nil)
	defer c.close()

	var got usage.Usage
	var reported int64 = 180_000
	if _, err := c.Call(func() (any, error) {
		p := newProcess()
		p.link = &fakeLink{}
		c.processStarted(p, nil, 70)
		c.usage.ContextUsageAnswered([]byte(`{"response":{"maxTokens":200000,"isAutoCompactEnabled":true,"autoCompactThreshold":180000}}`))
		got = c.usage.SnapshotFor(nil, c.harness)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	if got.CompactAt == nil || *got.CompactAt != reported {
		t.Fatalf("agy 不支持自动压缩百分比，CompactAt 应保持 %d，实际 %+v", reported, got)
	}
}
