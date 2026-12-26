package transcript

import "testing"

func TestLookActAndHint(t *testing.T) {
	cases := []struct {
		name, input string
		act         ToolAct
		hint        string
	}{
		{"read_file", `{"file_path":"/w/a.go"}`, ActRead, ""},
		{"grep_search", `{"pattern":"x"}`, ActSearch, ""},
		{"find_by_name", `{"pattern":"*.go"}`, ActSearch, ""},
		{"edit_file", `{"file_path":"/w/a.go","old_string":"a","new_string":"b"}`, ActEdit, ""},
		{"write_file", `{"file_path":"/w/a.go","content":"a"}`, ActEdit, ""},
		{"read_url_content", `{"url":"https://example.com/a"}`, ActWeb, ""},
		{"run_command", `{"command":"cd /w && go test ./...","description":"跑测试"}`, ActRun, "go test ./..."},
		{"run_command", `{"command":"go vet ./..."}`, ActRun, ""},
		{"invoke_subagent", `{"description":"查一查"}`, "", ""},
		{"update_steps", `{"steps":[]}`, "", ""},
		{"mcp__zeta-phone-use__screen", `{}`, ActScreen, ""},
		{"mcp__zeta-phone-use__tap", `{"node":3}`, ActPhone, ""},
		{"mcp__zeta-phone-use__browser", `{"action":"open"}`, ActBrowser, ""},
		{"mcp__zeta-phone-use__run_gui_task", `{"task":"打开设置"}`, "", ""},
		{"call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"run_gui_task","Arguments":{"task":"打开设置"}}`, "", ""},
		{"mcp__other__tap", `{}`, "", ""},
	}
	for _, c := range cases {
		look := PresentLook(c.name, []byte(c.input), "")
		if look.Act != c.act || look.Hint != c.hint {
			t.Errorf("%s %s：类别 %q、灰字 %q，应为 %q、%q", c.name, c.input, look.Act, look.Hint, c.act, c.hint)
		}
	}
}
