package chatview

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestStepDetail(t *testing.T) {
	if got := stepDetail("  ls  ", "\n结果\n"); got != "ls\n\n结果" {
		t.Errorf("详情 %q", got)
	}
	if got := stepDetail("", "结果"); got != "结果" {
		t.Errorf("没有说明时 %q", got)
	}
	long := strings.Repeat("长", maxResultRunes+5)
	if got := stepDetail("", long); !strings.HasSuffix(got, "\n…") || len([]rune(got)) != maxResultRunes+2 {
		t.Errorf("长结果没截断：%d 字", len([]rune(got)))
	}
}

func TestAllTranscriptIconsAndPhoneToolsMapped(t *testing.T) {
	allIcons := []transcript.ToolIcon{
		transcript.IconTerminal,
		transcript.IconFile,
		transcript.IconFolder,
		transcript.IconImage,
		transcript.IconVideo,
		transcript.IconAudio,
		transcript.IconCode,
		transcript.IconSheet,
		transcript.IconSlide,
		transcript.IconPdf,
		transcript.IconArchive,
		transcript.IconEdit,
		transcript.IconSearch,
		transcript.IconGlobe,
		transcript.IconAgent,
		transcript.IconChecklist,
		transcript.IconQuestion,
		transcript.IconSparkle,
		transcript.IconTimer,
		transcript.IconPuzzle,
		transcript.IconPhone,
		transcript.IconTap,
		transcript.IconSwipe,
		transcript.IconLink,
		transcript.IconSettings,
		transcript.IconInfo,
		transcript.IconClipboard,
		transcript.IconDelete,
		transcript.IconWrench,
	}
	for _, ic := range allIcons {
		svg, ok := toolIcons[ic]
		if !ok || svg == nil {
			t.Errorf("transcript.ToolIcon %q 未在 Windows toolIcons 中映射", ic)
		}
		if ic != transcript.IconWrench && toolIcon(string(ic)) == iconWrench {
			t.Errorf("transcript.ToolIcon %q 意外退化为 iconWrench", ic)
		}
	}

	// 验证 25+ 手机工具自动继承 helper/transcript/present.go 的中英文标题与语义图标，不再退化为裸英文「手机 · <tool>」。
	phoneTools := []string{
		"shell", "release_gui", "run_gui_task", "screen", "tap", "long_press", "swipe", "scroll",
		"type_text", "press_key", "wait", "open_app", "show_to_user", "screen_record",
		"browser", "clipboard", "find_apps", "device_state", "media", "clock",
		"system_setting", "app_control", "device_info", "logcat", "app_tools", "app_tool",
		"edit_note", "search_personal", "view_media", "edit_calendar",
		"create_scheduled_task", "list_scheduled_tasks", "update_scheduled_task",
		"delete_scheduled_task", "run_scheduled_task", "report_scheduled_run",
	}
	for _, tool := range phoneTools {
		look := transcript.PresentLook("mcp__zeta-phone-use__"+tool, json.RawMessage(`{}`), "")
		zh := look.TitleIn("zh-CN")
		en := look.TitleIn("en")
		if zh == "" || strings.Contains(zh, tool) {
			t.Errorf("手机工具 %s 中文标题退化为裸英文：%q", tool, zh)
		}
		if en == "" || strings.Contains(en, "Phone · "+tool) {
			t.Errorf("手机工具 %s 英文标题退化：%q", tool, en)
		}
		if svg := toolIcon(string(look.Icon)); svg == nil || svg == iconWrench {
			t.Errorf("手机工具 %s 图标 %q 未映射为语义图标", tool, look.Icon)
		}
	}

	// 验证 run_gui_task 独立成卡（Act==""）、图标为 IconSparkle 且展示 task 首行摘要。
	guiLook := transcript.PresentLook("mcp__zeta-phone-use__run_gui_task", json.RawMessage(`{"task":"打开设置\n第二行"}`), "")
	if guiLook.Icon != transcript.IconSparkle || toolIcon(string(guiLook.Icon)) != iconSparkle {
		t.Errorf("run_gui_task 图标应映射到 iconSparkle，实际 %q", guiLook.Icon)
	}
	if guiLook.Act != "" || guiLook.PhoneTool != "run_gui_task" {
		t.Errorf("run_gui_task 应独立成卡且保留 PhoneTool，实际 act=%q phoneTool=%q", guiLook.Act, guiLook.PhoneTool)
	}
	if got := guiLook.TitleIn("zh-CN"); !strings.Contains(got, "打开设置") || strings.Contains(got, "第二行") {
		t.Errorf("run_gui_task 中文标题摘要异常：%q", got)
	}
	if got := guiLook.TitleIn("en"); !strings.Contains(got, "打开设置") || strings.Contains(got, "Phone · run_gui_task") {
		t.Errorf("run_gui_task 英文标题摘要异常：%q", got)
	}
}
