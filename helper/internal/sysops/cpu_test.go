package sysops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadCPUTimes(t *testing.T) {
	stat := filepath.Join(t.TempDir(), "stat")
	if err := os.WriteFile(stat, []byte("cpu  100 5 50 800 20 3 2 0 9 9\ncpu0 1 2 3 4 5 6 7 8 9 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCPUTimes(stat)
	if err != nil || got != (CPUTimes{Idle: 820, Total: 980}) {
		t.Fatalf("got %+v %v", got, err)
	}
	if err := os.WriteFile(stat, []byte("intr 1 2 3 4 5 6 7 8 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCPUTimes(stat); err == nil {
		t.Fatal("第一行不是 cpu 也读出来了")
	}
}

func TestCPUPct(t *testing.T) {
	for _, c := range []struct {
		prev, cur CPUTimes
		pct       int
		ok        bool
	}{
		{CPUTimes{0, 0}, CPUTimes{75, 100}, 25, true},
		{CPUTimes{0, 0}, CPUTimes{0, 100}, 100, true},
		{CPUTimes{0, 0}, CPUTimes{100, 100}, 0, true},
		{CPUTimes{0, 0}, CPUTimes{55, 200}, 72, true},
		{CPUTimes{0, 0}, CPUTimes{53, 200}, 74, true},
		{CPUTimes{50, 100}, CPUTimes{50, 100}, 0, false},
		{CPUTimes{50, 100}, CPUTimes{10, 90}, 0, false},
	} {
		if pct, ok := CPUPct(c.prev, c.cur); pct != c.pct || ok != c.ok {
			t.Errorf("%+v → %+v：%d %v，要 %d %v", c.prev, c.cur, pct, ok, c.pct, c.ok)
		}
	}
}

type fakeCPU struct {
	readings []CPUTimes
	reads    int
	slept    time.Duration
	clock    time.Time
}

func (f *fakeCPU) meter() *CPUMeter {
	return &CPUMeter{
		Read: func() (CPUTimes, error) {
			if f.reads >= len(f.readings) {
				return CPUTimes{}, errors.New("no more readings")
			}
			f.reads++
			return f.readings[f.reads-1], nil
		},
		Now:   func() time.Time { return f.clock },
		Sleep: func(d time.Duration) { f.slept += d; f.clock = f.clock.Add(d) },
	}
}

func TestCPUMeter(t *testing.T) {
	f := &fakeCPU{
		clock: time.Unix(1000, 0),
		readings: []CPUTimes{
			{0, 0}, {50, 100},
			{140, 200},
			{140, 300},
			{150, 400},
		},
	}
	m := f.meter()
	if pct, ok := m.Percent(); !ok || pct != 50 || f.reads != 2 || f.slept != CPUSample {
		t.Fatalf("第一次：%d %v，读 %d 次，睡 %v", pct, ok, f.reads, f.slept)
	}
	f.clock = f.clock.Add(200 * time.Millisecond)
	if pct, ok := m.Percent(); !ok || pct != 50 || f.reads != 2 {
		t.Fatalf("隔 0.2 秒：%d %v，读 %d 次", pct, ok, f.reads)
	}
	f.clock = f.clock.Add(2 * time.Second)
	if pct, ok := m.Percent(); !ok || pct != 10 || f.reads != 3 || f.slept != CPUSample {
		t.Fatalf("隔两秒：%d %v，读 %d 次，睡 %v", pct, ok, f.reads, f.slept)
	}
	f.clock = f.clock.Add(10 * time.Minute)
	if pct, ok := m.Percent(); !ok || pct != 90 || f.reads != 5 || f.slept != 2*CPUSample {
		t.Fatalf("隔十分钟：%d %v，读 %d 次，睡 %v", pct, ok, f.reads, f.slept)
	}
	f.clock = f.clock.Add(time.Second)
	if _, ok := m.Percent(); ok {
		t.Fatal("读不了也答了数")
	}
}
