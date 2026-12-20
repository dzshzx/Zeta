package phonehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
)

const (
	// WakeConfigFileName 是主机配置目录下按需唤醒手机端的配置文件名。
	WakeConfigFileName = "phone-wake.json"

	defaultWakeTimeoutSeconds = 20
	minWakeTimeoutSeconds     = 5
	maxWakeTimeoutSeconds     = 60
	maxWakeCmdTimeout         = 10 * time.Second
)

// WakeConfig 描述按需唤醒手机端的命令与等待超时配置。
type WakeConfig struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"` // 默认 20，钳位 5..60
}

func (c WakeConfig) timeout() time.Duration {
	sec := c.TimeoutSeconds
	if sec <= 0 {
		sec = defaultWakeTimeoutSeconds
	}
	if sec < minWakeTimeoutSeconds {
		sec = minWakeTimeoutSeconds
	}
	if sec > maxWakeTimeoutSeconds {
		sec = maxWakeTimeoutSeconds
	}
	return time.Duration(sec) * time.Second
}

type wakeWaiter struct {
	caller       *core.Client
	replyID      json.RawMessage
	wantDeviceID string
	flightKey    string
	host         string
	clientKey    string
	message      json.RawMessage
	timer        *time.Timer
}

type wakeFlight struct {
	cancel   context.CancelFunc
	canceled bool
}

// loadWakeConfig 实时读取按需唤醒配置：优先使用 Options.WakeConfig 或 ConfigDir/phone-wake.json，
// 再由环境变量 ZETA_PHONE_WAKE_CMD 与 ZETA_PHONE_WAKE_TIMEOUT_SECONDS 覆盖。
func (h *Hub) loadWakeConfig() WakeConfig {
	var cfg WakeConfig
	if h.wakeConfigFn != nil {
		cfg = h.wakeConfigFn()
	} else if h.configDir != "" {
		cfg = readWakeConfigFile(filepath.Join(h.configDir, WakeConfigFileName))
	}
	if v, ok := os.LookupEnv("ZETA_PHONE_WAKE_CMD"); ok {
		cfg.Command = v
	}
	if v, ok := os.LookupEnv("ZETA_PHONE_WAKE_TIMEOUT_SECONDS"); ok {
		s := strings.TrimSpace(v)
		if s != "" {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				cfg.TimeoutSeconds = n
			} else {
				log.Printf("phonehub: 忽略非法的 ZETA_PHONE_WAKE_TIMEOUT_SECONDS=%q", v)
			}
		}
	}
	cfg.Command = strings.TrimSpace(cfg.Command)
	return cfg
}

func readWakeConfigFile(path string) WakeConfig {
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("phonehub: 读取唤醒配置 %s 失败: %v", path, err)
		}
		return WakeConfig{}
	}
	var cfg WakeConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		log.Printf("phonehub: 解析唤醒配置 %s 失败: %v", path, err)
		return WakeConfig{}
	}
	return cfg
}

func (h *Hub) wakeWaitTimeout(cfg WakeConfig) time.Duration {
	if h.wakeTimeoutOverride > 0 {
		return h.wakeTimeoutOverride
	}
	return cfg.timeout()
}

func buildWakeEnv(deviceID, zetaName string) []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+2)
	for _, kv := range base {
		if strings.HasPrefix(kv, "ZETA_PHONE_DEVICE_ID=") || strings.HasPrefix(kv, "ZETA_NAME=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ZETA_PHONE_DEVICE_ID="+deviceID, "ZETA_NAME="+zetaName)
	return env
}

func defaultWakeRunner(ctx context.Context, cmd string, env []string) error {
	c := exec.CommandContext(ctx, "sh", "-c", cmd)
	c.Env = env
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func (w *wakeWaiter) matchesSlot(slotKey string) bool {
	return w.wantDeviceID == "" || memoryDeviceKey(w.wantDeviceID) == slotKey
}

// tryEnqueueWake 在提供端仍离线时挂入唤醒等待队列并单飞触发唤醒；若期间提供端已上线则返回 false。
func (h *Hub) tryEnqueueWake(c *core.Client, replyID json.RawMessage, hostEnv, clientKey, wantDeviceID string, message json.RawMessage, wakeCfg WakeConfig) bool {
	h.mu.Lock()
	if h.resolveClientLocked(wantDeviceID) != nil {
		h.mu.Unlock()
		return false
	}
	flightKey := memoryDeviceKey(wantDeviceID)
	w := &wakeWaiter{
		caller:       c,
		replyID:      replyID,
		wantDeviceID: wantDeviceID,
		flightKey:    flightKey,
		host:         hostEnv,
		clientKey:    clientKey,
		message:      slices.Clone(message),
	}
	startWake, flight, cmdTimeout := h.enqueueWakeLocked(w, wakeCfg)
	h.mu.Unlock()
	if startWake {
		go h.runWake(flightKey, wantDeviceID, wakeCfg.Command, cmdTimeout, flight)
	}
	return true
}

// enqueueWakeLocked 将调用方挂入唤醒等待队列，并对同一 flightKey 单飞去重触发唤醒命令。调用前必须持有 h.mu。
func (h *Hub) enqueueWakeLocked(w *wakeWaiter, cfg WakeConfig) (startWake bool, flight *wakeFlight, cmdTimeout time.Duration) {
	waitDur := h.wakeWaitTimeout(cfg)
	cmdTimeout = min(waitDur, maxWakeCmdTimeout)
	w.timer = time.AfterFunc(waitDur, func() {
		h.onWakeTimeout(w, waitDur)
	})
	h.waiters = append(h.waiters, w)
	if h.wakeFlights[w.flightKey] == nil {
		flight = &wakeFlight{}
		h.wakeFlights[w.flightKey] = flight
		startWake = true
	}
	return startWake, flight, cmdTimeout
}

func (h *Hub) runWake(flightKey, wantDeviceID, cmd string, cmdTimeout time.Duration, flight *wakeFlight) {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()

	h.mu.Lock()
	if h.wakeFlights[flightKey] != flight || flight.canceled {
		h.mu.Unlock()
		return
	}
	flight.cancel = cancel
	runner := h.wakeRunner
	zetaName := h.zetaName
	h.mu.Unlock()

	if runner == nil {
		runner = defaultWakeRunner
	}
	err := runner(ctx, cmd, buildWakeEnv(wantDeviceID, zetaName))

	var failed []*wakeWaiter
	h.mu.Lock()
	canceled := flight.canceled
	if err != nil {
		if h.wakeFlights[flightKey] == flight {
			delete(h.wakeFlights, flightKey)
		}
		if !canceled {
			failed = h.removeWaitersLocked(func(w *wakeWaiter) bool { return w.flightKey == flightKey })
		}
	}
	h.mu.Unlock()

	if len(failed) > 0 {
		var wakeErr error
		if errors.Is(err, context.DeadlineExceeded) {
			wakeErr = fmt.Errorf("唤醒手机端超时: %w", err)
		} else {
			wakeErr = fmt.Errorf("唤醒手机端失败: %w", err)
		}
		for _, w := range failed {
			w.caller.Reply(w.replyID, nil, wakeErr)
		}
	}
}

func (h *Hub) onWakeTimeout(target *wakeWaiter, waitDur time.Duration) {
	var cancels []context.CancelFunc
	var removed bool

	h.mu.Lock()
	if i := slices.Index(h.waiters, target); i >= 0 {
		h.waiters = slices.Delete(h.waiters, i, i+1)
		removed = true
		cancels = h.cancelOrphanFlightsLocked()
	}
	h.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	if !removed {
		return
	}
	var err error
	if target.wantDeviceID != "" {
		err = fmt.Errorf("等待手机设备 %s 唤醒超时（%s）", target.wantDeviceID, waitDur)
	} else {
		err = fmt.Errorf("等待手机端唤醒超时（%s）", waitDur)
	}
	target.caller.Reply(target.replyID, nil, err)
}

func (h *Hub) removeWaitersLocked(pred func(*wakeWaiter) bool) []*wakeWaiter {
	var removed []*wakeWaiter
	kept := h.waiters[:0]
	for _, w := range h.waiters {
		if pred(w) {
			if w.timer != nil {
				w.timer.Stop()
				w.timer = nil
			}
			removed = append(removed, w)
			continue
		}
		kept = append(kept, w)
	}
	for i := len(kept); i < len(h.waiters); i++ {
		h.waiters[i] = nil
	}
	h.waiters = kept
	return removed
}

func (h *Hub) popMatchingWaitersLocked(slotKey string) ([]*wakeWaiter, []context.CancelFunc) {
	matched := h.removeWaitersLocked(func(w *wakeWaiter) bool {
		return w.matchesSlot(slotKey)
	})
	if len(matched) == 0 {
		return nil, nil
	}
	cancels := h.cancelOrphanFlightsLocked()
	return matched, cancels
}

func (h *Hub) cancelOrphanFlightsLocked() []context.CancelFunc {
	if len(h.wakeFlights) == 0 {
		return nil
	}
	active := make(map[string]bool, len(h.waiters))
	for _, w := range h.waiters {
		active[w.flightKey] = true
	}
	var cancels []context.CancelFunc
	for key, f := range h.wakeFlights {
		if active[key] {
			continue
		}
		f.canceled = true
		if f.cancel != nil {
			cancels = append(cancels, f.cancel)
		}
		delete(h.wakeFlights, key)
	}
	return cancels
}

func (h *Hub) dispatchWaitersAsync(waiters []*wakeWaiter) {
	if len(waiters) == 0 {
		return
	}
	go func() {
		defer func() {
			h.mu.Lock()
			h.dispatching -= len(waiters)
			h.mu.Unlock()
		}()
		for _, w := range waiters {
			res, err := h.dispatchCall(w.caller, w.replyID, w.host, w.clientKey, w.wantDeviceID, w.message, false)
			if err != nil {
				w.caller.Reply(w.replyID, nil, err)
			} else if res != core.Later {
				w.caller.Reply(w.replyID, res, nil)
			}
		}
	}()
}
