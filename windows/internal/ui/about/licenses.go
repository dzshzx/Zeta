package about

import (
	_ "embed"
	"errors"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/hub/assets"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// License 是一项开源许可：程序里带着的一个模块，或 Go 标准库。全文由 hub/scripts/assets.sh 从模块目录里取，编进程序。
type License struct {
	Where   string // app：Windows 程序链接的；host：带到主机上的 zeta-helper 链接的
	Module  string // 模块路径，Go 标准库是 "Go"
	Version string
	file    string // assets 里 licenses/ 下的文件名
	text    string // 全文直接带在这里的，没有 file
}

// Text 是许可证全文。
func (l License) Text() string {
	if l.text != "" {
		return l.text
	}
	return readLicense(l.file)
}

// zetaLicense 是 Zeta 自己的许可证（Apache-2.0）全文。
func zetaLicense() string { return readLicense("Zeta") }

func readLicense(file string) string {
	data, err := assets.Read("licenses/" + file)
	if err != nil {
		return locales.AboutLicenseTextFailed(err.Error())
	}
	return string(data)
}

// licenses 读 assets 里的 index.tsv：一行一项，用在哪（app、host）、模块、版本、文件名，以制表符分隔。
func licenses() ([]License, error) {
	data, err := assets.Read("licenses/index.tsv")
	if err != nil {
		return nil, err
	}
	var out []License
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 || (f[0] != "app" && f[0] != "host") {
			return nil, errors.New(locales.AboutLicensesBadLine(i+1, strconv.Quote(line)))
		}
		out = append(out, License{Where: f[0], Module: f[1], Version: f[2], file: f[3]})
	}
	return append(out, lucide, misans, miuixIcons), nil
}

// miuixIcons 是 5 个文件类型图标（widget/icons/{video,audio,pdf,file-archive,slide}.svg），路径取自 MiuixSymbolIcons（Apache-2.0），
// 许可全文直接复用仓根 LICENSE（assets 里的 Zeta），版本号固定为取材时的版本。
var miuixIcons = License{
	Where:   "app",
	Module:  "Miuix (MiuixSymbolIcons)",
	Version: "0.9.5-rc06",
	file:    "Zeta",
}

// lucide 是工作流与协同队伍用的几个图标（widget/icons/lucide-*.svg），不是 Go 模块，assets 里没有它的许可，单独带着。
//
//go:embed lucide-LICENSE.txt
var lucideLicense string

var lucide = License{Where: "app", Module: "Lucide", Version: "1.77.0", text: lucideLicense}

// misans 是桌面端随包内嵌的小米官方可变字体（windows/internal/fonts），非 Go 模块，许可全文随关于页一并内嵌。
//
//go:embed misans-LICENSE.txt
var misansLicense string

var misans = License{Where: "app", Module: "MiSans VF", Version: "4.009", text: misansLicense}

// Title 是列表里这一项的写法：模块和版本；Go 标准库写成「Go 标准库与运行时 1.27.4」。
func (l License) Title() string {
	if l.Module == "Go" {
		return locales.AboutLicenseGoStdlib(strings.TrimPrefix(l.Version, "go"))
	}
	return l.Module + " " + l.Version
}
