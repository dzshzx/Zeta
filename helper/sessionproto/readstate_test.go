package sessionproto

import "testing"

func TestReadStateEntry(t *testing.T) {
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
}
