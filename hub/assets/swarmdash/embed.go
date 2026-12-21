package swarmdash

import _ "embed"

// HTML 是 Windows 与 Android 共用的轻量响应式 Swarm 仪表盘单文件页面（Apache-2.0，零外部依赖）。
//
//go:embed index.html
var HTML []byte
