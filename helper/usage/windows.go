package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// WindowsSchemaVersion 是 context-windows.json 的当前 schema 版本（v2 包装格式，显式 harness 键）。
const WindowsSchemaVersion = 2

// ErrInvalidWindowsFormat 表示 context-windows.json 不是合法的 v2 包装格式或 schema_version 不支持。
var ErrInvalidWindowsFormat = errors.New("usage: invalid context-windows v2 format")

type windowsFile struct {
	SchemaVersion int              `json:"schema_version"`
	Windows       map[string]int64 `json:"windows"`
}

// Windows 是这台主机上从各引擎（agy/codex）学到的各模型上下文窗口缓存（"<harness>:<model>" -> 窗口），
// 以 {schema_version: 2, windows: {...}} 持久化，无空 harness 回退。
type Windows struct {
	path     string
	mu       sync.Mutex
	known    map[string]int64
	archived map[string]int64
}

// LoadWindows 读取 path 处的 v2 窗口缓存。文件不存在时返回空缓存；格式非法、版本不符或含非法的无 harness 裸键时返回错误且返回可用的空 *Windows。
func LoadWindows(path string) (*Windows, error) {
	w := &Windows{path: path, known: map[string]int64{}, archived: map[string]int64{}}
	known, archived, err := readWindows(path)
	if known != nil {
		w.known = known
	}
	if archived != nil {
		w.archived = archived
	}
	return w, err
}

func readWindows(path string) (map[string]int64, map[string]int64, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]int64{}, map[string]int64{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var wf windowsFile
	if err := json.Unmarshal(data, &wf); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidWindowsFormat, err)
	}
	if wf.SchemaVersion != WindowsSchemaVersion || wf.Windows == nil {
		return nil, nil, fmt.Errorf("%w: schema_version=%d", ErrInvalidWindowsFormat, wf.SchemaVersion)
	}
	out := make(map[string]int64, len(wf.Windows))
	archived := map[string]int64{}
	for k, v := range wf.Windows {
		h, m, ok := strings.Cut(k, ":")
		if !ok || strings.TrimSpace(h) == "" || strings.TrimSpace(h) != h || strings.TrimSpace(m) == "" || v <= 0 {
			return nil, nil, fmt.Errorf("%w: invalid entry %q=%d", ErrInvalidWindowsFormat, k, v)
		}
		if bridgeproto.ValidateHarness(h) != nil {
			// 格式合法的非活跃历史引擎显式键（如 migratev2 归档条目）保留到 archived，写回时不丢失。
			archived[k] = v
			continue
		}
		out[k] = v
	}
	return out, archived, nil
}

// windowKey 把显式引擎名与模型名拼成缓存键 "<harness>:<model>"；空值或非法引擎一律拒绝，不做隐式回退。
func windowKey(harness, model string) (string, bool) {
	h := strings.TrimSpace(harness)
	m := strings.TrimSpace(model)
	if m == "" || bridgeproto.ValidateHarness(h) != nil {
		return "", false
	}
	return h + ":" + m, true
}

// WindowFor 返回指定显式引擎下学到的模型上下文窗口。harness 非法或缺失时返回 (0, false)。
func (w *Windows) WindowFor(harness, model string) (int64, bool) {
	if w == nil {
		return 0, false
	}
	key, ok := windowKey(harness, model)
	if !ok {
		return 0, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if v, found := w.known[key]; found {
		return v, true
	}
	if base, _, split := sessionproto.SplitEffortVariant(model); split {
		if baseKey, ok := windowKey(harness, base); ok {
			v, found := w.known[baseKey]
			return v, found
		}
	}
	return 0, false
}

// LearnFor 记下指定显式引擎下模型 model 的窗口，以 v2 包装格式原子写回磁盘。
func (w *Windows) LearnFor(harness, model string, window int64) error {
	key, ok := windowKey(harness, model)
	if !ok {
		return fmt.Errorf("usage: invalid harness/model (%q, %q)", harness, model)
	}
	if window <= 0 {
		return fmt.Errorf("usage: invalid window %d", window)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if v, found := w.known[key]; found && v == window {
		return nil
	}
	if fresh, archived, err := readWindows(w.path); err == nil {
		w.known = fresh
		w.archived = archived
	}
	w.known[key] = window
	merged := make(map[string]int64, len(w.archived)+len(w.known))
	for k, v := range w.archived {
		merged[k] = v
	}
	for k, v := range w.known {
		merged[k] = v
	}
	data, err := json.Marshal(windowsFile{
		SchemaVersion: WindowsSchemaVersion,
		Windows:       merged,
	})
	if err != nil {
		return err
	}
	return atomicfile.Write(w.path, data, 0o600)
}
