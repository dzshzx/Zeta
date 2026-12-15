package settings

const keyGroupSessionsByProject = "desktopGroupSessionsByProject"

// 默认沿用跨目录的手动顺序。只有用户主动选择按项目分组时，才在桌面端重排显示。
func (s *Settings) GroupSessionsByProject() bool {
	return s.store.BoolOr(keyGroupSessionsByProject, false)
}

func (s *Settings) SetGroupSessionsByProject(on bool) error {
	return s.store.SetBool(keyGroupSessionsByProject, on)
}
