package conv

import (
	"path/filepath"
	"testing"
)

// none（Antigravity CLI 的不思考）是认得的档位：存得下，重新读也还在；不认得的档位不存。
func TestEffortStoreKeepsNone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "efforts.json")
	store, err := LoadEffortStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("s1", "none"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("s2", "bogus"); err != nil {
		t.Fatal(err)
	}
	if got := store.Get("s1"); got != "none" {
		t.Fatalf("Get(s1) = %q, want none", got)
	}
	reloaded, err := LoadEffortStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get("s1"); got != "none" {
		t.Fatalf("重新读后 Get(s1) = %q, want none", got)
	}
	if got := reloaded.Get("s2"); got != "" {
		t.Fatalf("不认得的档位不该存下：Get(s2) = %q", got)
	}
}
