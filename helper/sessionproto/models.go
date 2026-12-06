package sessionproto

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel struct {
	ID                    string   `json:"id"`
	DisplayName           string   `json:"displayName"`
	SupportsEffort        *bool    `json:"supportsEffort,omitempty"`
	SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
}

// ModelCatalog 是生效中转的名称、默认模型和可用模型列表。没有生效中转时三个字段都为空；中转没设默认模型时 Model 为空，
// 由调用方填上继承的用户级默认值。
type ModelCatalog struct {
	Relay  string       `json:"relay"`
	Model  string       `json:"model"`
	Models []RelayModel `json:"models"`
}
