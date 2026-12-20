package agycfg

import "github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"

// MCPConfigFile 是 helper/harnesscfg/agyparse.MCPConfigFile 的类型别名。
type MCPConfigFile = agyparse.MCPConfigFile

// ConfigDir 转发至 helper/harnesscfg/agyparse.ConfigDir。
func ConfigDir(home string) string { return agyparse.ConfigDir(home) }

// MCPConfigPath 转发至 helper/harnesscfg/agyparse.MCPConfigPath。
func MCPConfigPath(home string) string { return agyparse.MCPConfigPath(home) }

// DisabledPlugins 转发至 helper/harnesscfg/agyparse.DisabledPlugins。
func DisabledPlugins(home string) map[string]bool { return agyparse.DisabledPlugins(home) }

// MCPConfigFiles 转发至 helper/harnesscfg/agyparse.MCPConfigFiles。
func MCPConfigFiles(home, cwd string) []MCPConfigFile { return agyparse.MCPConfigFiles(home, cwd) }

// MCPServerNames 转发至 helper/harnesscfg/agyparse.MCPServerNames。
func MCPServerNames(home, cwd string) []string { return agyparse.MCPServerNames(home, cwd) }
