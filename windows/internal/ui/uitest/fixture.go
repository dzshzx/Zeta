package uitest

import (
	"slices"
	"sync"

	"github.com/egoist/mygo"
)

// System 是测试用的碰系统的几样（chatpage.System）：选文件、保存对话框照 PickFiles、Save 答（没设时是取消了），
// 打开、在文件夹中显示只记下来（Got 取）。
type System struct {
	mu               sync.Mutex
	PickFiles        func(title string, images, folder bool) []string
	Save             func(title, name string, filters []mygo.FileFilter, data []byte) (string, error)
	PickSave         func(title, name string, filters []mygo.FileFilter) (string, error)
	opened, revealed []string
}

func (s *System) Pick(title string, images, folder bool) []string {
	if s.PickFiles == nil {
		return nil
	}
	return s.PickFiles(title, images, folder)
}

func (s *System) SavePath(title, name string, filters []mygo.FileFilter) (string, error) {
	if s.PickSave != nil {
		return s.PickSave(title, name, filters)
	}
	return "", nil
}

func (s *System) SaveFile(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
	if s.Save == nil {
		return "", nil
	}
	return s.Save(title, name, filters, data)
}

func (s *System) OpenPath(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened = append(s.opened, path)
	return nil
}

func (s *System) Reveal(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revealed = append(s.revealed, path)
}

// Got 是打开过的和在文件夹中显示过的路径。
func (s *System) Got() (opened, revealed []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.opened), slices.Clone(s.revealed)
}

// ReportedModels 是假核心在 conv.prepare 后推来的模型清单（Claude Code 2.1.329 报的样子，同 chat 包测试里的）。
const ReportedModels = `[{"value":"default","displayName":"Default (recommended)","resolvedModel":"claude-opus-5-5"},` +
	`{"value":"opus","displayName":"Opus 5.5","resolvedModel":"claude-opus-5-5"},` +
	`{"value":"sonnet","displayName":"Sonnet 5.5","resolvedModel":"claude-sonnet-5-5"},` +
	`{"value":"claude-opus-4-6","displayName":"Opus 4.6","resolvedModel":"claude-opus-4-6"},` +
	`{"value":"claude-sonnet-4-6","displayName":"Sonnet 4.6","resolvedModel":"claude-sonnet-4-6"}]`
