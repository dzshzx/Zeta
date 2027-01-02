package runlog

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/redact"
)

func clock() func() time.Time {
	at := time.Date(2026, 11, 23, 10, 0, 0, 0, time.Local)
	return func() time.Time {
		at = at.Add(time.Millisecond)
		return at
	}
}

func TestAddWritesAndReadsBack(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, clock())
	l.Add(Info, App, "  Zeta 0.8.0 启动  ")
	l.Add(Error, Chat, "第一行\n第二行")
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	want := "2026-11-23 10:00:00.001 信息 [应用] Zeta 0.8.0 启动\n2026-11-23 10:00:00.002 出错 [对话] 第一行\n    第二行\n"
	if string(data) != want {
		t.Fatalf("文件：%q，要 %q", data, want)
	}
	got := Open(dir, clock()).Entries()
	if len(got) != 2 || got[1].Message != "第一行\n第二行" || got[1].Level != Error || got[1].Topic != Chat || got[0].Message != "Zeta 0.8.0 启动" {
		t.Fatalf("读回：%+v", got)
	}
}

func TestStandardLogGoesIn(t *testing.T) {
	l := Open(t.TempDir(), clock())
	std := log.New(l, "", 0)
	std.Printf("chat: %s 的 conv.state 解不开：%v", "w1", "boom")
	std.Printf("host: 会话列表的推送解不开")
	std.Printf("zeta: 设置没存上")
	std.Printf("hub: 清理已删会话布局失败")
	std.Printf("chat info: open start conv=w1")
	std.Printf("host info: serve[chat:r-1] connected")
	std.Printf("zeta error: 崩溃恢复")
	std.Printf("mygo: 别的库")
	std.Printf("mygo info: 未知前缀带 info 不吞头")
	got := l.Entries()
	want := []struct {
		level Level
		topic Topic
		text  string
	}{
		{Warn, Chat, "w1 的 conv.state 解不开：boom"},
		{Warn, Device, "会话列表的推送解不开"},
		{Warn, App, "设置没存上"},
		{Warn, App, "清理已删会话布局失败"},
		{Info, Chat, "open start conv=w1"},
		{Info, Device, "serve[chat:r-1] connected"},
		{Error, App, "崩溃恢复"},
		{Warn, App, "mygo: 别的库"},
		{Warn, App, "mygo info: 未知前缀带 info 不吞头"},
	}
	if len(got) != len(want) {
		t.Fatalf("记了 %d 条：%+v", len(got), got)
	}
	for i, w := range want {
		if got[i].Topic != w.topic || got[i].Message != w.text || got[i].Level != w.level {
			t.Errorf("第 %d 条：%+v，要 level=%v topic=%v text=%q", i, got[i], w.level, w.topic, w.text)
		}
	}
}

func TestRedactsBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, clock())
	l.Add(Warn, Device, "连不上：Authorization: Bearer fake-token-1 password=fake-pass-1")
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	for _, s := range []string{string(data), l.Entries()[0].Message} {
		if strings.Contains(s, "fake-token-1") || strings.Contains(s, "fake-pass-1") || !strings.Contains(s, redact.Mask) {
			t.Errorf("没打码：%q", s)
		}
	}
}

func TestRotates(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, clock())
	msg := strings.Repeat("长", 300)
	n := 3 * MaxBytes / 950
	for i := 0; i < n; i++ {
		l.Add(Info, App, msg)
	}
	cur, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.Stat(filepath.Join(dir, FileName+".1"))
	if err != nil {
		t.Fatal("没换下旧的一份：", err)
	}
	if cur.Size() > MaxBytes || old.Size() > MaxBytes {
		t.Fatalf("超过上限：%d %d", cur.Size(), old.Size())
	}
	back := Open(dir, clock()).Entries()
	if len(back) != Capacity {
		t.Fatalf("读回 %d 条，要 %d（内存里只留这么多）", len(back), Capacity)
	}
	if !back[0].At.Before(back[len(back)-1].At) {
		t.Fatal("旧的要在前")
	}
}

func TestTruncatesLongMessages(t *testing.T) {
	l := Open("", clock())
	l.Add(Info, App, strings.Repeat("字", MaxMessage+10))
	if got := []rune(l.Entries()[0].Message); len(got) != MaxMessage+len([]rune("…（截断）")) {
		t.Fatalf("截断后 %d 字", len(got))
	}
}

func TestClear(t *testing.T) {
	dir := t.TempDir()
	l := Open(dir, clock())
	changes := 0
	l.OnChange(func() { changes++ })
	l.Add(Info, App, "一")
	if err := os.WriteFile(filepath.Join(dir, FileName+".1"), []byte("旧的\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(l.Entries()) != 0 || changes != 2 {
		t.Fatalf("清空后 %d 条，通知 %d 次", len(l.Entries()), changes)
	}
	for _, name := range []string{FileName, FileName + ".1"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s 还在：%v", name, err)
		}
	}
	l.Add(Warn, App, "二")
	if got := Open(dir, clock()).Entries(); len(got) != 1 || got[0].Message != "二" {
		t.Fatalf("清空后再记：%+v", got)
	}
}

func TestParseSkipsGarbage(t *testing.T) {
	data := "2026-11-23 10:00:00.001 信息 [应用] 好的\n半行坏的\n    坏的后续\n2026-11-23 10:00:00.002 未知 [应用] 认不出的轻重\n" +
		"2026-11-23 10:00:00.003 警告 [设备] 也好\n    第二行\n"
	got := ParseIn([]byte(data), nil)
	if len(got) != 2 || got[0].Message != "好的" || got[1].Message != "也好\n第二行" || got[1].Topic != Device {
		t.Fatalf("%+v", got)
	}
}

func TestMatches(t *testing.T) {
	e := Entry{Level: Warn, Topic: Chat}
	for _, c := range []struct {
		topic Topic
		min   Level
		want  bool
	}{{"", Info, true}, {Chat, Warn, true}, {App, Info, false}, {"", Error, false}} {
		if got := e.Matches(c.topic, c.min); got != c.want {
			t.Errorf("Matches(%q, %v) = %v", c.topic, c.min, got)
		}
	}
}

func TestFormatAndOpenRespectLocation(t *testing.T) {
	dir := t.TempDir()
	zone := time.FixedZone("UTC+5", 5*3600)
	utc := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
	l := OpenIn(dir, func() time.Time { return utc }, zone)
	l.Add(Info, App, "按指定时区记录")
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "2026-12-02 15:30:00.000 ") {
		t.Fatalf("日志应按指定时区写墙钟时间：%q", data)
	}
	reopened := OpenIn(dir, nil, zone).Entries()
	if len(reopened) != 1 || !reopened[0].At.Equal(utc) {
		t.Fatalf("按同一时区重读后时刻应一致：%+v，期望 %v", reopened, utc)
	}
	zone2 := time.FixedZone("UTC-3", -3*3600)
	l.SetLocation(zone2)
	l.Add(Warn, Device, "切换时区后")
	data, err = os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "2026-12-02 07:30:00.000 警告 [设备] 切换时区后") {
		t.Fatalf("SetLocation 后未按新时区写入：%q", data)
	}
	defaultDir := t.TempDir()
	defLog := Open(defaultDir, func() time.Time { return utc })
	defLog.Add(Info, App, "默认时区写 UTC 时刻")
	defBack := Open(defaultDir, nil).Entries()
	if len(defBack) != 1 || !defBack[0].At.Equal(utc) {
		t.Fatalf("默认时区重读 UTC 写入后时刻漂移：%+v，期望 %v", defBack, utc)
	}
	parsed := ParseIn([]byte(FormatIn(Entry{At: utc, Level: Info, Topic: App, Message: "直调 FormatIn"}, nil)), nil)
	if len(parsed) != 1 || !parsed[0].At.Equal(utc) {
		t.Fatalf("Format/Parse 往返 UTC 时刻漂移：%+v，期望 %v", parsed, utc)
	}
}
