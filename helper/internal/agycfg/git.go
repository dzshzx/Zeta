package agycfg

import "github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"

// GitInfo 是 helper/harnesscfg/agyparse.GitInfo 的类型别名。
type GitInfo = agyparse.GitInfo

// Resolve 转发至 helper/harnesscfg/agyparse.Resolve。
func Resolve(base, path string) string { return agyparse.Resolve(base, path) }

// ParentDir 转发至 helper/harnesscfg/agyparse.ParentDir。
func ParentDir(path string) string { return agyparse.ParentDir(path) }

// BaseName 转发至 helper/harnesscfg/agyparse.BaseName。
func BaseName(path string) string { return agyparse.BaseName(path) }

// ReadHead 转发至 helper/harnesscfg/agyparse.ReadHead。
func ReadHead(path string, limit int64) (head []byte, size int64, ok bool) {
	return agyparse.ReadHead(path, limit)
}

// ProbeGit 转发至 helper/harnesscfg/agyparse.ProbeGit。
func ProbeGit(cwd string) (real string, g GitInfo) { return agyparse.ProbeGit(cwd) }

// WorkspaceRoot 转发至 helper/harnesscfg/agyparse.WorkspaceRoot。
func WorkspaceRoot(cwd, home string) string { return agyparse.WorkspaceRoot(cwd, home) }
