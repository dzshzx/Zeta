package conv

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// 斜杠命令（conv.state 的 commands）：Claude Code 在 initialize 的应答里给，核心滤掉 __ 开头的内部命令，按工作目录记下这台主机上
// 最近一次拿到的（CommandStore），还没起进程时打开对话也直接给出来，输入斜杠命令时不用先等进程起来。

// commandsKept 是记着几个工作目录的命令；多了丢掉最久没更新的。
const commandsKept = 32

// CommandStore 记着各工作目录最近一次拿到的斜杠命令，存在一个文件里（核心目录的 commands.json）。文件丢了、坏了只是少一份提示。
// 同目录的 command-usage.json 保存跨目录的命令使用记录，用于按近期频次与最近使用重排候选列表。
// 几个对话共用一份，方法可以在不同的 goroutine 上调。
type CommandStore struct {
	path      string
	usagePath string
	home      string
	now       func() time.Time

	mu     sync.Mutex
	loaded bool
	byCwd  map[string]*commandEntry
}

// commandEntry 是一个工作目录的命令和更新的先后（越大越新）。
type commandEntry struct {
	Commands json.RawMessage `json:"commands"`
	Seq      int64           `json:"seq"`
}

// NewCommandStore 用文件 path 存命令；第一次用时才读。
func NewCommandStore(path string) *CommandStore {
	var usagePath string
	if path != "" {
		usagePath = filepath.Join(filepath.Dir(path), "command-usage.json")
	}
	return &CommandStore{path: path, usagePath: usagePath}
}

// WithHome 配置主机用户家目录，用于读取 Claude Code 与读写 Codex 原生命令使用记录。
func (s *CommandStore) WithHome(home string) *CommandStore {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.home = home
	s.mu.Unlock()
	return s
}

func (s *CommandStore) nowTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *CommandStore) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.byCwd = map[string]*commandEntry{}
	data, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(data, &s.byCwd)
		if s.byCwd == nil {
			s.byCwd = map[string]*commandEntry{}
		}
	}
}

// commandBucketKey 是工具 harness 在工作目录 cwd 的那一项的键：默认工具（harnessdef.Default，Claude Code）的键只是 cwd，
// 别的工具前面加上「工具名\x00」。
func commandBucketKey(harness, cwd string) string {
	if h := harnessdef.For(harness); h != harnessdef.Default {
		return h.Name() + "\x00" + cwd
	}
	return cwd
}

// sameCommandHarness：键 bucketKey 是工具 harness 的。
func sameCommandHarness(bucketKey, harness string) bool {
	name, _, ok := strings.Cut(bucketKey, "\x00")
	if !ok {
		name = ""
	}
	return harnessdef.For(name).Name() == harnessdef.For(harness).Name()
}

// RecallFor 是引擎 harness 在工作目录 cwd 上次拿到的命令（已按使用记录重排并剥离内部字段）；没有时用同一引擎最近拿到的那份。
func (s *CommandStore) RecallFor(harness, cwd string) json.RawMessage {
	rawList := s.recallRawFor(harness, cwd)
	if len(rawList) == 0 {
		return nil
	}
	return s.RankFor(harness, rawList)
}

func (s *CommandStore) recallRawFor(harness, cwd string) json.RawMessage {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if e := s.byCwd[commandBucketKey(harness, cwd)]; e != nil {
		return e.Commands
	}
	var newest *commandEntry
	for k, e := range s.byCwd {
		if sameCommandHarness(k, harness) && (newest == nil || e.Seq > newest.Seq) {
			newest = e
		}
	}
	if newest == nil {
		return nil
	}
	return newest.Commands
}

// RankFor 按引擎 harness 的使用记录稳定重排 rawList，并剥离仅核心使用的内部字段。
func (s *CommandStore) RankFor(harness string, rawList json.RawMessage) json.RawMessage {
	if len(rawList) == 0 {
		return nil
	}
	if s == nil {
		return stripCommandsSlice(rawList)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rankAndStripCommands(harness, rawList)
}

func stripCommandsSlice(rawList json.RawMessage) json.RawMessage {
	var items []json.RawMessage
	if json.Unmarshal(rawList, &items) != nil {
		return rawList
	}
	for i, item := range items {
		items[i] = stripInternalCommandFields(item)
	}
	return raw(nonNilSlice(items))
}

// RememberFor 记下引擎 harness 在工作目录 cwd 刚拿到的命令 list，写进文件；和记着的一样时不写。
func (s *CommandStore) RememberFor(harness, cwd string, list json.RawMessage) {
	if s == nil || len(list) == 0 {
		return
	}
	key := commandBucketKey(harness, cwd)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	var newest int64
	for _, e := range s.byCwd {
		newest = max(newest, e.Seq)
	}
	if e := s.byCwd[key]; e != nil && bytes.Equal(e.Commands, list) && e.Seq == newest {
		return
	}
	s.byCwd[key] = &commandEntry{Commands: list, Seq: newest + 1}
	for len(s.byCwd) > commandsKept {
		oldest := ""
		for k, e := range s.byCwd {
			if oldest == "" || e.Seq < s.byCwd[oldest].Seq {
				oldest = k
			}
		}
		delete(s.byCwd, oldest)
	}
	if err := s.save(); err != nil {
		log.Print("记下斜杠命令：", err)
	}
}

// save 整份写进文件：先写临时文件再改名，写到一半时别的核心读到的还是完整的旧文件。
func (s *CommandStore) save() error {
	data, err := json.Marshal(s.byCwd)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, data, 0o600)
}

// visibleCommands 是 initialize 应答里的命令去掉 __ 开头的内部命令和没有名字的项（客户端不列它们）。不是数组时原样返回。
func visibleCommands(list json.RawMessage) json.RawMessage {
	var all []json.RawMessage
	if json.Unmarshal(list, &all) != nil {
		return list
	}
	kept := slices.DeleteFunc(all, func(item json.RawMessage) bool {
		var c struct {
			Name string `json:"name"`
		}
		return json.Unmarshal(item, &c) != nil || c.Name == "" || strings.HasPrefix(c.Name, "__")
	})
	return raw(nonNilSlice(kept))
}

func (c *Conversation) setCommands(rawList json.RawMessage) {
	c.rawCommands = rawList
	c.commands = c.deps.Store.Commands.RankFor(c.harness, rawList)
}

func (c *Conversation) recordCommandUsage(text string) {
	if len(c.rawCommands) == 0 || c.deps.Store.Commands == nil {
		return
	}
	if c.deps.Store.Commands.RecordFromMessage(c.harness, text, c.rawCommands) {
		c.commands = c.deps.Store.Commands.RankFor(c.harness, c.rawCommands)
	}
}
