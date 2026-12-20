package conv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// 斜杠命令（conv.state 的 commands）：桥接在 initialize 的应答里给，核心滤掉 __ 开头的内部命令，
// 按显式 "<harness>\x00<cwd>" 记下这台主机上最近一次拿到的（CommandStore，commands.json schema_version=2），
// 还没起进程时打开对话也直接给出来。

const (
	commandsSchemaVersion = 2
	commandsKept          = 32
)

// CommandStore 记着各工具与工作目录最近一次拿到的斜杠命令，存在核心目录的 commands.json（v2 格式）。
// 同目录的 command-usage.json 保存跨目录的命令使用记录，用于按近期频次与最近使用重排候选列表。
// 几个对话共用一份，方法可以在不同的 goroutine 上调。
type CommandStore struct {
	path      string
	usagePath string
	home      string
	now       func() time.Time

	mu       sync.Mutex
	loaded   bool
	loadErr  error
	byKey    map[string]*commandEntry
	archived map[string]*commandEntry
	usage    usageCache
}

type commandsFileV2 struct {
	SchemaVersion   int                      `json:"schema_version"`
	Entries         map[string]*commandEntry `json:"entries"`
	ArchivedEntries map[string]*commandEntry `json:"archived_entries,omitempty"`
}

type commandEntry struct {
	Harness  string          `json:"harness"`
	Cwd      string          `json:"cwd"`
	Commands json.RawMessage `json:"commands"`
	Seq      int64           `json:"seq"`
	Archived bool            `json:"archived,omitempty"`
}

// NewCommandStore 用文件 path 存命令；第一次用时才读。
func NewCommandStore(path string) *CommandStore {
	var usagePath string
	if path != "" {
		usagePath = filepath.Join(filepath.Dir(path), "command-usage.json")
	}
	return &CommandStore{path: path, usagePath: usagePath}
}

// WithHome 配置主机用户家目录，用于读写 Codex 原生命令使用记录。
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

// LoadErr 返回最近一次加载 commands.json 时遇到的结构校验错误（文件不存在为 nil）。
func (s *CommandStore) LoadErr() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.loadErr
}

func (s *CommandStore) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.byKey = map[string]*commandEntry{}
	s.archived = nil
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.loadErr = err
		}
		return
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return
	}
	var file commandsFileV2
	if err := json.Unmarshal(data, &file); err != nil {
		s.loadErr = fmt.Errorf("commands.json decode failed: %w", err)
		log.Print("commands.json decode failed: ", s.loadErr)
		return
	}
	if file.SchemaVersion != commandsSchemaVersion || file.Entries == nil {
		s.loadErr = fmt.Errorf("commands.json requires schema_version=%d with explicit harness entries (got %d)", commandsSchemaVersion, file.SchemaVersion)
		log.Print("commands.json rejected unsupported schema: ", s.loadErr)
		return
	}
	if len(file.ArchivedEntries) > 0 {
		for k, e := range file.ArchivedEntries {
			if e == nil {
				s.loadErr = fmt.Errorf("commands.json nil archived entry for key %q", k)
				log.Print("commands.json skipped nil archived entry: ", s.loadErr)
				continue
			}
			_, cwd, err := validateCommandEntryKey(k, e)
			if err != nil {
				s.loadErr = fmt.Errorf("commands.json archived %w", err)
				log.Print("commands.json skipped invalid archived entry: ", s.loadErr)
				continue
			}
			if e.Cwd == "" {
				e.Cwd = cwd
			}
			if s.archived == nil {
				s.archived = map[string]*commandEntry{}
			}
			s.archived[k] = e
		}
	}
	for k, e := range file.Entries {
		if e == nil {
			continue
		}
		h, cwd, err := validateCommandEntryKey(k, e)
		if err != nil {
			s.loadErr = fmt.Errorf("commands.json %w", err)
			log.Print("commands.json skipped invalid entry: ", s.loadErr)
			continue
		}
		// 显式标记归档的历史条目保留进 s.archived，避免后续 save() 静默丢失；活跃 entries 中的未知或已移除 harness 必须严格记录 loadErr。
		if e.Archived {
			if s.archived == nil {
				s.archived = map[string]*commandEntry{}
			}
			if _, exists := s.archived[k]; !exists {
				if e.Cwd == "" {
					e.Cwd = cwd
				}
				s.archived[k] = e
			}
			continue
		}
		if _, err := harnessdef.Lookup(h); err != nil {
			s.loadErr = fmt.Errorf("commands.json unregistered harness %q for key %q: %w", h, k, err)
			log.Print("commands.json rejected unregistered harness: ", s.loadErr)
			continue
		}
		if e.Cwd == "" {
			e.Cwd = cwd
		}
		s.byKey[k] = e
	}
}

func validateCommandEntryKey(k string, e *commandEntry) (harness, cwd string, err error) {
	prefix, cwd, hasSep := strings.Cut(k, "\x00")
	if !hasSep || strings.TrimSpace(prefix) == "" {
		return "", "", fmt.Errorf("bare key without harness prefix: %q", k)
	}
	h := strings.TrimSpace(e.Harness)
	if h == "" || h != prefix {
		return "", "", fmt.Errorf("harness mismatch for key %q (entry.harness=%q)", k, e.Harness)
	}
	return h, cwd, nil
}

func commandBucketKey(harness, cwd string) (string, string, error) {
	h, err := harnessdef.Lookup(harness)
	if err != nil {
		return "", "", err
	}
	return h.Name() + "\x00" + cwd, h.Name(), nil
}

func (s *CommandStore) recallFor(harness, cwd string) json.RawMessage {
	return s.rankFor(harness, s.recallRawFor(harness, cwd))
}

func (s *CommandStore) recallRawFor(harness, cwd string) json.RawMessage {
	if s == nil {
		return nil
	}
	key, hName, err := commandBucketKey(harness, cwd)
	if err != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if e := s.byKey[key]; e != nil {
		return e.Commands
	}
	var newest *commandEntry
	for _, e := range s.byKey {
		if e != nil && e.Harness == hName && (newest == nil || e.Seq > newest.Seq) {
			newest = e
		}
	}
	if newest == nil {
		return nil
	}
	return newest.Commands
}

func (s *CommandStore) rankFor(harness string, rawList json.RawMessage) json.RawMessage {
	return s.rankAndStripCommands(harness, rawList)
}

// RememberFor 记下引擎 harness 在工作目录 cwd 刚拿到的命令 list，以 v2 格式写进文件；和记着的一样时不写。
func (s *CommandStore) RememberFor(harness, cwd string, list json.RawMessage) {
	if s == nil || len(list) == 0 {
		return
	}
	key, hName, err := commandBucketKey(harness, cwd)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	var newest int64
	for _, e := range s.byKey {
		newest = max(newest, e.Seq)
	}
	if e := s.byKey[key]; e != nil && bytes.Equal(e.Commands, list) && e.Seq == newest {
		return
	}
	s.byKey[key] = &commandEntry{Harness: hName, Cwd: cwd, Commands: list, Seq: newest + 1}
	for len(s.byKey) > commandsKept {
		oldest := ""
		for k, e := range s.byKey {
			if oldest == "" || e.Seq < s.byKey[oldest].Seq {
				oldest = k
			}
		}
		delete(s.byKey, oldest)
	}
	if s.loadErr != nil {
		log.Print("commands.json load failed, skipping save to preserve file: ", s.loadErr)
		return
	}
	if err := s.save(); err != nil {
		log.Print("记下斜杠命令：", err)
	}
}

func (s *CommandStore) save() error {
	if s.path == "" {
		return nil
	}
	payload := commandsFileV2{
		SchemaVersion:   commandsSchemaVersion,
		Entries:         s.byKey,
		ArchivedEntries: s.archived,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, data, 0o600)
}

func (c *Conversation) setCommands(rawList json.RawMessage) {
	c.rawCommands = rawList
	c.commands = c.deps.Store.Commands.rankFor(c.harness, rawList)
}

func (c *Conversation) recordCommandUsage(text string) {
	if len(c.rawCommands) == 0 || c.deps.Store.Commands == nil {
		return
	}
	if c.deps.Store.Commands.RecordFromMessage(c.harness, text, c.rawCommands) {
		c.commands = c.deps.Store.Commands.rankFor(c.harness, c.rawCommands)
		c.changed()
	}
}
