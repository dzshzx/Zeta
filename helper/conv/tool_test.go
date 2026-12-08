package conv

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// imagesHint 是 Claude Code 的对话进程追加的系统提示里打头的发图规矩：没有别的提示时追加的就是它。
var imagesHint = func() string {
	args := harnessdef.Claude.LaunchArgs(harnessdef.Launch{})
	return args[len(args)-1]
}()

// 产物按对话的工具取：工具给了 Artifacts、ReadArtifact 才有，Claude Code 的对话是空的、读不了，也不去问。
func TestArtifactsFollowTheTool(t *testing.T) {
	const (
		sid       = "61111111-1111-1111-1111-111111111111"
		claudeSID = "62222222-2222-2222-2222-222222222222"
	)
	var asked []string
	h := newAgyHarness(t, func(d *Deps) {
		agy := agyTool(d)
		agy.Artifacts = func(session string) []sessionproto.ArtifactInfo {
			asked = append(asked, session)
			return []sessionproto.ArtifactInfo{{Name: "plan.md", Kind: "text"}}
		}
		agy.ReadArtifact = func(session, name string) (sessionproto.ArtifactContent, error) {
			return sessionproto.ArtifactContent{Name: name}, nil
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy", "session": sid})
	h.call(1, "conv.open", map[string]any{"conv": "c", "cwd": "/w", "harness": "claude", "session": claudeSID})

	list, _ := h.call(1, "conv.artifacts", map[string]any{"conv": "a"}).([]sessionproto.ArtifactInfo)
	if len(list) != 1 || list[0].Name != "plan.md" {
		t.Errorf("agy 对话的工件：%v", list)
	}
	if got, err := h.m.Request(1, "conv.artifact_read", []byte(`{"conv":"a","name":"plan.md"}`)); err != nil ||
		got.(sessionproto.ArtifactContent).Name != "plan.md" {
		t.Errorf("agy 对话读工件：%v %v", got, err)
	}

	before := len(asked)
	list, _ = h.call(1, "conv.artifacts", map[string]any{"conv": "c"}).([]sessionproto.ArtifactInfo)
	if list == nil || len(list) != 0 || len(asked) != before {
		t.Errorf("Claude Code 的对话不该有工件、也不该去问：%v，问了 %d 次", list, len(asked)-before)
	}
	if _, err := h.m.Request(1, "conv.artifact_read", []byte(`{"conv":"c","name":"plan.md"}`)); err == nil {
		t.Error("Claude Code 的对话读工件应出错")
	}
}
