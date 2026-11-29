package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenPhoneAndDynamicSetPhone(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{
		Cwd:       "/workspace",
		Phone:     true,
		MCPConfig: json.RawMessage(`{ "mcpServers": { "phone": { "type": "sdk" } } }`),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].Method() != "conv.open" {
		t.Fatalf("unexpected open calls: %+v", calls)
	}
	if !strings.Contains(calls[0].params, `"phone":true`) ||
		!strings.Contains(calls[0].params, `"mcp_config":"{\"mcpServers\":{\"phone\":{\"type\":\"sdk\"}}}"`) {
		t.Fatalf("conv.open missing phone/mcp_config: %s", calls[0].params)
	}

	// 运行期动态关闭并更新为 JSON 字符串形态的 mcp_config
	if err := conv.SetPhone(context.Background(), OpenOptions{
		Phone:     false,
		MCPConfig: json.RawMessage(`"{\"mcpServers\":{}}"`),
	}); err != nil {
		t.Fatal(err)
	}
	calls = link.took()
	if len(calls) != 1 || calls[0].method != "conv.options" {
		t.Fatalf("expected conv.options, got %+v", calls)
	}
	if strings.Contains(calls[0].params, `"phone":true`) ||
		!strings.Contains(calls[0].params, `"mcp_config":"{\"mcpServers\":{}}"`) {
		t.Fatalf("conv.options payload unexpected: %s", calls[0].params)
	}
}

func (c call) Method() string { return c.method }

func TestPhoneEventsAndMCPReply(t *testing.T) {
	link, client, conv, _ := opened(t)
	type received struct {
		kind string
		raw  string
	}
	var got []received
	client.SetEvents(Events{
		OnPhone: func(c *Conversation, kind string, raw json.RawMessage) {
			if c != conv {
				t.Errorf("unexpected conv %v", c)
			}
			got = append(got, received{kind: kind, raw: string(raw)})
		},
	})

	for _, raw := range []string{
		`{"type":"conv.mcp","conv":"w1","request_id":"req-1","message":{"method":"tools/call"}}`,
		`{"type":"conv.reply","conv":"w1","message_id":"msg-9"}`,
		`{"type":"conv.phone_cancel","conv":"w1"}`,
	} {
		if !client.Handle(line(raw)) {
			t.Fatalf("Handle(%s) = false", raw)
		}
	}
	if len(got) != 3 || got[0].kind != "conv.mcp" || got[1].kind != "conv.reply" || got[2].kind != "conv.phone_cancel" {
		t.Fatalf("phone events = %+v", got)
	}

	if err := conv.MCPReply(context.Background(), "req-1", json.RawMessage(`{"result":{"ok":true}}`)); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.mcp_reply" ||
		!strings.Contains(calls[0].params, `"request_id":"req-1"`) ||
		!strings.Contains(calls[0].params, `"response":{"result":{"ok":true}}`) {
		t.Fatalf("conv.mcp_reply unexpected: %+v", calls)
	}
}

func TestTurnFinishClearsBusyAfterTurnEnding(t *testing.T) {
	_, client, conv, _ := opened(t)
	var stages []string
	var gotAnswer string
	var closedKey, closedSession string

	client.SetEvents(Events{
		OnTurnFinish: func(c *Conversation, turn Turn, answer string, clearBusy func()) {
			if !c.Busy() {
				t.Error("Busy() must still be true when OnTurnFinish begins (turnEnding)")
			}
			stages = append(stages, "ending:"+turn.Outcome)
			gotAnswer = answer
			clearBusy()
			if c.Busy() {
				t.Error("Busy() must be false after clearBusy() (turnFinished)")
			}
			stages = append(stages, "finished:"+turn.Outcome)
		},
		OnClose: func(_ *Conversation, key, session string) {
			closedKey, closedSession = key, session
		},
	})

	client.Handle(line(`{"type":"conv.state","conv":"w1","key":"c1","busy":true}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	client.Handle(line(`{"type":"conv.state","conv":"w1","busy":false}`))
	if !conv.Busy() {
		t.Fatal("Busy() should remain true between conv.state(busy:false) and conv.turn(finished)")
	}
	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"answer","id":"a1","text":"最终答案"}]}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","text":"已完成"}`))

	if conv.Busy() {
		t.Fatal("Busy() should be false after turn finished")
	}
	if len(stages) != 2 || stages[0] != "ending:done" || stages[1] != "finished:done" {
		t.Fatalf("stages = %v", stages)
	}
	if gotAnswer != "最终答案" {
		t.Fatalf("gotAnswer = %q", gotAnswer)
	}

	if err := conv.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if closedKey != "c1" || closedSession != "s1" {
		t.Fatalf("OnClose got key=%q session=%q", closedKey, closedSession)
	}
}
