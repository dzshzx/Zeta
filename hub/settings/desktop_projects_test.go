package settings

import "testing"

func TestGroupSessionsByProject(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.GroupSessionsByProject() {
		t.Fatal("未设置时应沿用手动排序的对话列表")
	}
	// 先存非默认值，再验证切回对话列表确实覆盖了已保存的项目视图。
	for _, on := range []bool{true, false} {
		if err := s.SetGroupSessionsByProject(on); err != nil {
			t.Fatal(err)
		}
		s, err = Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.GroupSessionsByProject(); got != on {
			t.Fatalf("重开后按项目分组 = %t，期望 %t", got, on)
		}
	}
}
