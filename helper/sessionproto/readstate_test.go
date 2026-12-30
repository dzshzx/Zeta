package sessionproto

import "testing"

func TestReadStateEntryAndParse(t *testing.T) {
	if (ReadStateEntry{}).IsUnread() {
		t.Fatal("空条目不应为未读")
	}
	if !(ReadStateEntry{}).Empty() {
		t.Fatal("零值条目应为空")
	}
	if !(ReadStateEntry{TurnEnd: 100, SeenAt: 99}).IsUnread() {
		t.Fatal("TurnEnd > SeenAt 应为未读")
	}
	if (ReadStateEntry{TurnEnd: 100, SeenAt: 100}).IsUnread() {
		t.Fatal("SeenAt == TurnEnd 应为已读")
	}
	if (ReadStateEntry{TurnEnd: 0, SeenAt: 100}).IsUnread() {
		t.Fatal("TurnEnd == 0 不应为未读")
	}

	u, err := ParseReadStateUpdate([]byte(`{"type":"readstate.update","entries":{"s1":{"turn_end":50,"turn_outcome":"done","turn_preview":"ok"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !u.Entries["s1"].IsUnread() || u.Entries["s1"].TurnPreview != "ok" {
		t.Fatalf("解析结果不符：%+v", u)
	}
	empty, err := ParseReadStateUpdate([]byte(`{"type":"readstate.update","full":true}`))
	if err != nil || empty.Entries == nil || len(empty.Entries) != 0 {
		t.Fatalf("缺 entries 时应初始化为空 map：u=%+v err=%v", empty, err)
	}
}
