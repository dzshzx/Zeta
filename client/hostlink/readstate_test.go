package hostlink

import "testing"

func TestParseReadState(t *testing.T) {
	u, err := ParseReadState([]byte(`{"type":"readstate.update","full":true,"entries":{"s1":{"turn_end":200,"turn_outcome":"done","turn_preview":"hi","seen_at":100},"s2":{"turn_end":200,"seen_at":200}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if u.Type != "readstate.update" || !u.Full || len(u.Entries) != 2 {
		t.Fatalf("unexpected update: %+v", u)
	}
	if u.Entries["s1"].TurnEnd <= u.Entries["s1"].SeenAt || u.Entries["s2"].TurnEnd > u.Entries["s2"].SeenAt {
		t.Fatalf("watermark mismatch: s1=%+v s2=%+v", u.Entries["s1"], u.Entries["s2"])
	}
	if !(ReadStateEntry{}).Empty() || u.Entries["s2"].Empty() {
		t.Fatalf("Empty mismatch")
	}

	rem, err := ParseReadState([]byte(`{"type":"readstate.update","remove":["s1"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if rem.Full || rem.Entries == nil || len(rem.Entries) != 0 || len(rem.Remove) != 1 || rem.Remove[0] != "s1" {
		t.Fatalf("unexpected remove update: %+v", rem)
	}

	if _, err := ParseReadState([]byte(`{bad`)); err == nil {
		t.Fatal("expected error on invalid JSON")
	}
}
