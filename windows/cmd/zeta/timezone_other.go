//go:build !windows

package main

// systemTimeZone 在 Windows 以外（Linux 上编、跑检查时）不用问：hostlink.LocalTimeZone 自己读得到 IANA 名字。
func systemTimeZone() string { return "" }
