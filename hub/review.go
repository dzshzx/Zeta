package hub

import (
	"context"
	"errors"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Review 在后台经这台设备的文件连接读取工作区 Git 变更。
func (f FileClient) Review(ctx context.Context, q coreapi.ReviewQuery) (coreapi.ReviewResult, error) {
	if !f.ok || f.core == nil {
		return coreapi.ReviewResult{}, errors.New(locales.HubDeletedDevice())
	}
	return f.core.Review(ctx, q)
}
