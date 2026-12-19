package sessions

import (
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

const SubagentChunk = 4 * 1024 * 1024

// FindSubagent 遍历各工具的 harness 接缝定位发起子代理的工具调用 toolUse（或已知子代理 ID hint）对应的记录。
func FindSubagent(e *harness.Env, toolUse, hint string, sessions []string) (harness.SubagentFound, bool, error) {
	for _, d := range harnessdef.All {
		found, ok, err := harness.Of(d).FindSubagent(e, toolUse, hint, sessions)
		if err != nil || ok {
			return found, ok, err
		}
	}
	return harness.SubagentFound{}, false, nil
}

func locateSubagent(e *harness.Env, req conv.SubagentRequest) (harness.SubagentFound, bool, error) {
	if req.DelegatedSession != "" {
		if !fsutil.IsSessionID(req.DelegatedSession) {
			return harness.SubagentFound{}, false, ErrReadArgs
		}
		path := e.SessionFileFor(req.DelegatedHarness, req.DelegatedSession)
		if path == "" {
			return harness.SubagentFound{}, false, nil
		}
		return harness.SubagentFound{
			Path: path,
			Meta: conv.SubagentMeta{AgentID: req.ToolUse},
		}, true, nil
	}
	if len(req.Sessions) == 0 {
		return harness.SubagentFound{}, false, ErrReadArgs
	}
	return FindSubagent(e, req.ToolUse, req.AgentID, req.Sessions)
}

// ReadSubagent 是子代理查看页的一次增量读：找不到记录时 Missing 为 true；否则返回元数据、读到的位置与强类型事件。
func ReadSubagent(e *harness.Env, req conv.SubagentRequest, chunk int) (conv.SubagentResult, error) {
	if req.Offset < 0 || req.Line < 0 || req.ToolUse == "" || !fsutil.AllOf(req.Sessions, fsutil.IsSessionID) {
		return conv.SubagentResult{}, ErrReadArgs
	}
	found, ok, err := locateSubagent(e, req)
	if err != nil {
		return conv.SubagentResult{}, err
	}
	if !ok {
		return conv.SubagentResult{Missing: true}, nil
	}
	fi, err := os.Stat(found.Path)
	if err != nil {
		if os.IsNotExist(err) && req.DelegatedSession != "" {
			return conv.SubagentResult{Missing: true}, nil
		}
		return conv.SubagentResult{}, err
	}
	offset, line := req.Offset, req.Line
	reset := offset > fi.Size()
	if reset {
		offset, line = 0, 0
	}
	rec := harness.OpenRecord(found.Path)
	read, err := rec.ReadSubagentChunk(e, offset, line, chunk)
	if err != nil {
		return conv.SubagentResult{}, err
	}
	skipped := max(0, len(read.Events)-MaxEvents)
	events := read.Events[skipped:]
	if events == nil {
		events = []conv.SubagentEvent{}
	}
	return conv.SubagentResult{
		File:          found.Path,
		Meta:          found.Meta,
		Offset:        read.NextOffset,
		Line:          read.NextLine,
		More:          read.More,
		Skipped:       skipped,
		Reset:         reset || read.Reset,
		IdleMs:        IdleMillis(found.Path),
		Events:        events,
		FileVersions:  collectMessageImageVersions(req.Cwd, e.Home, assistantTextsFromSubagent(events)),
		SessionExists: collectSessionExists(e, assistantLinkTextsFromSubagent(events)),
	}, nil
}

func assistantTextsFromSubagent(events []conv.SubagentEvent) []string {
	var texts []string
	for _, ev := range events {
		if ev.Type != "assistant" {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "text" && strings.Contains(b.Text, "![") {
				texts = append(texts, b.Text)
			}
		}
	}
	return texts
}

func assistantLinkTextsFromSubagent(events []conv.SubagentEvent) []string {
	var texts []string
	for _, ev := range events {
		if ev.Type != "assistant" {
			continue
		}
		texts = appendAssistantLinkTexts(texts, ev.Message)
	}
	return texts
}

// IdleMillis 是记录和 meta 多久都没动了（毫秒）。
func IdleMillis(path string) int64 {
	newest := 0.0
	for _, p := range []string{path, strings.TrimSuffix(path, ".jsonl") + ".meta.json"} {
		if fi, err := os.Stat(p); err == nil {
			newest = max(newest, fsutil.MtimeOf(fi))
		}
	}
	now := float64(time.Now().UnixNano()) / 1e9
	return max(0, fsutil.Millis(now-newest))
}
