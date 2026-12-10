package sessionproto

import "testing"

func TestParseBusySendMode(t *testing.T) {
	cases := []struct {
		in   string
		want BusySendMode
	}{
		{"", BusySendAfterStep},
		{"queue", BusySendAfterStep},
		{"after_step", BusySendAfterStep},
		{"  after_step  ", BusySendAfterStep},
		{"unknown", BusySendAfterStep},
		{"steer", BusySendInterrupt},
		{"interrupt", BusySendInterrupt},
		{"  interrupt ", BusySendInterrupt},
		{"after_turn", BusySendAfterTurn},
		{" after_turn ", BusySendAfterTurn},
	}
	for _, tc := range cases {
		if got := ParseBusySendMode(tc.in); got != tc.want {
			t.Errorf("ParseBusySendMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestThinkingPreviewLine(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "   \n\n  ", ""},
		{"strip_markdown", "## **Checking `bridge.go`**\n", "Checking bridge.go"},
		{"line_hysteresis_avoids_short_flash", "First full line about bridge state.\nAnal", "First full line about bridge state."},
		{"line_advances_once_long_enough", "First full line about bridge state.\nAnalysis of engine behavior", "Analysis of engine behavior"},
		{"sentence_advances_in_long_paragraph", "Exploration reports confirm the layout. Evaluating the immediate interruption path.", "Evaluating the immediate interruption path."},
		{"sentence_hysteresis_avoids_short_tail", "Exploration reports confirm the layout. To ", "Exploration reports confirm the layout."},
		{"cjk_sentence_split", "先核对协议定义。接下来检查双端队列渲染与撤回逻辑。", "接下来检查双端队列渲染与撤回逻辑。"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ThinkingPreviewLine(tc.in); got != tc.want {
				t.Errorf("ThinkingPreviewLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
