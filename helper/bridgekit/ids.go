package bridgekit

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"sync"
	"sync/atomic"
)

// IDSource 生成桥接进程发给核心的编号（请求号、手机工具请求号、消息编号、合成的工具调用编号），
// 形如「前缀 + 本实例随机段 + "-" + 序号」。
//
// 核心和各端把这些编号当作整个运行期间唯一的标识（见 docs/core.md「编号唯一」）：
// 桥接进程重启、/clear 之后都不能再发出用过的号，所以随机段每个实例只生成一次，序号从不清零；
// 同一实例重放的请求沿用原号。零值可用，可以并发调用。
type IDSource struct {
	once sync.Once
	tag  string
	seq  atomic.Int64
}

// Next 返回以 prefix 开头的下一个编号。
func (s *IDSource) Next(prefix string) string {
	s.once.Do(func() {
		var b [4]byte
		_, _ = rand.Read(b[:])
		s.tag = hex.EncodeToString(b[:])
	})
	return prefix + s.tag + "-" + strconv.FormatInt(s.seq.Add(1), 10)
}
