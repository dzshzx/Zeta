package appversion

import "testing"

func TestSourceRef(t *testing.T) {
	for _, c := range []struct{ name, ref, url string }{
		{"0.7.6", "v0.7.6", Repo + "/tree/v0.7.6"},
		{"0.7.7-dev.3+gabc1234", "abc1234", Repo + "/tree/abc1234"},
		{"未知", "", Repo},
		{"0.7.6-rc1", "", Repo},
	} {
		if got := SourceRef(c.name); got != c.ref {
			t.Errorf("SourceRef(%q) = %q，要 %q", c.name, got, c.ref)
		}
		if got := SourceURL(c.name); got != c.url {
			t.Errorf("SourceURL(%q) = %q，要 %q", c.name, got, c.url)
		}
	}
}
