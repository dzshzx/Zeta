package claudestore

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// UsageBucket 按模型与速率档（"" 或 "fast"）分桶累计子代理用量，避免同一模型的普通与快速请求混算。
type UsageBucket struct {
	Model string
	Speed string
}

// SubagentUsage 是 Claude Code 会话的子代理用量索引：发起它的调用 id → 子代理的记录文件，以及没有 toolUseId 的子代理记录文件；用量读记录时现算。
type SubagentUsage struct {
	byCall    map[string]string
	unmatched []string
	counted   map[string]bool
}

// LoadSubagentUsage 读 Claude Code 记录 path 的会话目录里 subagents 下各子代理（含工作流派出的）的 meta（只认真实路径在会话目录里的）。
func LoadSubagentUsage(projectsDir, path string) *SubagentUsage {
	session, ok := SessionDir(projectsDir, path)
	if !ok {
		return nil
	}
	dir := fsutil.JoinPath(session, "subagents")
	if !fsutil.IsDirFollow(dir) || !strings.HasPrefix(fsutil.RealPath(dir), session+"/") {
		return nil
	}
	s := &SubagentUsage{byCall: map[string]string{}, counted: map[string]bool{}}
	for _, d := range agentRecordDirs(dir) {
		_ = EachSubagent(d, func(_, file string, meta fsutil.Obj) bool {
			if toolUse := fsutil.AsString(meta["toolUseId"]); toolUse != "" {
				s.byCall[toolUse] = file
			} else {
				s.unmatched = append(s.unmatched, file)
			}
			return true
		})
	}
	return s
}

func (s *SubagentUsage) Has(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.byCall[id]
	return ok
}

func (s *SubagentUsage) Add(id string, into map[UsageBucket]ctxusage.APITokens) {
	if s == nil {
		return
	}
	s.total(id, into, map[string]bool{})
}

// UnmatchedModels 汇总未归属到具体 tool_use_id 的子代理（连同其嵌套子代理）的用量。
func (s *SubagentUsage) UnmatchedModels() map[UsageBucket]ctxusage.APITokens {
	if s == nil || len(s.unmatched) == 0 {
		return nil
	}
	// 工作流一次能派几十个子代理、记录合计上百 MB，所以同时读几份
	type result struct {
		models   map[UsageBucket]ctxusage.APITokens
		children []string
	}
	var files []string
	for _, file := range s.unmatched {
		if !s.counted[file] {
			s.counted[file] = true
			files = append(files, file)
		}
	}
	results := make([]result, len(files))
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, file := range files {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			m := map[UsageBucket]ctxusage.APITokens{}
			results[i] = result{m, s.readAgent(file, m)}
		})
	}
	wg.Wait()
	models := map[UsageBucket]ctxusage.APITokens{}
	seen := map[string]bool{}
	for _, r := range results {
		for k, v := range r.models {
			models[k] = models[k].Add(v)
		}
		for _, child := range r.children {
			s.total(child, models, seen)
		}
	}
	if len(models) == 0 {
		return nil
	}
	return models
}

func (s *SubagentUsage) total(toolUse string, into map[UsageBucket]ctxusage.APITokens, seen map[string]bool) {
	file, ok := s.byCall[toolUse]
	if !ok || seen[toolUse] {
		return
	}
	seen[toolUse] = true
	if s.counted != nil {
		s.counted[file] = true
	}
	for _, child := range s.readAgent(file, into) {
		s.total(child, into, seen)
	}
}

type agentLine struct {
	Message struct {
		ID      string              `json:"id"`
		Model   string              `json:"model"`
		Usage   *ctxusage.APITokens `json:"usage"`
		Content jsontext.Value      `json:"content"`
	} `json:"message"`
}

func normalizeAPITokens(u ctxusage.APITokens) ctxusage.APITokens {
	if u.Speed != "fast" {
		u.Speed = ""
	}
	if u.CacheCreation != nil && u.CacheCreation.Ephemeral5m <= 0 && u.CacheCreation.Ephemeral1h <= 0 {
		u.CacheCreation = nil
	}
	return u
}

func (s *SubagentUsage) readAgent(file string, into map[UsageBucket]ctxusage.APITokens) (children []string) {
	f, err := fsutil.OpenFile(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	type counted struct {
		model  string
		tokens ctxusage.APITokens
	}
	byID := map[string]counted{}
	lr := fsutil.NewLineReader(f)
	for n := 0; ; n++ {
		line, ok := lr.Next()
		if !ok {
			break
		}
		var l agentLine
		if !fsutil.Has(line, `"type":"assistant"`) || jsonv2.Unmarshal(line, &l) != nil {
			continue
		}
		children = append(children, s.calls(l.Message.Content)...)
		m := l.Message
		if m.Usage == nil || !RealModel(m.Model) {
			continue
		}
		id := m.ID
		if id == "" {
			id = "#" + strconv.Itoa(n)
		}
		byID[id] = counted{m.Model, normalizeAPITokens(*m.Usage)}
	}
	for _, c := range byID {
		k := UsageBucket{Model: c.model, Speed: c.tokens.Speed}
		into[k] = into[k].Add(c.tokens)
	}
	return children
}

func (s *SubagentUsage) calls(content jsontext.Value) []string {
	if !bytes.Contains(content, []byte(`"tool_use"`)) {
		return nil
	}
	var blocks []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if jsonv2.Unmarshal(content, &blocks) != nil {
		return nil
	}
	var out []string
	for _, b := range blocks {
		if b.Type == "tool_use" && s.Has(b.ID) {
			out = append(out, b.ID)
		}
	}
	return out
}
