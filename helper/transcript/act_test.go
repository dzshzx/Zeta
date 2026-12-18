package transcript

import "testing"

func TestLookActAndHint(t *testing.T) {
	cases := []struct {
		name, input string
		act         ToolAct
		hint        string
	}{
		{"Read", `{"file_path":"/w/a.go"}`, ActRead, ""},
		{"Grep", `{"pattern":"x"}`, ActSearch, ""},
		{"Glob", `{"pattern":"*.go"}`, ActSearch, ""},
		{"Edit", `{"file_path":"/w/a.go","old_string":"a","new_string":"b"}`, ActEdit, ""},
		{"Write", `{"file_path":"/w/a.go","content":"a"}`, ActEdit, ""},
		{"WebFetch", `{"url":"https://example.com/a"}`, ActWeb, ""},
		{"Bash", `{"command":"cd /w && go test ./...","description":"跑测试"}`, ActRun, "go test ./..."},
		{"Bash", `{"command":"go vet ./..."}`, ActRun, ""},
		{"Agent", `{"description":"查一查"}`, "", ""},
		{"TodoWrite", `{"todos":[]}`, "", ""},
		{"mcp__zeta-phone-use__screen", `{}`, ActScreen, ""},
		{"mcp__zeta-phone-use__tap", `{"node":3}`, ActPhone, ""},
		{"mcp__zeta-phone-use__browser", `{"action":"open"}`, ActBrowser, ""},
		{"mcp__other__tap", `{}`, "", ""},
	}
	for _, c := range cases {
		look := PresentLook(c.name, []byte(c.input), "")
		if look.Act != c.act || look.Hint != c.hint {
			t.Errorf("%s %s：类别 %q、灰字 %q，应为 %q、%q", c.name, c.input, look.Act, look.Hint, c.act, c.hint)
		}
	}
}
