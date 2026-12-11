package host

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
)

// 手机本机 Debian 里的 zeta-helper 只有一套装法（hostlink.Program.Ensure）：手机端自己跑单次子命令前经
// EnsureLocalHelper 装，会话列表、对话起 serve 前经 OpenServe 装。不管哪条先装，结果都是留最近装的两份、
// 不带版本的 zeta-helper 链接指向新装的；后到的那条看到装好了直接用。
func TestLocalHelperInstallSameWhicheverPathFirst(t *testing.T) {
	if testing.Short() {
		t.Skip("local helper install e2e tests run only in full gate")
	}
	program := loadTestHelper(t)
	for _, c := range []struct {
		name  string
		order []installPath
	}{
		{"单次子命令", []installPath{viaHelper, viaServe}},
		{"serve", []installPath{viaServe, viaHelper}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeDebianHost(t)
			devices := &Devices{Helper: program}
			devices.SetLocal(f.env)
			bin := seedOldVersions(t, f.home)

			c.order[0](t, devices, f, program)
			checkInstalled(t, bin, program)
			current := filepath.Join(bin, hostlink.ZetaHelper+"-"+program.Version)
			before, err := os.Stat(current)
			if err != nil {
				t.Fatal(err)
			}
			// 后到的那条看到装好了直接用，不再装一遍
			c.order[1](t, devices, f, program)
			checkInstalled(t, bin, program)
			if after, err := os.Stat(current); err != nil || !after.ModTime().Equal(before.ModTime()) {
				t.Errorf("后到的那条又装了一遍：%v", err)
			}
		})
	}
}

// installPath 是装 zeta-helper 的一条路。
type installPath func(t *testing.T, devices *Devices, f *fakeDebianHost, program *hostlink.Program)

// viaHelper：手机端跑单次子命令前经中枢装（local.ensure_helper）。
func viaHelper(t *testing.T, devices *Devices, _ *fakeDebianHost, program *hostlink.Program) {
	t.Helper()
	path, err := devices.EnsureLocalHelper()
	if err != nil || path != program.RelativePath(LinuxName) {
		t.Fatalf("EnsureLocalHelper：%q %v，要 %q", path, err, program.RelativePath(LinuxName))
	}
}

// viaServe：会话列表、对话起 serve 前装。
func viaServe(t *testing.T, _ *Devices, f *fakeDebianHost, program *hostlink.Program) {
	t.Helper()
	p, err := hostlink.OpenServe(hostlink.NewLocalShell(f.env, LinuxName), program)
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
}

// seedOldVersions 在 home 的 bin 目录里放两份旧版本，返回 bin 目录：更早的那份装新版时删掉。
func seedOldVersions(t *testing.T, home string) string {
	t.Helper()
	bin := filepath.Join(home, ".cache", LinuxName, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, old := range []string{"zeta-helper-0000000000000000", "zeta-helper-1111111111111111"} {
		path := filepath.Join(bin, old)
		if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Duration(2-i) * time.Hour)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

// checkInstalled：bin 里是最近装的两份加不带版本的链接，链接指向 program 这一版。
func checkInstalled(t *testing.T, bin string, program *hostlink.Program) {
	t.Helper()
	entries, err := os.ReadDir(bin)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	current := hostlink.ZetaHelper + "-" + program.Version
	want := []string{hostlink.ZetaHelper, hostlink.ZetaPeers, hostlink.ZetaPhoneUse, "zeta-helper-1111111111111111", current}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("bin 里是 %v，要 %v（最近两份加链接）", names, want)
	}
	if link, err := os.Readlink(filepath.Join(bin, hostlink.ZetaHelper)); err != nil || link != current {
		t.Errorf("链接：%q %v，要指向 %q", link, err, current)
	}
	if link, err := os.Readlink(filepath.Join(bin, hostlink.ZetaPeers)); err != nil || link != current {
		t.Errorf("zeta-peers 链接：%q %v，要指向 %q", link, err, current)
	}
	if link, err := os.Readlink(filepath.Join(bin, hostlink.ZetaPhoneUse)); err != nil || link != current {
		t.Errorf("zeta-phone-use 链接：%q %v，要指向 %q", link, err, current)
	}
}
