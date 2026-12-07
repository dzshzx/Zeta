//go:build windows

package atomicfile

// Windows 目录句柄不支持 FlushFileBuffers，直接跳过父目录同步。
func syncDir(string) error { return nil }
