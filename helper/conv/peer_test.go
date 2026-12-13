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

func TestHistoryHookContextStep(t *testing.T) {
	res := HistoryResult{Events: []HistoryEvent{histUser("u1", "a"), histHook("SessionStart", "仓库信息")}}
	items := readHistory(res, "/s.jsonl", "h", false).reducer.Items
	if len(items) != 2 || items[1].Kind != "work" || len(items[1].Steps) != 1 ||
		items[1].Steps[0].ResultCode != "noticeHookContext" || items[1].Steps[0].ResultArgs["text"] != "仓库信息" || items[1].Text != "" {
		t.Fatalf("条目 %+v", items)
	}
}
