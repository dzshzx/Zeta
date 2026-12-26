// Package phoneuse 实现独立手机工具 MCP 服务器（zeta-phone-use / zeta-helper phone-use）：
// 通过标准输入输出（stdio JSON-RPC）服务 Antigravity、Codex 等客户端；
// 本地缓存无阻塞应答 initialize / tools/list / ping，对未实现方法返回 -32601，
// 仅在 tools/call 时按需短连 zeta-helper core 反向中转至手机端。
package phoneuse

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	defaultProtocolVersion    = "2024-11-05"
	defaultToolsFetchTimeout  = 800 * time.Millisecond
	defaultHandoverRetryDelay = 150 * time.Millisecond
	defaultCloseNotifyTimeout = 500 * time.Millisecond
	defaultToolWatchInterval  = 1500 * time.Millisecond
	maxJSONRPCLineBytes       = 16 << 20
	maxSettingsReadBytes      = 1 << 20

	fastGUIDelegationNote = "Priority: prefer system atomic tools (`edit_note`/`edit_calendar`/`clock`/`media`/`system_setting`), `app_tools`, `shell`, and `browser` first; delegate multi-step native App GUI operations to `run_gui_task` (driven by the host's configured vision model). `clipboard` is excluded from the vision model by default; pass `extra_tools: [\"clipboard\"]` when cross-app copy/paste is needed. Use atomic phone tools directly for single-step queries or when you need to inspect screenshots yourself."
)

var runGUITaskToolSchema = json.RawMessage(`{"name":"run_gui_task","description":"Delegate a multi-step native App GUI task to the host's fast vision model. Priority: use system atomic tools (edit_note/edit_calendar/clock/media/system_setting), app_tools, shell, or browser first; use run_gui_task for multi-step on-screen App operations. Note: clipboard is not exposed to the vision model by default—pass extra_tools: [\"clipboard\"] when cross-app paste is needed. Returns a structured summary (optional final screenshot via return_final_screenshot; never attached for needs_user).","inputSchema":{"type":"object","properties":{"task":{"type":"string","description":"Clear natural-language goal and acceptance criteria for the phone GUI task."},"display":{"type":"string","enum":["auto","main"],"default":"auto","description":"Target display: 'auto' uses Zeta's background virtual display (default); 'main' operates on the foreground physical screen."},"release_gui":{"type":"boolean","default":true,"description":"Release GUI control on normal completion (default true)."},"max_turns":{"type":"integer","minimum":1,"maximum":200,"description":"Optional max vision-model turns (1..200; <=0 or omitted uses host default)."},"extra_tools":{"type":"array","items":{"type":"string"},"description":"Additional phone tool names unioned with the default GUI tools. clipboard is excluded by default; include \"clipboard\" here when cross-app paste is needed."},"allow_all_tools":{"type":"boolean","default":false,"description":"Expose all phone tools (except run_gui_task) to the vision model."},"image_max_edge":{"type":"integer","minimum":320,"maximum":1568,"default":1056,"description":"Max screenshot edge in pixels (default 1056, clamped to 320..1568)."},"return_final_screenshot":{"type":"boolean","default":false,"description":"Optionally attach the final safe screenshot as an MCP image content block (default false; never attached for needs_user)."}},"required":["task"]}}`)

// Options 是启动 zeta-phone-use 时的运行选项，便于单元测试注入环境变量、路径与重试时长。
type Options struct {
	Version            string
	Argv0              string
	Executable         string
	Getenv             func(string) string
	SettingsPath       string // 可选：主机 settings.json 路径，优先于从 HOME 推导
	ToolsFetchTimeout  time.Duration
	HandoverRetryDelay time.Duration
	CloseNotifyTimeout time.Duration
	ToolWatchInterval  time.Duration // 可选：settings/缓存文件变化检测周期，默认 1.5s
	ClientKey          string
	DeviceID           string // 可选：目标手机设备 ID；为空时读环境变量 ZETA_PHONE_DEVICE_ID
}

// Run 以 stdio JSON-RPC 运行 zeta-phone-use，直到 stdin 结束或收到 SIGINT / SIGTERM，返回进程退出码。
func Run(opts Options, stdin io.Reader, stdout, stderr io.Writer) int {
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Argv0 == "" && len(os.Args) > 0 {
		opts.Argv0 = os.Args[0]
	}
	if opts.Executable == "" {
		opts.Executable, _ = os.Executable()
	}
	if opts.Version == "" {
		opts.Version = "0.1"
	}
	if opts.ToolsFetchTimeout <= 0 {
		opts.ToolsFetchTimeout = defaultToolsFetchTimeout
	}
	if opts.HandoverRetryDelay <= 0 {
		opts.HandoverRetryDelay = defaultHandoverRetryDelay
	}
	if opts.CloseNotifyTimeout <= 0 {
		opts.CloseNotifyTimeout = defaultCloseNotifyTimeout
	}
	if opts.ToolWatchInterval <= 0 {
		opts.ToolWatchInterval = defaultToolWatchInterval
	}
	if opts.ClientKey == "" {
		opts.ClientKey = newClientKey()
	}

	paths, err := ResolveCorePaths(opts.Getenv, opts.Argv0, opts.Executable)
	if err != nil {
		if stderr != nil {
			fmt.Fprintln(stderr, "zeta-phone-use:", err)
		}
		return 1
	}

	deviceID := strings.TrimSpace(opts.DeviceID)
	if deviceID == "" {
		deviceID = strings.TrimSpace(opts.Getenv("ZETA_PHONE_DEVICE_ID"))
	}
	coreDir := filepath.Dir(paths.Socket)
	var deviceCachePath string
	if deviceID != "" {
		deviceCachePath = phonehub.DeviceCachePath(coreDir, deviceID)
	}
	zetaName := resolveZetaName(opts.Getenv, opts.Argv0, opts.Executable)
	watchCtx, watchCancel := context.WithCancel(context.Background())
	s := &server{
		opts:            opts,
		paths:           paths,
		coreDir:         coreDir,
		cachePath:       phonehub.CachePath(coreDir),
		deviceCachePath: deviceCachePath,
		settingsPath:    resolveSettingsPath(opts, zetaName),
		deviceID:        deviceID,
		hostEnv:         strings.TrimSpace(opts.Getenv("ZETA_HOST")),
		stdout:          stdout,
		inFlight:        map[string]*activeCall{},
		watchCtx:        watchCtx,
		watchCancel:     watchCancel,
	}
	// 结束 MCP 服务器时客户端可能直接发 SIGINT 而不先关 stdin：两种结束都要走收尾，手机端才知道这个客户端不会再来。
	ctx, release := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer release()
	return s.serve(ctx, stdin)
}

// ResolveCorePaths 按优先级解析核心套接字与目录：
// ZETA_CORE_DIR -> ZETA_NAME -> ZETA_HOST 前缀 -> 自身软链接/可执行文件路径 -> "zeta"。
func ResolveCorePaths(getenv func(string) string, argv0, exe string) (core.Paths, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	home := strings.TrimSpace(getenv("HOME"))
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	name := resolveZetaName(getenv, argv0, exe)
	return core.LocateIn(getenv, home, name)
}

func resolveSettingsPath(opts Options, zetaName string) string {
	if p := strings.TrimSpace(opts.SettingsPath); p != "" {
		return p
	}
	if home := strings.TrimSpace(opts.Getenv("HOME")); home != "" {
		return filepath.Join(home, ".config", zetaName, "settings.json")
	}
	// 仅设 ZETA_CORE_DIR 无 HOME 时绝不回退 os.UserHomeDir()，避免隔离环境误读宿主机配置。
	if strings.TrimSpace(opts.Getenv(core.DirEnv)) != "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", zetaName, "settings.json")
	}
	return ""
}

func resolveZetaName(getenv func(string) string, argv0, exe string) string {
	if n := strings.TrimSpace(getenv("ZETA_NAME")); n != "" {
		return n
	}
	if h := strings.TrimSpace(getenv("ZETA_HOST")); h != "" {
		if prefix, _, ok := strings.Cut(h, "/"); ok && prefix != "" {
			return prefix
		}
	}
	for _, candidate := range expandCandidates(argv0, exe) {
		if name, ok := inferZetaNameFromPath(candidate); ok {
			return name
		}
	}
	return "zeta"
}

func expandCandidates(argv0, exe string) []string {
	var out []string
	if argv0 != "" {
		if filepath.IsAbs(argv0) {
			out = append(out, filepath.Clean(argv0))
		} else if strings.ContainsRune(argv0, filepath.Separator) {
			if abs, err := filepath.Abs(argv0); err == nil {
				out = append(out, abs)
			}
		} else if found, err := exec.LookPath(argv0); err == nil {
			if abs, err := filepath.Abs(found); err == nil {
				out = append(out, abs)
			}
		}
	}
	if exe != "" {
		out = append(out, filepath.Clean(exe))
	}
	return out
}

func inferZetaNameFromPath(p string) (string, bool) {
	binDir := filepath.Dir(filepath.Clean(p))
	if filepath.Base(binDir) != "bin" {
		return "", false
	}
	nameDir := filepath.Dir(binDir)
	name := filepath.Base(nameDir)
	cacheDir := filepath.Dir(nameDir)
	if filepath.Base(cacheDir) != ".cache" || name == "" || name == "." || name == "/" {
		return "", false
	}
	return name, true
}

type activeCall struct {
	mu       sync.Mutex
	conn     net.Conn
	canceled bool
}

func (a *activeCall) setConn(c net.Conn) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.canceled {
		return false
	}
	a.conn = c
	return true
}

func (a *activeCall) cancel() {
	a.mu.Lock()
	a.canceled = true
	c := a.conn
	a.conn = nil
	a.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (a *activeCall) isCanceled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.canceled
}

type server struct {
	opts            Options
	paths           core.Paths
	coreDir         string
	cachePath       string
	deviceCachePath string
	settingsPath    string
	deviceID        string
	hostEnv         string

	writeMu sync.Mutex
	stdout  io.Writer

	cacheMu       sync.Mutex
	cacheLoaded   bool
	cacheMatched  bool
	cacheStatPath string
	cacheMod      time.Time
	cacheSize     int64
	cachedTools   phonehub.ToolCache
	fetchedOnce   bool

	settingsMu     sync.Mutex
	settingsLoaded bool
	settingsMod    time.Time
	settingsSize   int64
	settingsReady  bool

	mu                  sync.Mutex
	inFlight            map[string]*activeCall
	stopped             bool
	watchCtx            context.Context
	watchCancel         context.CancelFunc
	watchStarted        bool
	lastToolFingerprint string
	wg                  sync.WaitGroup

	usedAsExternal atomic.Bool
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *server) serve(ctx context.Context, stdin io.Reader) int {
	eof := make(chan struct{})
	go func() {
		defer close(eof)
		s.readLines(stdin)
	}()
	select {
	case <-eof:
	case <-ctx.Done():
	}
	// 先取消所有仍在等待的 calls（关闭到 core.sock 的短连接，触发手机端取消）并不再接新的，再等 goroutine 收尾。
	s.stop()
	s.wg.Wait()
	if s.hostEnv == "" && s.usedAsExternal.Load() {
		s.notifyClientClosed()
	}
	return 0
}

func (s *server) readLines(stdin io.Reader) {
	br := bufio.NewReaderSize(stdin, 64*1024)
	for {
		line, err := fsutil.ReadBoundedLine(br, maxJSONRPCLineBytes)
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			s.handleLine(trimmed)
		}
		if err != nil {
			return
		}
	}
}

func (s *server) handleLine(line []byte) {
	var req rpcEnvelope
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	if req.Method == "notifications/cancelled" {
		s.handleCancelled(req.Params)
		return
	}
	trimmedID := bytes.TrimSpace(req.ID)
	if len(trimmedID) == 0 || string(trimmedID) == "null" {
		// JSON-RPC 通知（如 notifications/initialized），无需应答
		return
	}

	switch req.Method {
	case "initialize":
		s.handleInitialize(trimmedID, req.Params)
	case "tools/list":
		s.handleToolsList(trimmedID)
	case "ping":
		s.writeJSON(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(trimmedID), "result": map[string]any{}})
	case "tools/call":
		rawCopy := append([]byte(nil), line...)
		idCopy := append([]byte(nil), trimmedID...)
		s.startToolCall(idCopy, rawCopy)
	default:
		// server/discover、resources/list、resources/templates/list 等均返回 -32601 Method not found
		s.writeRPCError(trimmedID, -32601, "Method not found")
	}
}

func (s *server) handleInitialize(id json.RawMessage, params json.RawMessage) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	proto := strings.TrimSpace(p.ProtocolVersion)
	if proto == "" {
		proto = defaultProtocolVersion
	}
	initialStat := s.watchFilesSnapshot()
	cache, matched := s.loadToolCache()
	instructions := cache.Instructions
	if instructions == "" {
		instructions = phonehub.DefaultInstructions
	}
	tools, ready := s.exposedToolsWithCache(cache, matched)
	if hasBasic, _ := inspectGUITools(cache.Tools); matched && hasBasic && ready && !strings.Contains(instructions, "run_gui_task") {
		instructions = strings.TrimRight(instructions, "\n") + "\n" + fastGUIDelegationNote
	}
	s.setToolFingerprint(toolNamesFingerprint(tools))
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"protocolVersion": proto,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo": map[string]any{
				"name":    phonehub.ServerName,
				"version": s.opts.Version,
			},
			"instructions": instructions,
		},
	})
	s.startToolWatcher(initialStat)
}

func (s *server) handleToolsList(id json.RawMessage) {
	cache, matched := s.loadToolCache()
	tools, _ := s.exposedToolsWithCache(cache, matched)
	s.setToolFingerprint(toolNamesFingerprint(tools))
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  map[string]any{"tools": tools},
	})
}

func (s *server) exposedToolsWithCache(cache phonehub.ToolCache, matched bool) ([]json.RawMessage, bool) {
	tools := make([]json.RawMessage, len(cache.Tools), len(cache.Tools)+1)
	copy(tools, cache.Tools)
	ready := s.fastGUIReady()
	if hasBasic, hasRunGUI := inspectGUITools(tools); matched && hasBasic && !hasRunGUI && ready {
		tools = append(tools, runGUITaskToolSchema)
	}
	return tools, ready
}

func toolNamesFingerprint(tools []json.RawMessage) string {
	names := make([]string, 0, len(tools))
	for _, raw := range tools {
		var head struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &head) == nil && head.Name != "" {
			names = append(names, head.Name)
		}
	}
	return strings.Join(names, "\x00")
}

func (s *server) setToolFingerprint(fp string) {
	s.mu.Lock()
	s.lastToolFingerprint = fp
	s.mu.Unlock()
}

func (s *server) watchFilesSnapshot() string {
	var b strings.Builder
	appendStat := func(p string) {
		if p == "" {
			return
		}
		b.WriteString(p)
		if info, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, ":%d:%d\n", info.ModTime().UnixNano(), info.Size())
		} else {
			b.WriteString(":missing\n")
		}
	}
	appendStat(s.settingsPath)
	for _, p := range phonehub.CacheCandidates(s.coreDir, s.deviceID) {
		appendStat(p)
	}
	return b.String()
}

func (s *server) startToolWatcher(initialStat string) {
	interval := s.opts.ToolWatchInterval
	if interval <= 0 {
		interval = defaultToolWatchInterval
	}
	s.mu.Lock()
	if s.stopped || s.watchStarted || s.watchCtx == nil {
		s.mu.Unlock()
		return
	}
	s.watchStarted = true
	s.wg.Add(1)
	s.mu.Unlock()

	lastStat := initialStat
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-s.watchCtx.Done():
				return
			case <-t.C:
				curStat := s.watchFilesSnapshot()
				if curStat == lastStat {
					continue
				}
				lastStat = curStat
				cache, matched := s.loadToolCache()
				tools, _ := s.exposedToolsWithCache(cache, matched)
				fp := toolNamesFingerprint(tools)
				s.mu.Lock()
				if s.stopped {
					s.mu.Unlock()
					return
				}
				changed := fp != s.lastToolFingerprint
				if changed {
					s.lastToolFingerprint = fp
				}
				s.mu.Unlock()
				if changed {
					s.writeJSON(map[string]any{
						"jsonrpc": "2.0",
						"method":  "notifications/tools/list_changed",
					})
				}
			}
		}
	}()
}

func inspectGUITools(tools []json.RawMessage) (hasBasicGUI, hasRunGUITask bool) {
	var hasScreen, hasAction bool
	for _, raw := range tools {
		var head struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &head) != nil {
			continue
		}
		switch head.Name {
		case "run_gui_task":
			hasRunGUITask = true
		case "screen":
			hasScreen = true
		case "tap", "open_app", "run_steps", "swipe", "scroll", "type_text", "press_key", "long_press":
			hasAction = true
		}
	}
	return hasScreen && hasAction, hasRunGUITask
}

func (s *server) fastGUIReady() bool {
	if s.settingsPath == "" {
		return false
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()

	info, err := os.Stat(s.settingsPath)
	if err != nil {
		s.settingsLoaded = false
		s.settingsReady = false
		return false
	}
	if s.settingsLoaded && info.ModTime().Equal(s.settingsMod) && info.Size() == s.settingsSize {
		return s.settingsReady
	}
	ready := readFastGUIReadyFromSettings(s.settingsPath)
	s.settingsLoaded = true
	s.settingsMod = info.ModTime()
	s.settingsSize = info.Size()
	s.settingsReady = ready
	return ready
}

// readFastGUIReadyFromSettings 仅读取 settings.json 非敏感字段判断是否就绪，绝不触碰密钥文件。
func readFastGUIReadyFromSettings(path string) bool {
	data, err := fsutil.ReadRegularFileLimit(path, maxSettingsReadBytes)
	if err != nil {
		return false
	}
	var settings sessionproto.CoreSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return false
	}
	if !settings.FastGUIReady() {
		return false
	}
	ep, ok := settings.ActiveFastGUIEndpoint()
	if !ok {
		return false
	}
	return sessionproto.ValidFastGUIEndpointID(strings.TrimSpace(ep.ID)) &&
		sessionproto.ValidFastGUIReasoningEffort(strings.TrimSpace(ep.ReasoningEffort)) &&
		openaiclient.ValidateBaseURL(strings.TrimSpace(ep.BaseURL)) == nil &&
		openaiclient.ValidateModel(strings.TrimSpace(ep.Model)) == nil
}

func (s *server) loadToolCache() (phonehub.ToolCache, bool) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	for _, path := range phonehub.CacheCandidates(s.coreDir, s.deviceID) {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		isCompatFallback := s.deviceID != "" && path != s.deviceCachePath
		if s.cacheMatchesStatLocked(path, info) {
			if isCompatFallback && !s.fetchedOnce {
				if fetched, ok := s.tryFetchLiveLocked(); ok {
					return fetched, true
				}
			}
			return s.cachedTools, s.cacheMatched
		}
		cached, rerr := phonehub.ReadCache(path)
		if rerr != nil {
			continue
		}
		// 仅命中兼容指针且尚未尝试拉取时，向核心尝试一次以获取目标设备的实时工具清单，避免被其他设备的旧缓存遮蔽。
		if isCompatFallback && !s.fetchedOnce {
			if fetched, ok := s.tryFetchLiveLocked(); ok {
				return fetched, true
			}
		}
		matched := s.isMatchedDeviceCache(cached, isCompatFallback)
		s.setDiskCacheLocked(path, info, cached, matched)
		return cached, matched
	}
	if !s.fetchedOnce {
		s.fetchedOnce = true
		if fetched, registered, err := s.fetchToolsOnce(); err == nil {
			matched := s.deviceID == "" || (fetched.DeviceID != "" && s.matchesTargetDevice(fetched))
			return s.saveFetchedLocked(fetched, registered, matched), matched
		}
	}
	if s.cacheLoaded {
		return s.cachedTools, s.cacheMatched
	}
	return phonehub.ToolCache{
		Tools:        []json.RawMessage{},
		Instructions: phonehub.DefaultInstructions,
	}, false
}

func (s *server) isMatchedDeviceCache(cache phonehub.ToolCache, isCompatFallback bool) bool {
	if s.deviceID == "" {
		return true
	}
	if !isCompatFallback {
		return cache.DeviceID == "" || s.matchesTargetDevice(cache)
	}
	// 禁止使用不匹配设备的兼容缓存合成 run_gui_task。
	return cache.DeviceID != "" && s.matchesTargetDevice(cache)
}

func (s *server) cacheMatchesStatLocked(path string, info os.FileInfo) bool {
	return s.cacheLoaded && s.cacheStatPath == path && info.ModTime().Equal(s.cacheMod) && info.Size() == s.cacheSize
}

func (s *server) setDiskCacheLocked(path string, info os.FileInfo, cached phonehub.ToolCache, matched bool) {
	s.cachedTools = cached
	s.cacheMatched = matched
	s.cacheStatPath = path
	s.cacheMod = info.ModTime()
	s.cacheSize = info.Size()
	s.cacheLoaded = true
}

func (s *server) matchesTargetDevice(fetched phonehub.ToolCache) bool {
	return phonehub.SanitizeDeviceID(fetched.DeviceID) == phonehub.SanitizeDeviceID(s.deviceID)
}

func (s *server) tryFetchLiveLocked() (phonehub.ToolCache, bool) {
	s.fetchedOnce = true
	fetched, registered, err := s.fetchToolsOnce()
	if err != nil || !registered || !s.matchesTargetDevice(fetched) {
		return phonehub.ToolCache{}, false
	}
	return s.saveFetchedLocked(fetched, registered, true), true
}

func (s *server) saveFetchedLocked(fetched phonehub.ToolCache, registered, matched bool) phonehub.ToolCache {
	writePath := s.cachePath
	if s.deviceID != "" {
		if !registered || !s.matchesTargetDevice(fetched) {
			s.cachedTools = fetched
			s.cacheMatched = matched
			s.cacheStatPath = ""
			s.cacheLoaded = true
			return fetched
		}
		writePath = s.deviceCachePath
	}
	_ = phonehub.WriteCache(writePath, fetched)
	s.cachedTools = fetched
	s.cacheMatched = matched
	s.cacheLoaded = true
	s.cacheStatPath = ""
	if info, err := os.Stat(writePath); err == nil {
		s.cacheStatPath = writePath
		s.cacheMod = info.ModTime()
		s.cacheSize = info.Size()
	}
	return fetched
}

// fetchToolsOnce 仅在缺少目标缓存且核心恰好在线时，用短超时拉取一次工具定义，不拉起孤立核心。
func (s *server) fetchToolsOnce() (phonehub.ToolCache, bool, error) {
	deadline := time.Now().Add(s.opts.ToolsFetchTimeout)
	conn, _, err := core.DialAndHandshakeBefore(s.paths, deadline)
	if err != nil {
		return phonehub.ToolCache{}, false, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	req := map[string]any{
		"id":     "t1",
		"method": "phone.tools",
	}
	if s.deviceID != "" {
		req["device_id"] = s.deviceID
	}
	reqLine, _ := json.Marshal(req)
	if _, err := conn.Write(append(reqLine, '\n')); err != nil {
		return phonehub.ToolCache{}, false, err
	}
	reply, err := readCoreReply(conn, nil)
	if err != nil {
		return phonehub.ToolCache{}, false, err
	}
	if !reply.OK {
		msg := strings.TrimSpace(reply.Error)
		if msg == "" {
			msg = "phone.tools failed"
		}
		return phonehub.ToolCache{}, false, errors.New(msg)
	}
	var res struct {
		DeviceID     string            `json:"device_id"`
		Device       string            `json:"device"`
		Tools        []json.RawMessage `json:"tools"`
		Instructions string            `json:"instructions"`
		Registered   bool              `json:"registered"`
	}
	if err := json.Unmarshal(reply.Result, &res); err != nil {
		return phonehub.ToolCache{}, false, err
	}
	if !res.Registered && len(res.Tools) == 0 {
		return phonehub.ToolCache{}, false, errors.New("no registered phone tools")
	}
	if res.Tools == nil {
		res.Tools = []json.RawMessage{}
	}
	devID := res.DeviceID
	if devID == "" && res.Registered {
		devID = s.deviceID
	}
	return phonehub.ToolCache{
		DeviceID:     devID,
		Device:       res.Device,
		Tools:        res.Tools,
		Instructions: res.Instructions,
	}, res.Registered, nil
}

func (s *server) startToolCall(id json.RawMessage, rawMsg []byte) {
	key := canonicalID(id)
	ac := &activeCall{}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.inFlight[key] = ac
	s.wg.Add(1)
	if s.hostEnv == "" {
		s.usedAsExternal.Store(true)
	}
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			if s.inFlight[key] == ac {
				delete(s.inFlight, key)
			}
			s.mu.Unlock()
		}()
		s.runToolCall(ac, id, rawMsg)
	}()
}

func (s *server) runToolCall(ac *activeCall, id json.RawMessage, rawMsg []byte) {
	conn, err := s.dialForCall(ac)
	if err != nil {
		if ac.isCanceled() {
			return
		}
		s.writeToolError(id, "Zeta 手机服务当前未连接，请确认手机端 Zeta 已打开并连上这台主机。")
		return
	}
	defer conn.Close()

	req := map[string]any{
		"id":         "call",
		"method":     "phone.call",
		"host":       s.hostEnv,
		"client_key": s.opts.ClientKey,
		"message":    json.RawMessage(rawMsg),
	}
	if s.deviceID != "" {
		req["device_id"] = s.deviceID
	}
	reqLine, err := json.Marshal(req)
	if err != nil {
		s.writeToolError(id, "构造手机工具请求失败："+err.Error())
		return
	}
	if _, err := conn.Write(append(reqLine, '\n')); err != nil {
		if ac.isCanceled() {
			return
		}
		s.writeToolError(id, "发送手机工具请求时连接已断开，请确认手机状态后重试。")
		return
	}

	progressToken := extractProgressToken(rawMsg)
	var onProgress func(coreProgress)
	if len(progressToken) > 0 {
		onProgress = func(prog coreProgress) {
			if ac.isCanceled() {
				return
			}
			params := map[string]any{
				"progressToken": progressToken,
				"progress":      prog.Progress,
			}
			if prog.Total > 0 {
				params["total"] = prog.Total
			}
			if prog.Message != "" {
				params["message"] = prog.Message
			}
			s.writeJSON(map[string]any{
				"jsonrpc": "2.0",
				"method":  "notifications/progress",
				"params":  params,
			})
		}
	}

	reply, err := readCoreReply(conn, onProgress)
	if err != nil {
		if ac.isCanceled() {
			return
		}
		s.writeToolError(id, "手机工具调用途中与 Zeta 核心断开连接，执行结果未知，请先检查手机状态再决定是否重试。")
		return
	}
	if !reply.OK {
		msg := strings.TrimSpace(reply.Error)
		if msg == "" {
			msg = "手机工具调用失败"
		}
		s.writeToolError(id, msg)
		return
	}
	var res struct {
		Response json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(reply.Result, &res); err != nil || !hasJSONRPCResponseID(res.Response) {
		s.writeToolError(id, "手机端返回了空结果")
		return
	}
	s.writeRaw(bytes.TrimSpace(res.Response))
}

func hasJSONRPCResponseID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false
	}
	var head struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(trimmed, &head) != nil {
		return false
	}
	id := bytes.TrimSpace(head.ID)
	return len(id) > 0 && string(id) != "null"
}

// dialForCall 在 phone.call 发出前连接已有核心：建连或 core_hello 握手阶段遇短暂断连（如 core.handover 交班）
// 允许短退避重试一次；不拉起孤立核心。
func (s *server) dialForCall(ac *activeCall) (net.Conn, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ac.isCanceled() {
			return nil, errors.New("canceled")
		}
		conn, _, err := core.DialAndHandshakeBefore(s.paths, time.Now().Add(s.opts.ToolsFetchTimeout))
		if err == nil {
			if !ac.setConn(conn) {
				_ = conn.Close()
				return nil, errors.New("canceled")
			}
			return conn, nil
		}
		lastErr = err
		if errors.Is(err, core.ErrProtocolMismatch) {
			return nil, lastErr
		}
		if attempt == 0 {
			time.Sleep(s.opts.HandoverRetryDelay)
		}
	}
	return nil, lastErr
}

func (s *server) handleCancelled(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	key := canonicalID(p.RequestID)
	if key == "" {
		return
	}
	s.mu.Lock()
	ac := s.inFlight[key]
	s.mu.Unlock()
	if ac != nil {
		ac.cancel()
	}
}

func (s *server) stop() {
	s.mu.Lock()
	s.stopped = true
	cancelWatch := s.watchCancel
	calls := make([]*activeCall, 0, len(s.inFlight))
	for _, ac := range s.inFlight {
		calls = append(calls, ac)
	}
	s.mu.Unlock()
	if cancelWatch != nil {
		cancelWatch()
	}
	for _, ac := range calls {
		ac.cancel()
	}
}

func (s *server) notifyClientClosed() {
	deadline := time.Now().Add(s.opts.CloseNotifyTimeout)
	conn, _, err := core.DialAndHandshakeBefore(s.paths, deadline)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	req := map[string]any{
		"id":         "closed",
		"method":     "phone.client_closed",
		"host":       s.hostEnv,
		"client_key": s.opts.ClientKey,
	}
	if s.deviceID != "" {
		req["device_id"] = s.deviceID
	}
	reqLine, _ := json.Marshal(req)
	if _, err := conn.Write(append(reqLine, '\n')); err != nil {
		return
	}
	_, _ = readCoreReply(conn, nil)
}

type coreReply struct {
	Type   string          `json:"type"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

type coreProgress struct {
	Type     string  `json:"type"`
	Progress float64 `json:"progress"`
	Total    float64 `json:"total,omitempty"`
	Message  string  `json:"message,omitempty"`
}

func extractProgressToken(rawMsg []byte) json.RawMessage {
	var env struct {
		Params struct {
			Meta struct {
				ProgressToken json.RawMessage `json:"progressToken"`
			} `json:"_meta"`
		} `json:"params"`
	}
	if json.Unmarshal(rawMsg, &env) != nil {
		return nil
	}
	tok := bytes.TrimSpace(env.Params.Meta.ProgressToken)
	if len(tok) == 0 || bytes.Equal(tok, []byte("null")) {
		return nil
	}
	if tok[0] != '"' && (tok[0] < '0' || tok[0] > '9') && tok[0] != '-' {
		return nil
	}
	return append(json.RawMessage(nil), tok...)
}

func readCoreReply(conn net.Conn, onProgress func(coreProgress)) (coreReply, error) {
	br := bufio.NewReaderSize(conn, 64*1024)
	for {
		line, err := fsutil.ReadBoundedLine(br, maxJSONRPCLineBytes)
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			var msg struct {
				Type     string          `json:"type"`
				OK       bool            `json:"ok"`
				Result   json.RawMessage `json:"result"`
				Error    string          `json:"error"`
				Progress float64         `json:"progress"`
				Total    float64         `json:"total,omitempty"`
				Message  string          `json:"message,omitempty"`
			}
			if json.Unmarshal(trimmed, &msg) == nil {
				switch msg.Type {
				case "zeta_reply":
					return coreReply{
						Type:   msg.Type,
						OK:     msg.OK,
						Result: msg.Result,
						Error:  msg.Error,
					}, nil
				case "zeta_progress":
					if onProgress != nil {
						onProgress(coreProgress{
							Type:     msg.Type,
							Progress: msg.Progress,
							Total:    msg.Total,
							Message:  msg.Message,
						})
					}
				}
			}
		}
		if err != nil {
			return coreReply{}, err
		}
	}
}

func (s *server) writeJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.writeRaw(b)
}

func (s *server) writeRaw(b []byte) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = s.stdout.Write(append(b, '\n'))
}

func (s *server) writeRPCError(id json.RawMessage, code int, msg string) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": msg},
	})
}

func (s *server) writeToolError(id json.RawMessage, msg string) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []any{map[string]any{"type": "text", "text": msg}},
		},
	})
}

func canonicalID(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ""
	}
	var v any
	if json.Unmarshal(trimmed, &v) != nil {
		return string(trimmed)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(trimmed)
	}
	return string(b)
}

func newClientKey() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ext-" + hex.EncodeToString(b[:])
}
