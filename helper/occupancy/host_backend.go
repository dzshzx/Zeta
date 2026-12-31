package occupancy

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// HostSocketBackend 基于新 helper/host（meta.json + host.sock）实现的 HostBackend。
type HostSocketBackend struct {
	Home string
}

// ListHosts 扫描 ~/.cache/zeta*/hosts/* 下仍在运行的托管进程。
func (b *HostSocketBackend) ListHosts() []HostedProcess {
	cacheDir := filepath.Join(strings.TrimRight(b.Home, "/"), ".cache")
	pkgs, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil
	}
	var out []HostedProcess
	for _, pkg := range pkgs {
		if !pkg.IsDir() || !strings.HasPrefix(pkg.Name(), "zeta") {
			continue
		}
		hostsDir := filepath.Join(cacheDir, pkg.Name(), "hosts")
		entries, err := os.ReadDir(hostsDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(hostsDir, e.Name())
			snap, err := host.SnapshotDir(dir)
			if err != nil {
				continue
			}
			h, err := sessionproto.ParseHarness(snap.Meta.Harness)
			if err != nil {
				continue
			}
			out = append(out, HostedProcess{
				Dir:     dir,
				Package: pkg.Name(),
				PID:     snap.Meta.PID,
				Harness: h,
				Session: snap.Meta.Session,
				Device:  Device{Name: snap.Meta.Client.Name, Local: snap.Meta.Client.Local},
			})
		}
	}
	return out
}

// SessionOf 返回托管目录当前承载的会话号；优先查 host.sock 实时快照，连不上时退回 meta.json。
func (b *HostSocketBackend) SessionOf(dir string) string {
	if snap, err := host.SnapshotDir(dir); err == nil {
		return snap.Meta.Session
	}
	if m, err := host.ReadMeta(dir); err == nil {
		return m.Session
	}
	return ""
}

// DeviceOf 从托管目录的 meta.json 读取客户端设备信息。
func (b *HostSocketBackend) DeviceOf(dir string) Device {
	m, err := host.ReadMeta(dir)
	if err != nil {
		return Device{}
	}
	return Device{Name: m.Client.Name, Local: m.Client.Local}
}

// IsBusy 经 host.sock 读取实时快照判断托管进程是否正忙；守护进程仍存活但连不上时保守按忙处理，已退出或无存活进程则判闲。
func (b *HostSocketBackend) IsBusy(dir string) bool {
	snap, err := host.SnapshotDir(dir)
	if err != nil {
		return !isHostExitedErr(err) && host.DirAlive(dir)
	}
	return snap.Active()
}

func isHostExitedErr(err error) bool {
	return err.Error() == "exited" ||
		errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ECONNREFUSED)
}

// RequestRelease 经 host.sock 向托管进程发送 release 控制帧。
func (b *HostSocketBackend) RequestRelease(dir string) error {
	return host.ReleaseDir(dir, false)
}
