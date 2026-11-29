//go:build no_mathtex

package mobile

import "errors"

// MathFont 保持导出类型与完整构建一致；no_mathtex 构建（Android 使用原生公式渲染）不引入 hub/mathtex 与 wazero。
type MathFont struct {
	ID   string `json:"id"`
	Data []byte `json:"data"`
}

var errMathtexDisabled = errors.New("mathtex disabled in this build")

func init() {
	reading("math.source", func(_ *Core, _ struct {
		Text string `json:"text"`
	}) (any, error) {
		return nil, errMathtexDisabled
	})
	blocking("math", func(_ *Core, _ struct {
		Tex     string `json:"tex"`
		Display bool   `json:"display"`
	}) (any, error) {
		return nil, errMathtexDisabled
	})
	blocking("math.fonts", func(*Core, struct{}) (any, error) {
		return nil, errMathtexDisabled
	})
}
