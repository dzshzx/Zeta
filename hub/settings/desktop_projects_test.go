package settings

import "testing"

func TestGroupSessionsByProject(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.GroupSessionsByProject() {
		t.Fatal("未设置时应按项目分组")
	}
	for _, on := range []bool{false, true} {
		if err := s.SetGroupSessionsByProject(on); err != nil {
			t.Fatal(err)
		}
		s, err = Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if s.GroupSessionsByProject() != on {
			t.Fatal("重开后侧栏视图偏好丢失")
		}
	}
}
