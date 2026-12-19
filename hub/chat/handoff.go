package chat

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// HandoffCard 是「别处运行」接管卡片的本地化展示结构，由中枢按 occupant、接管状态、
// 失败原因、工具清单与界面语言统一算出，两端直接展示不再各自拼装文案。
type HandoffCard struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Button  string `json:"button"`
	Enabled bool   `json:"enabled"`
	Place   string `json:"place,omitempty"`
}

// SharedNote 是对话被一个进程托管多个对话的服务占着时的说明：核心按工具给出（Occupancy.SharedNoteCode），
// 这一端还不认识时用核心带来的源语言原文，未给出具体工具说明时用不点名工具的说法。
func SharedNote(o sessionproto.Occupancy, locale string) string {
	return o.SharedNoteIn(locale, locales.In(locale).HandoffShared())
}

// BuildHandoffCard 按占用状态 o（还没查到时为 nil）、接管进行中 handing、上次没接过来的原因 problem、
// 该设备的工具描述 harnesses 与界面语言 locale 算出「别处运行」卡片。
func BuildHandoffCard(o *sessionproto.Occupancy, handing bool, problem string, harnesses []sessionproto.HarnessInfo, locale string) HandoffCard {
	msgs := locales.In(locale)
	title := msgs.HandoffTitle()
	var place, summary string
	if o == nil {
		summary = msgs.HandoffQuerying()
	} else {
		if place = OccupantPlace(*o, harnesses, locale); place != "" {
			title = locales.SpaceWide(msgs.HandoffTitleAt(place))
		}
		if o.Shared {
			summary = SharedNote(*o, locale)
		} else {
			summary = occupantSummary(msgs, o.App, derefStr(o.Status), derefStr(o.WaitingFor))
		}
	}
	if problem != "" {
		summary = problem
	}

	button := msgs.HandoffWaitIdle()
	enabled := false
	switch {
	case handing:
		button = msgs.HandoffTaking()
	case o == nil || o.HandsOver || o.Shared:
		button = msgs.HandoffTakeOver()
		enabled = o != nil && o.HandsOver && !o.Shared
	}
	return HandoffCard{
		Title:   title,
		Summary: summary,
		Button:  button,
		Enabled: enabled,
		Place:   place,
	}
}

// OccupantPlace 是占着会话的进程在哪，接在「对话正在」后面：
// 本机的是「本机终端中」「本机的 Zeta 测试版中」，有设备名的是「work-pc 的终端中」，
// 不知道设备时只说应用（「终端中」）；VS Code、Claude 桌面版同样。占着的是某工具自己的应用（AppAgy 或 app == harness）时，
// 说 harnesses 里对应工具的命令行名；占着的是工具的共享服务（AppShared）时说「Codex 共享服务中」。说不出是什么应用时返回空串，由调用方说「别处」。
func OccupantPlace(o sessionproto.Occupancy, harnesses []sessionproto.HarnessInfo, locale string) string {
	msgs := locales.In(locale)
	var what string
	switch o.App {
	case sessionproto.AppTerminal:
		what = msgs.HandoffAppTerminal()
	case sessionproto.AppZeta:
		what = "Zeta"
	case sessionproto.AppZetaDev:
		what = msgs.HandoffAppZetaDev()
	case "claude-vscode":
		what = "VS Code"
	case "claude-desktop":
		what = msgs.HandoffAppClaudeDesktop()
	default:
		shared := o.App == sessionproto.AppShared
		if o.App == "" || o.Harness == "" || (!shared && o.App != sessionproto.AppAgy && o.App != o.Harness) {
			return ""
		}
		info, ok := sessionproto.FindHarness(harnesses, o.Harness)
		if !ok {
			return ""
		}
		if what = info.Names.CLI; shared {
			what = locales.SpaceWide(msgs.HandoffAppShared(info.Names.Title))
		}
	}
	switch {
	case o.Local && o.App == sessionproto.AppTerminal:
		return msgs.HandoffPlaceLocalTerminal()
	case o.Local:
		return locales.SpaceWide(msgs.HandoffPlaceLocal(what))
	case o.Device != "":
		return locales.SpaceWide(msgs.HandoffPlaceDevice(o.Device, what))
	}
	return locales.SpaceWide(msgs.HandoffPlaceApp(what))
}

func occupantSummary(msgs locales.Messages, app, status, waitingFor string) string {
	switch status {
	case sessionproto.StatusIdle:
		if app == sessionproto.AppZeta || app == sessionproto.AppZetaDev {
			return msgs.HandoffIdle(msgs.HandoffEffectZeta())
		}
		return msgs.HandoffIdle(msgs.HandoffEffectOther())
	case sessionproto.StatusWaiting:
		if waitingFor != "" {
			return msgs.HandoffWaitingFor(waitingFor)
		}
		return msgs.HandoffWaiting()
	case sessionproto.StatusUnknown:
		return msgs.HandoffUnknown()
	case sessionproto.StatusShell:
		return msgs.HandoffShell()
	}
	return msgs.HandoffBusy()
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
