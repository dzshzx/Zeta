package agystore

import (
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
)

// EffortOrder 是 Antigravity 识别的思考强度档位顺序（从低到高），与 agyparse.EffortOrder 保持一致。
var EffortOrder = agyparse.EffortOrder

// ModelCatalog 等类型统一复用纯解析叶子包 helper/harnesscfg/agyparse，切断与 helper/harnesscfg 的循环依赖。
type (
	BaseModelInput = agyparse.BaseModelInput
	ModelVariant   = agyparse.ModelVariant
	BaseModel      = agyparse.BaseModel
	ModelCatalog   = agyparse.ModelCatalog
)

// BuildModelCatalog 转发至 agyparse.BuildModelCatalog。
func BuildModelCatalog(baseOpts []BaseModelInput, avail []ModelVariant, currentBaseID, currentEffort string) ModelCatalog {
	return agyparse.BuildModelCatalog(baseOpts, avail, currentBaseID, currentEffort)
}

// ModelCatalogCachePath 转发至 agyparse.ModelCatalogCachePath。
func ModelCatalogCachePath(home string) string {
	return agyparse.ModelCatalogCachePath(home)
}

// LoadModelCatalog 转发至 agyparse.LoadModelCatalog。
func LoadModelCatalog(home string, maxAge time.Duration) (ModelCatalog, bool) {
	return agyparse.LoadModelCatalog(home, maxAge)
}

// SaveModelCatalog 转发至 agyparse.SaveModelCatalog。
func SaveModelCatalog(home string, cat ModelCatalog) error {
	return agyparse.SaveModelCatalog(home, cat)
}

// InvalidateModelCatalog 转发至 agyparse.InvalidateModelCatalog。
func InvalidateModelCatalog(home string) {
	agyparse.InvalidateModelCatalog(home)
}
