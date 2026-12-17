//go:build !windows

package wintoast

import "errors"

type unsupportedBackend struct{}

func (unsupportedBackend) Init(Identity, func(string, string)) error { return errors.ErrUnsupported }
func (unsupportedBackend) Show(string, string, string) error         { return errors.ErrUnsupported }
func (unsupportedBackend) Remove(string, string) error               { return errors.ErrUnsupported }
func (unsupportedBackend) Close() error                              { return nil }

// NewNativeBackend 在非 Windows 平台返回不支持桩，由 Manager 自动回退。
func NewNativeBackend() Backend {
	return unsupportedBackend{}
}

// SetProcessAUMID 在非 Windows 平台为空操作。
func SetProcessAUMID(string) error {
	return nil
}
