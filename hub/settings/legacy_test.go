package settings

import (
	"encoding/json"
	"testing"
)

func TestDecodeArchivedAutomationsTolerantAndDedup(t *testing.T) {
	raw := `[
		"not-an-object",
		123,
		null,
		{"id":"active-1","name":"Active","harness":"agy","enabled":true,"archived":false},
		{"id":"","name":"Empty ID","harness":"claude","archived":true},
		{"id":"   ","name":"Blank ID","harness":"claude","archived":true},
		{"id":"arch-1","name":"First","prompt":"p1","harness":"claude","enabled":true,"archived":true},
		{"id":" arch-1 ","name":"Duplicate","prompt":"p2","harness":"claude","enabled":true,"archived":true},
		{"id":"arch-2","name":"Second","prompt":"p3","backend":"r-1","harness":"claude","enabled":false,"archived":true}
	]`
	got := decodeArchivedAutomations(raw)
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2: %+v", len(got), got)
	}
	if got[0].ID != "arch-1" || got[0].Name != "First" || got[0].Enabled || !got[0].Archived {
		t.Fatalf("got[0] = %+v, want arch-1/First/disabled/archived", got[0])
	}
	if got[1].ID != "arch-2" || got[1].Backend != "r-1" || got[1].Enabled || !got[1].Archived {
		t.Fatalf("got[1] = %+v, want arch-2/r-1/disabled/archived", got[1])
	}
	if got := decodeArchivedAutomations("   "); got != nil {
		t.Fatalf("blank raw should return nil, got %+v", got)
	}
	if got := decodeArchivedAutomations("{not-array"); got != nil {
		t.Fatalf("malformed outer array should return nil, got %+v", got)
	}
}

func TestArchivedScheduledTasksAndNotifyRulesSkipCorruptEntries(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tasksJSON := `[
		{"broken": 1, "id": 123},
		{"id":"t1","name":"Task 1","harness":"claude","enabled":true,"archived":true},
		{"id":"t1","name":"Task 1 Dup","harness":"claude","enabled":true,"archived":true},
		{"id":" ","name":"Blank","harness":"claude","archived":true},
		{"id":"t2","name":"Active","harness":"agy","enabled":true,"archived":false}
	]`
	if err := s.store.SetString(keyScheduledTasks, tasksJSON); err != nil {
		t.Fatal(err)
	}
	rulesJSON := `[
		"bad-item",
		{"id":"r1","name":"Rule 1","harness":"claude","enabled":true,"archived":true}
	]`
	if err := s.store.SetString(keyNotifyRules, rulesJSON); err != nil {
		t.Fatal(err)
	}

	tasks := s.ArchivedScheduledTasks()
	if len(tasks) != 1 || tasks[0].ID != "t1" || tasks[0].Enabled || !tasks[0].Archived {
		t.Fatalf("ArchivedScheduledTasks = %+v", tasks)
	}
	rules := s.ArchivedNotifyRules()
	if len(rules) != 1 || rules[0].ID != "r1" || rules[0].Enabled || !rules[0].Archived {
		t.Fatalf("ArchivedNotifyRules = %+v", rules)
	}
}

func TestMigrateAutomationListEntryStripsAllowAllOnArchivedClaude(t *testing.T) {
	list := `[
		{"id":"old-implicit","name":"Implicit","prompt":"p1","enabled":true,"allowAll":true},
		{"id":"old-explicit","name":"Explicit","prompt":"p2","harness":"CLAUDE","enabled":true,"allowAll":true},
		{"id":"active-agy","name":"Agy","prompt":"p3","harness":"agy","enabled":true,"allowAll":true}
	]`
	rawEntry, err := encodeTypedEntry(typeString, list)
	if err != nil {
		t.Fatal(err)
	}
	upgraded, err := migrateAutomationListEntry(rawEntry)
	if err != nil {
		t.Fatalf("migrateAutomationListEntry: %v", err)
	}
	var outText string
	if err := decodeTypedEntry(upgraded, typeString, &outText); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(outText), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("len(items) = %d, want 3: %+v", len(items), items)
	}
	for _, i := range []int{0, 1} {
		it := items[i]
		if it["harness"] != "claude" || it["enabled"] != false || it["archived"] != true {
			t.Fatalf("archived item[%d] unexpected: %+v", i, it)
		}
		if _, exists := it["allowAll"]; exists {
			t.Fatalf("archived item[%d] must strip allowAll: %+v", i, it)
		}
	}
	if items[2]["harness"] != "agy" || items[2]["enabled"] != true || items[2]["allowAll"] != true {
		t.Fatalf("active agy item must remain intact: %+v", items[2])
	}
}
