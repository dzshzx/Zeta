package sessionproto

// SyncHint 描述客户端缓存持有的会话消息列表游标，供 conv.open 进行条件校验或增量续传。
type SyncHint struct {
	Epoch      string `json:"epoch"`
	Count      int    `json:"count"`
	Digest     string `json:"digest"`
	PrevDigest string `json:"prev_digest,omitempty"`
	Earlier    int    `json:"earlier"`
}
