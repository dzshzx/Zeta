package harnesscfg

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
)

// resolve 词法归一化成绝对路径（.、..、重复的 /），不碰文件系统；相对路径接在 base 上。
func resolve(base, path string) string { return agyparse.Resolve(base, path) }

func parentDir(path string) string { return agyparse.ParentDir(path) }

func baseName(path string) string { return agyparse.BaseName(path) }

func isMemoryFileName(name string) bool {
	return strings.HasSuffix(name, ".md") && len(name) > 3 && !strings.Contains(name, "/") &&
		!strings.HasPrefix(name, ".") && !hasControl(name)
}
