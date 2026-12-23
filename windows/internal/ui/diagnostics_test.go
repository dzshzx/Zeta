package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/redact"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// openDiag 加一台 box，在真 serve 的临时家目录里摆好诊断页要读的日志，打开诊断页、等读到清单：一个在跑的对话（带标题，
// 错误输出里有个假 token）、一份结束的、一个调试日志。假值见仓根 .gitleaks-test-values.toml。在跑的那份等核心起来以后再摆：
// 核心收到第一个请求时才起来，起来时扫一遍托管目录，进程不在了的（这里本来就没有进程）当成结束的删掉，所以先问它一次。
func openDiag(t *testing.T, f *settingsFixture) {
	t.Helper()
	f.withHosts(t, "box")
	f.ensureServe(t)
	f.click(t, "设置")
	if _, err := f.serve.Call(context.Background(), "diag.files", nil); err != nil {
		t.Fatal(err)
	}
	f.serve.Write(t, ".cache/zeta-dev/hosts/k1/err.log", "MCP 连不上：Authorization: Bearer fake-token-1\nboom\n")
	f.serve.Write(t, ".cache/zeta-dev/hosts/k1/meta.json", `{"pid":1,"harness":"agy","title":"修登录"}`+"\n")
	f.serve.Write(t, ".cache/zeta-dev/stderr/old.log", "# zeta: agy 退出码 1\nError: spawn npx ENOENT\n")
	f.serve.Write(t, ".gemini/antigravity-cli/log/d1.log", "[DEBUG] started\n")
	f.click(t, "诊断")
	f.until(t, "读到日志清单", func() bool { return f.shows("修登录") })
}

func TestDiagnosticsPage(t *testing.T) {
	f := newSettingsFixture(t)
	openDiag(t, f)
	f.see(t, "对话进程的错误输出", "Antigravity 调试日志", "old.log", "d1.log", "导出诊断包")
	f.notSee(t, "box · 对话进程的错误输出") // 只有一台时组名不带设备名

	f.click(t, "修登录")
	f.until(t, "读到内容", func() bool { return f.shows("MCP 连不上：Authorization: Bearer " + redact.Mask + "\nboom\n") })
	f.notSee(t, "MCP 连不上：Authorization: Bearer fake-token-1\nboom\n")
	f.see(t, "复制", "刷新")
	f.notSee(t, "Esc") // 这时 Esc 回到清单，「返回应用」旁边不标
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDiag || !f.shows("old.log") {
		t.Fatalf("Esc 应回到清单，现在是 %q：%q", f.app.page, f.tt.Texts())
	}
	f.see(t, "Esc")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageHome {
		t.Fatalf("再按 Esc 回到对话，现在是 %q", f.app.page)
	}
}

func TestDiagnosticsDisconnectedDevice(t *testing.T) {
	f := newSettingsFixture(t)
	hosts := f.withHosts(t, "box", "lab")
	if err := f.hub.SetConnected(hosts[1].ID, false); err != nil {
		t.Fatal(err)
	}
	f.click(t, "设置")
	f.click(t, "诊断")
	f.until(t, "读到 box 的清单", func() bool { return f.shows("box · 对话进程的错误输出") })
	f.see(t, "lab · CLI 日志", "该设备的「连接」已关闭，开启连接后方可查看。", "对话进程暂无标准错误输出", "暂无调试日志")
}

func TestDiagnosticsExport(t *testing.T) {
	f := newSettingsFixture(t)
	// 这台电脑上的安装记录：msiexec 写的是带 BOM 的 UTF-16
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "msi-install.log"), utf16le("安装开始 password=fake-pass-1\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.app.DiagDir = local
	var saved []byte
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
		if title != "导出诊断包" || !strings.HasPrefix(name, "zeta-diag-") || !strings.HasSuffix(name, ".zip") {
			t.Errorf("保存对话框：%q %q", title, name)
		}
		saved = data
		return `C:\Users\someone\Downloads\` + name, nil
	}
	openDiag(t, f)
	f.click(t, "导出诊断包")
	f.until(t, "存好", func() bool { return f.showsPrefix(`已保存到 C:\Users\someone\Downloads\zeta-diag-`) })

	files := unzip(t, saved)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	want := []string{"box/agy-debug/d1.log", "box/finished/old.log", "box/running/k1.log", "本机/msi-install.log", "环境.txt"}
	if !slices.Equal(names, want) {
		t.Fatalf("包里的文件：%q，要 %q", names, want)
	}
	if s := files["box/running/k1.log"]; strings.Contains(s, "fake-token-1") || !strings.Contains(s, redact.Mask) || !strings.Contains(s, "boom") {
		t.Errorf("在跑的错误输出要打码：%q", s)
	}
	if s := files["本机/msi-install.log"]; s != "安装开始 password="+redact.Mask+"\r\n" {
		t.Errorf("安装记录要转成 UTF-8 并打码：%q", s)
	}
	env := files["环境.txt"]
	for _, s := range []string{"Zeta 版本：0.8.0（80）", "设备 box：地址 box", "界面缩放："} {
		if !strings.Contains(env, s) {
			t.Errorf("环境里没有 %q：%s", s, env)
		}
	}
}

func TestDiagnosticsExportFailure(t *testing.T) {
	f := newSettingsFixture(t)
	failing := true
	testSystem(f.app).Save = func(_, name string, _ []mygo.FileFilter, _ []byte) (string, error) {
		if failing {
			return "", errors.New("磁盘已满")
		}
		return `C:\Users\someone\Downloads\` + name, nil
	}
	openDiag(t, f)
	f.click(t, "导出诊断包")
	f.until(t, "说明没存成", func() bool { return f.shows("导出失败：磁盘已满") })
	failing = false
	f.click(t, "导出诊断包")
	f.until(t, "存好", func() bool { return f.showsPrefix(`已保存到 C:\Users\someone\Downloads\zeta-diag-`) })
	f.notSee(t, "导出失败：磁盘已满")
}

func utf16le(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, r := range s {
		out = append(out, byte(r), byte(r>>8)) // 测试里的字都在基本平面
	}
	return out
}

func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, zf := range zr.File {
		r, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[zf.Name] = string(b)
	}
	return out
}

func withRunLog(t *testing.T, f *settingsFixture) (*runlog.Log, string) {
	t.Helper()
	dir := t.TempDir()
	at := now.Add(-time.Hour)
	l := runlog.Open(dir, func() time.Time { at = at.Add(time.Second); return at })
	l.Add(runlog.Info, runlog.App, "Zeta 0.8.0 启动")
	l.Add(runlog.Warn, runlog.Chat, "w1 重新打开失败：Authorization: Bearer fake-token-1")
	l.Add(runlog.Error, runlog.Device, "会话列表连不上")
	f.app.RunLog, f.app.DiagDir = l, dir
	return l, dir
}

func TestDiagnosticsRunLog(t *testing.T) {
	f := newSettingsFixture(t)
	l, dir := withRunLog(t, f)
	f.tt.Resize(uitest.WindowWidth, 1400)
	openDiag(t, f)
	f.see(t, "运行日志", "查看运行日志", "共 3 条，1 条警告", "1 条错误", "环境", "Zeta 版本", "0.8.0（80）", "界面缩放", "100%")

	f.click(t, "查看运行日志")
	f.see(t, "类别", "级别", "Zeta 0.8.0 启动", "会话列表连不上", "14:00:03 · 设备", "错误")
	catRect, okCat := f.tt.Find("类别")
	lvlRect, okLvl := f.tt.Find("级别")
	if !okCat || !okLvl || catRect.Y-lvlRect.Y > 6 || lvlRect.Y-catRect.Y > 6 {
		t.Fatalf("运行日志筛选「类别」与「级别」应紧凑合并为同一横排：cat=%+v lvl=%+v", catRect, lvlRect)
	}
	f.notSee(t, "w1 重新打开失败：Authorization: Bearer fake-token-1")
	f.see(t, "w1 重新打开失败：Authorization: Bearer "+redact.Mask)

	f.click(t, "全部")
	f.clickMenuItem(t, "对话")
	f.see(t, "w1 重新打开失败：Authorization: Bearer "+redact.Mask)
	f.notSee(t, "会话列表连不上", "Zeta 0.8.0 启动")
	f.click(t, "全部")
	f.clickMenuItem(t, "仅看错误")
	f.see(t, "没有符合条件的记录")

	f.click(t, "对话")
	f.clickMenuItem(t, "全部")
	l.Add(runlog.Error, runlog.Device, "又连不上")
	tester.Refresh(f.tt)
	f.see(t, "又连不上")

	// Esc 先回到诊断的清单
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.page != pageDiag || !f.shows("查看运行日志") {
		t.Fatalf("Esc 应回到诊断清单：%q", f.tt.Texts())
	}

	f.click(t, "查看运行日志")
	f.click(t, "清空")
	f.see(t, "清空运行日志？")
	f.clickButton(t, "清空", 0) // 对话框开着时只有它那一个按得到
	f.tt.Frame()
	f.see(t, "暂无记录")
	if _, err := os.Stat(filepath.Join(dir, runlog.FileName)); !os.IsNotExist(err) {
		t.Fatalf("文件还在：%v", err)
	}
	if len(l.Entries()) != 0 {
		t.Fatal("内存里还有")
	}
}

func TestDiagnosticsExportCarriesRunLog(t *testing.T) {
	f := newSettingsFixture(t)
	withRunLog(t, f)
	var saved []byte
	testSystem(f.app).Save = func(_, name string, _ []mygo.FileFilter, data []byte) (string, error) {
		saved = data
		return `C:\Users\someone\Downloads\` + name, nil
	}
	openDiag(t, f)
	// 带运行日志时导出项位于首屏下方。
	f.tt.Scroll(ui.Point{X: 800, Y: 520}, 0, 1200)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	f.click(t, "导出诊断包")
	f.until(t, "存好", func() bool { return f.showsPrefix(`已保存到 `) })
	got := unzip(t, saved)["本机/"+runlog.FileName]
	for _, s := range []string{"信息 [应用] Zeta 0.8.0 启动", "出错 [设备] 会话列表连不上", "Bearer " + redact.Mask} {
		if !strings.Contains(got, s) {
			t.Errorf("诊断包里的运行日志没有 %q：%q", s, got)
		}
	}
	if strings.Contains(got, "fake-token-1") {
		t.Errorf("没打码：%q", got)
	}
}
