package sysops

import (
	"bytes"
	"errors"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	CPUMinWindow = 500 * time.Millisecond
	CPUMaxAge    = 5 * time.Minute
	CPUSample    = 100 * time.Millisecond
)

// CPUTimes 是 /proc/stat 汇总行里的（空闲，总计）jiffies。
type CPUTimes struct{ Idle, Total int64 }

// ReadCPUTimes 读 stat 文件第一行：空闲含 iowait；总计是 user 到 steal 八项之和。
func ReadCPUTimes(stat string) (CPUTimes, error) {
	data, err := os.ReadFile(stat)
	if err != nil {
		return CPUTimes{}, err
	}
	line, _, _ := bytes.Cut(data, []byte("\n"))
	fields := strings.Fields(string(line))
	if len(fields) < 9 || fields[0] != "cpu" {
		return CPUTimes{}, errors.New("no cpu line in " + stat)
	}
	var values [8]int64
	var total int64
	for i := range values {
		if values[i], err = strconv.ParseInt(fields[i+1], 10, 64); err != nil {
			return CPUTimes{}, err
		}
		total += values[i]
	}
	return CPUTimes{Idle: values[3] + values[4], Total: total}, nil
}

// CPUPct 是两次读数之间的忙碌占比，夹在 0 到 100，逢五取偶；计数器没前进（或倒退）时 ok 为 false。
func CPUPct(prev, cur CPUTimes) (pct int, ok bool) {
	total := cur.Total - prev.Total
	if total <= 0 {
		return 0, false
	}
	busy := total - (cur.Idle - prev.Idle)
	return max(0, min(100, int(math.RoundToEven(100*float64(busy)/float64(total))))), true
}

// CPUMeter 记着上一次的读数。Read、Now、Sleep 可在测试中替换。
type CPUMeter struct {
	Read  func() (CPUTimes, error)
	Now   func() time.Time
	Sleep func(time.Duration)

	mu   sync.Mutex
	at   time.Time
	last CPUTimes
	pct  int
}

func NewCPUMeter() *CPUMeter {
	return &CPUMeter{
		Read:  func() (CPUTimes, error) { return ReadCPUTimes("/proc/stat") },
		Now:   time.Now,
		Sleep: time.Sleep,
	}
}

// Percent 给出整机 CPU 忙碌百分比；读不了 /proc/stat 时 ok 为 false。
func (m *CPUMeter) Percent() (pct int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.Now()
	age := now.Sub(m.at)
	if !m.at.IsZero() && age >= 0 && age < CPUMinWindow {
		return m.pct, true
	}
	cur, err := m.Read()
	if err != nil {
		return 0, false
	}
	if !m.at.IsZero() && age >= CPUMinWindow && age <= CPUMaxAge {
		pct, ok = CPUPct(m.last, cur)
	}
	if !ok {
		prev := cur
		m.Sleep(CPUSample)
		if cur, err = m.Read(); err != nil {
			return 0, false
		}
		if pct, ok = CPUPct(prev, cur); !ok {
			return 0, false
		}
		now = now.Add(CPUSample)
	}
	m.at, m.last, m.pct = now, cur, pct
	return pct, true
}

// CPUReply 是 system.cpu 的结果。
type CPUReply struct {
	Percent *int `json:"percent"`
	Cores   int  `json:"cores"`
}

// HostCPU 是核心里共用的整机 CPU 采样器。
var HostCPU = NewCPUMeter()

// ReadHostCPU 返回当前主机 CPU 忙碌百分比与逻辑核数。
func ReadHostCPU() CPUReply {
	reply := CPUReply{Cores: runtime.NumCPU()}
	if pct, ok := HostCPU.Percent(); ok {
		reply.Percent = &pct
	}
	return reply
}
