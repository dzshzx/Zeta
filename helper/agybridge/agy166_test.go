package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func sendSessionInfoUpdate(h *inProcBridge, sid, title string) {
	h.t.Helper()
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "session_info_update",
				"title":         title,
			},
		},
	})
}

func waitACPFenceNoTitleChange(h *inProcBridge, sid, markerCmd, context string) {
	h.t.Helper()
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "available_commands_update",
				"availableCommands": []any{
					map[string]any{"name": markerCmd, "description": "fence"},
				},
			},
		},
	})
	h.waitOut("ACP 栅栏 "+markerCmd, func(ev map[string]any) bool {
		if busEvKind(ev) == bridgeproto.KindSessionTitleChanged {
			h.t.Fatalf("%s 不应发出 session_title_changed: %v", context, ev)
		}
		if busEvKind(ev) != bridgeproto.KindCommandsUpdated {
			return false
		}
		cmds, _ := busEvPayload(ev)["commands"].([]any)
		if len(cmds) != 1 {
			return false
		}
		c, _ := cmds[0].(map[string]any)
		return c["name"] == markerCmd
	})
}

func TestSessionInfoUpdateRespectsManualRenameClearAndDelete(t *testing.T) {
	const (
		oldSID = "11111111-1111-4111-8111-111111111111"
		newSID = "22222222-2222-4222-8222-222222222222"
	)
	h := startInProcBridge(t, oldSID)
	oldBrain := filepath.Join(h.b.agyDir, "brain", oldSID)
	if err := os.MkdirAll(oldBrain, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("before_manual_rename", func(t *testing.T) {
		sendSessionInfoUpdate(h, oldSID, "初始自动标题")
		ev := h.waitOut("initial title change", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindSessionTitleChanged
		})
		if got := busEvPayload(ev)["title"]; got != "初始自动标题" {
			t.Fatalf("initial title event = %v, want 初始自动标题", got)
		}
		if got := agystore.ReadZetaMeta(h.b.agyDir, oldSID).Title; got != "初始自动标题" {
			t.Fatalf("ReadZetaMeta before rename = %q, want 初始自动标题", got)
		}
	})

	t.Run("late_update_ignored_after_manual_rename", func(t *testing.T) {
		agystore.WriteZetaMeta(h.b.agyDir, oldSID, agystore.ZetaMeta{Title: "手动标题"})
		h.sendStdin(busControlReq("ren-1", bridgeproto.ControlRenameSession, func(r *bridgeproto.ControlRequestBody) {
			r.Title = "手动标题"
		}))
		h.waitControlReply("ren-1")

		sendSessionInfoUpdate(h, oldSID, "自动后台标题")
		waitACPFenceNoTitleChange(h, oldSID, "fence_after_rename", "手动改名后")
		if got := agystore.ReadZetaMeta(h.b.agyDir, oldSID).Title; got != "手动标题" {
			t.Fatalf("ReadZetaMeta after late update = %q, want 手动标题", got)
		}
	})

	newBrain := filepath.Join(h.b.agyDir, "brain", newSID)
	t.Run("clear_resets_manual_rename_guard", func(t *testing.T) {
		if err := os.MkdirAll(newBrain, 0o755); err != nil {
			t.Fatal(err)
		}
		h.sendStdin(busUserText("clear-1", "/clear"))
		closeReq := h.waitACP("session/close", func(m bridgekit.RPCMessage) bool { return m.Method == "session/close" })
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": closeReq.ID, "result": map[string]any{}})
		newReq := h.waitACP("session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
		h.sendACP(map[string]any{
			"jsonrpc": "2.0",
			"id":      newReq.ID,
			"result":  map[string]any{"sessionId": newSID},
		})
		h.waitOut("conversation_reset", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindConversationReset
		})

		sendSessionInfoUpdate(h, newSID, "新会话自动标题")
		ev2 := h.waitOut("new session title change", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindSessionTitleChanged
		})
		if got := busEvPayload(ev2)["title"]; got != "新会话自动标题" {
			t.Fatalf("new session title event = %v, want 新会话自动标题", got)
		}
		if got := agystore.ReadZetaMeta(h.b.agyDir, newSID).Title; got != "新会话自动标题" {
			t.Fatalf("ReadZetaMeta for new session = %q, want 新会话自动标题", got)
		}
	})

	t.Run("deleted_session_does_not_recreate_brain_dir", func(t *testing.T) {
		if _, err := agystore.Delete(h.b.agyDir, newSID); err != nil {
			t.Fatalf("Delete(newSID): %v", err)
		}
		sendSessionInfoUpdate(h, newSID, "删除后自动标题")
		h.waitOut("deleted session title event", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindSessionTitleChanged
		})
		if _, err := os.Lstat(newBrain); !os.IsNotExist(err) {
			t.Fatalf("deleted session brain dir recreated: err=%v", err)
		}
		if agystore.HasSessionData(h.b.agyDir, newSID) {
			t.Fatal("HasSessionData = true after Delete + session_info_update")
		}
	})

	t.Run("closing_bridge_ignores_update", func(t *testing.T) {
		var out, acpOut bytes.Buffer
		closingBridge := newTestBridge(&out, &acpOut)
		closingBridge.agyDir = agystore.Dir(t.TempDir())
		closingBridge.SetSessionID(oldSID)
		if err := os.MkdirAll(filepath.Join(closingBridge.agyDir, "brain", oldSID), 0o755); err != nil {
			t.Fatal(err)
		}
		closingBridge.Closing.Store(true)
		closingBridge.onSessionInfoUpdate(json.RawMessage(`{"title":"关闭中标题"}`))
		if out.Len() != 0 || closingBridge.title != "" || agystore.ReadZetaMeta(closingBridge.agyDir, oldSID).Title != "" {
			t.Fatalf("closing bridge handled session_info_update: out=%q title=%q meta=%q",
				out.String(), closingBridge.title, agystore.ReadZetaMeta(closingBridge.agyDir, oldSID).Title)
		}
	})
}
