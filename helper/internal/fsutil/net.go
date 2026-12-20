package fsutil

import (
	"net"
	"strings"
)

// IsLoopbackHost 判断主机名或 IP 是否为本机回环地址；兼容大小写 localhost 及带/不带方括号的 IPv6（如 ::1、[ ::1 ]）。
func IsLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") && strings.Contains(host, ":") {
		host = host[1 : len(host)-1]
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// IsLoopbackAddr 校验 host:port 地址是否为本机回环地址。
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	return IsLoopbackHost(host)
}
