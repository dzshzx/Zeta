package accounts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/agent-usage/reading"
)

// QuotaStore 是一台主机上各账号最近一次的额度，存在 ~/.cache/zeta-quota/<账号>.json：登录状态本来就是这台上各个 Zeta 包、
// 终端里的 claude 共用的，所以额度也共用，各次 serve、各个客户端读到的是同一份。按账号分开存：换了号读到的是新号的
// （还没有就是没有），换回来还看得到上次的数。账号按 ~/.claude.json 里的登录编号认，文件名是它的哈希。
//
// 数是对话核心交来的：get_usage 的应答（Usage）和对话里的 rate_limit_event（Event）。读写都是小文件，可以并发调用：
// 写先写临时文件再改名，两个同时写时后写的那份留下。
type QuotaStore struct {
	Home string
}

// quotaDir 是存额度的目录（相对家目录）。
const quotaDir = ".cache/zeta-quota"

// credentialsFile 是 Claude Code 存登录令牌的文件（相对家目录）。
const credentialsFile = ".claude/.credentials.json"

// login 是在用的登录（~/.claude.json 的 oauthAccount）：登录编号和套餐展示名（Claude Code 照服务器的账号资料写的，Max 20x
// 现在叫 Ultra，get_usage 报的订阅类型仍是 max）。没登录时都为空。只解码这两项。
type login struct {
	UUID string
	Plan string
}

func (s QuotaStore) login() (login, error) {
	data, err := os.ReadFile(filepath.Join(s.Home, ".claude.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return login{}, nil
	}
	if err != nil {
		return login{}, err
	}
	var config struct {
		OAuth *struct {
			UUID string `json:"accountUuid"`
			Plan string `json:"planDisplayName"`
		} `json:"oauthAccount"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return login{}, locales.Err("errClaudeJSON")
	}
	if config.OAuth == nil {
		return login{}, nil
	}
	return login{UUID: config.OAuth.UUID, Plan: config.OAuth.Plan}, nil
}

func (s QuotaStore) path(account string) string {
	sum := sha256.Sum256([]byte(account))
	return filepath.Join(s.Home, quotaDir, hex.EncodeToString(sum[:8])+".json")
}

// Get 是在用的账号最近一次的额度；没登录、还没有数时为 nil。
func (s QuotaStore) Get() (*Snapshot, error) {
	in, err := s.login()
	if err != nil || in.UUID == "" {
		return nil, err
	}
	snap, err := s.load(in.UUID)
	if snap != nil {
		*snap = snap.withPlan(in.Plan)
	}
	return snap, err
}

func (s QuotaStore) load(account string) (*Snapshot, error) {
	data, err := os.ReadFile(s.path(account))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if json.Unmarshal(data, &snap) != nil || snap.UpdatedAt.IsZero() {
		return nil, nil // 坏了的当作没有，下次有数时覆盖
	}
	if snap.Unavailable && s.credentialsChanged().After(snap.UpdatedAt) {
		return nil, nil
	}
	return &snap, nil
}

// credentialsChanged 是凭据文件上次改写的时刻：重新登录、换号、令牌续期都会改写它。凭据不在这个文件里（macOS 存在钥匙串）
// 或读不到时为零值。
//
// 「这种登录没有订阅额度」（Snapshot.Unavailable）是答话的进程照自己的登录状态说的：Claude Code 不联网，只看进程里有没有
// 带 profile 权限的订阅登录（2.1.333 的 get_usage 实测），令牌失效被清掉、还没登录好的进程也这么答。所以这句判断只在凭据
// 没再改写时算数（load）；起进程时顺便问额度的间隔也只对同一份登录算（LoginStamp）。
func (s QuotaStore) credentialsChanged() time.Time {
	info, err := os.Stat(filepath.Join(s.Home, credentialsFile))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// LoginStamp 认得出在用的登录换没换：登录编号加凭据文件改写的时刻，重新登录、换号、令牌续期后不一样。没登录时为空。
func (s QuotaStore) LoginStamp() string {
	in, err := s.login()
	if err != nil || in.UUID == "" {
		return ""
	}
	return in.UUID + "@" + s.credentialsChanged().UTC().Format(time.RFC3339Nano)
}

func (s QuotaStore) save(account string, snap Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	path := s.path(account)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".quota-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// MergeUsage 将新解析的额度快照 parsed 与旧快照 prev 合并（未取到窗口时保留旧值，沿用被拒状态并按 now 归零过期窗口）。
func MergeUsage(prev *Snapshot, parsed Snapshot, now time.Time) (Snapshot, bool) {
	if prev != nil {
		if !parsed.Unavailable && len(parsed.Windows) == 0 && len(prev.Windows) > 0 {
			return *prev, false
		}
		parsed.Blocked, parsed.BlockedUntil = prev.Blocked, prev.BlockedUntil
	}
	return parsed.At(now), true
}

// Usage 收下一次 get_usage 的应答（control_response 的 response.response）。Claude Code 这次没取到服务器的数（rate_limits
// 为 null）而已有窗口时，已有的留着，fresh 为 false；被拒的状态只有事件里有，取到新数时沿用已有的。返回现在的额度。
func (s QuotaStore) Usage(raw []byte, now time.Time) (snap Snapshot, fresh bool, err error) {
	parsed, err := ParseUsage(raw, now)
	if err != nil {
		return Snapshot{}, false, err
	}
	recordReading(s.Home, raw, now)
	in, err := s.login()
	parsed = parsed.withPlan(in.Plan)
	if err != nil || in.UUID == "" {
		return parsed, true, err
	}
	prev, err := s.load(in.UUID)
	if err != nil {
		return Snapshot{}, false, err
	}
	merged, fresh := MergeUsage(prev, parsed, now)
	if !fresh {
		return merged.withPlan(in.Plan), false, nil
	}
	return merged, true, s.save(in.UUID, merged)
}

// Event 收下对话里一条 rate_limit_event 的 rate_limit_info，并进已有的额度。没有变化时 changed 为 false。
func (s QuotaStore) Event(info []byte, now time.Time) (snap Snapshot, changed bool, err error) {
	in, err := s.login()
	if err != nil {
		return Snapshot{}, false, err
	}
	var prev *Snapshot
	if in.UUID != "" {
		if prev, err = s.load(in.UUID); err != nil {
			return Snapshot{}, false, err
		}
	}
	snap, changed, err = ApplyEvent(prev, info, now)
	if err != nil {
		return snap, changed, err
	}
	recordReading(s.Home, info, now)
	snap = snap.withPlan(in.Plan)
	if !changed || in.UUID == "" {
		return snap, changed, nil
	}
	return snap, true, s.save(in.UUID, snap)
}

// recordReading 把这份额度也交给 agent-usage（github.com/dzshzx/agent-usage，统计各账号的用量、折算金额并估算每周额度），
// 记进 home 下它的数据目录：Claude Code 只把额度交给调用方，Zeta 不记的话 agent-usage 就没有读数。
// 只在每周读数有变化时追加一行，按 home 下 claude-switch 的切换记录记到对应账号。记不下只写日志，不影响额度本身。
func recordReading(home string, raw []byte, now time.Time) {
	if _, err := reading.Record(home, raw, now); err != nil {
		log.Print("交给 agent-usage 的额度读数没记下：", err)
	}
}
