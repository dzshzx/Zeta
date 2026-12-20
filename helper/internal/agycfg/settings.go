package agycfg

import "github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"

// SettingsLockPath 转发至 helper/harnesscfg/agyparse.SettingsLockPath。
func SettingsLockPath(home string) string { return agyparse.SettingsLockPath(home) }

// Dir 转发至 helper/harnesscfg/agyparse.Dir。
func Dir(home string) string { return agyparse.Dir(home) }

// SettingsPath 转发至 helper/harnesscfg/agyparse.SettingsPath。
func SettingsPath(home string) string { return agyparse.SettingsPath(home) }

// EditSettings 转发至 helper/harnesscfg/agyparse.EditSettings。
func EditSettings(home string, edit func(raw []byte, exists bool) ([]byte, error)) error {
	return agyparse.EditSettings(home, edit)
}

// EnsureReadOnlySettings 转发至 helper/harnesscfg/agyparse.EnsureReadOnlySettings。
func EnsureReadOnlySettings(home, cliDirName string) error {
	return agyparse.EnsureReadOnlySettings(home, cliDirName)
}
