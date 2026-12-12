package conv

import "testing"

func TestHistoryPeerItem(t *testing.T) {
	peerMsg := histUser("", "README 已改正")
	peerMsg.Peer = "home-repo-e8"
	res := HistoryResult{Events: []HistoryEvent{peerMsg, histUser("u1", "a")}}
	items := readHistory(res, "/s.jsonl", "h", false).reducer.Items
	if len(items) != 2 || items[0].Peer != "home-repo-e8" || items[0].Text != "README 已改正" || items[1].Peer != "" {
		t.Fatalf("条目 %+v", items)
	}
}

func TestHistoryHookContextNotice(t *testing.T) {
	res := HistoryResult{Events: []HistoryEvent{histUser("u1", "a"), histHook("SessionStart", "仓库信息")}}
	items := readHistory(res, "/s.jsonl", "h", false).reducer.Items
	if len(items) != 2 || items[1].Kind != "notice" || items[1].Code != "noticeHookContext" ||
		items[1].Args["event"] != "SessionStart" || items[1].Args["text"] != "仓库信息" || items[1].Text != "" {
		t.Fatalf("条目 %+v", items)
	}
}
