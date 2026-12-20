// Package host 是桌面版碰远程设备的几样事：中枢用的 Devices（会话列表的订阅、对话的连接、查目录、取图）、加设备时的探测，
// 和桌面版自己定的两样：Zeta 在那边的目录名 LinuxName、编进程序的 zeta-helper（LoadProgram）。在主机上跑命令、装程序、
// serve 连接这些客户端共用的在 client/hostlink，SSH 在 client/sshlink。
package host

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/hub/locales"
)

// LinuxName 是 Zeta 在那边的目录名（ZETA_NAME）：正式版是 zeta，和手机正式版是同一个包；别的构建（测试版、go run、测试）是
// zeta-dev，和手机测试版是同一个包。同一个包在一台主机上只用一份 zeta-helper 和一个核心，几个客户端读的是同一份状态。
var LinuxName = linuxName(appversion.Current().Release())

func linuxName(release bool) string {
	if release {
		return "zeta"
	}
	return "zeta-dev"
}

// LoadProgram 通过 read 读取程序 name（如 hostlink.ZetaHelper，也是资产目录名）各架构的二进制。正式版的还带下载地址：
// 主机装它时自己从这个版本的 Release 下载，下不动才由这一头传（见 hostlink.Program.Ensure）。
func LoadProgram(read func(string) ([]byte, error), name string) (*hostlink.Program, error) {
	binaries := map[string][]byte{}
	for _, arch := range hostlink.Arches {
		data, err := read(name + "/linux-" + arch)
		if err != nil {
			return nil, locales.Wrap(err, func(e string) string { return locales.HostBundledProgramMissing(name, e) })
		}
		binaries[arch] = data
	}
	program := hostlink.NewProgram(name, binaries)
	v := appversion.Current()
	program.Build = programBuild(v)
	program.Download = programDownload(name, v)
	return program, nil
}

// programBuild 将客户端构建号（git 提交计数，正式/带版本构建 > 0；本地未注入时为 0）映射为单调构建号，
// 不依赖外部时间戳，也不改变内嵌 zeta-helper 二进制字节。
func programBuild(v appversion.Version) int64 {
	if v.Code > 0 {
		return int64(v.Code)
	}
	return 0
}

func programDownload(name string, v appversion.Version) func(arch string) string {
	if !v.Release() {
		return nil
	}
	base := appversion.Repo + "/releases/download/" + appversion.SourceRef(v.Name) + "/" + name + "-linux-"
	return func(arch string) string { return base + arch + ".gz" }
}
