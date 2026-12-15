package settings

const keyGroupSessionsByProject = "desktopGroupSessionsByProject"

// GroupSessionsByProject 是桌面版会话列表的显示偏好，不改变核心的会话顺序。
func (s *Settings) GroupSessionsByProject() bool {
	return s.store.BoolOr(keyGroupSessionsByProject, true)
}

func (s *Settings) SetGroupSessionsByProject(on bool) error {
	return s.store.SetBool(keyGroupSessionsByProject, on)
}
