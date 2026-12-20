package usage

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
)

// CompactNoticeMeta 根据已解析的触发方式与压缩前 token 数生成压缩提示消息。
func CompactNoticeMeta(trigger string, preTokens *int64) locales.Msg {
	auto := trigger == "auto"
	switch {
	case preTokens != nil && auto:
		return locales.M("noticeAutoCompactedFrom", "tokens", FormatTokens(*preTokens))
	case preTokens != nil:
		return locales.M("noticeCompactedFrom", "tokens", FormatTokens(*preTokens))
	case auto:
		return locales.M("noticeAutoCompacted")
	}
	return locales.M("noticeCompacted")
}

// CompactNoticeAndMeta 一次反序列化 compact_boundary 行（兼容 bridgeproto v2 与历史记录格式），同时返回提示消息与压缩元信息。
func CompactNoticeAndMeta(line []byte) (locales.Msg, CompactMetadata) {
	if _, body, err := bridgeproto.DecodeLenientNoPayload(line); err == nil {
		if cb, ok := body.(bridgeproto.CompactBoundaryBody); ok {
			meta := CompactMetadata{Trigger: cb.Trigger}
			if cb.PreTokens > 0 {
				meta.PreTokens = ptr(cb.PreTokens)
			}
			if cb.PostTokens > 0 {
				meta.PostTokens = ptr(cb.PostTokens)
			}
			return CompactNoticeMeta(meta.Trigger, meta.PreTokens), meta
		}
	}
	var e event
	decode(line, &e)
	var meta CompactMetadata
	if e.CompactMetadata != nil {
		meta = *e.CompactMetadata
	}
	return CompactNoticeMeta(meta.Trigger, meta.PreTokens), meta
}

// CompactNotice 是 compact_boundary 事件（一整行）在聊天里显示的提示。只写压缩前的大小：它是实测数；
// post_tokens 不含系统提示和工具，写成「→ 7.6K」会让人以为上下文只剩这么多。压缩后的占用看用量弹窗。
func CompactNotice(line []byte) locales.Msg {
	msg, _ := CompactNoticeAndMeta(line)
	return msg
}

// FormatTokens：1234 → 1.2K，26618 → 26.6K，123456 → 123K，1234567 → 1.23M。十万以内留一位小数，压缩前后差几百也看得出来。
func FormatTokens(value int64) string {
	v := max(value, 0)
	switch {
	case v >= 999_500:
		return trimZeros(fixed(float64(v)/1_000_000, 2)) + "M"
	case v >= 99_950:
		return trimZeros(fixed(float64(v)/1_000, 0)) + "K"
	case v >= 1_000:
		return trimZeros(fixed(float64(v)/1_000, 1)) + "K"
	}
	return strconv.FormatInt(v, 10)
}

func trimZeros(text string) string {
	if !strings.Contains(text, ".") {
		return text
	}
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}

// FormatCost 是美元数：不到 1 美元留四位小数，否则两位。
func FormatCost(usd float64) string {
	switch {
	case usd <= 0:
		return "$0"
	case usd < 1:
		return "$" + fixed(usd, 4)
	}
	return "$" + fixed(usd, 2)
}

// FormatCacheHitRate 返回格式化后的缓存命中率（保留一位小数，半进位，如 "97.3%"）；无缓存读时返回空串。
func FormatCacheHitRate(t Tokens) string {
	rate, ok := t.CacheHitRate()
	if !ok {
		return ""
	}
	return fixed(rate, 1) + "%"
}

// FormatSpeed 按 DSH 显示口径格式化输出速度：>= 10 取整，< 10 最多留一位小数（整值去 .0），单位固定 tok/s；非正数返回空串。
func FormatSpeed(tps float64) string {
	if tps <= 0 || math.IsNaN(tps) || math.IsInf(tps, 0) {
		return ""
	}
	if tps >= 10 {
		return fixed(tps, 0) + " tok/s"
	}
	return trimZeros(fixed(tps, 1)) + " tok/s"
}

// FormatTTFT 按界面语言格式化首字延迟：100ms 内写毫秒（避免极快响应四舍五入成 0 秒），60 秒内按秒留至多一位小数（整值去 .0），满 1 分钟起按分秒展示。
func FormatTTFT(lang string, ms int64) string {
	if ms < 0 {
		return ""
	}
	if ms < 100 {
		return strconv.FormatInt(ms, 10) + " ms"
	}
	if ms < 59_950 {
		return locales.M("elapsedSeconds", "s", trimZeros(fixed(float64(ms)/1000, 1))).In(lang)
	}
	totalSec := int64(math.Round(float64(ms) / 1000))
	h, m, s := totalSec/3600, totalSec%3600/60, totalSec%60
	if h > 0 {
		return locales.M("elapsedHours", "h", strconv.FormatInt(h, 10), "m", fmt.Sprintf("%02d", m)).In(lang)
	}
	return locales.M("elapsedMinutes", "m", strconv.FormatInt(m, 10), "s", fmt.Sprintf("%02d", s)).In(lang)
}

// fixed 把不小于 0 的 x 写成 places 位小数，进位和 Kotlin（Java）的 String.format 一样：取能还原 x 的最短十进制写法，
// 再在那一位四舍五入（1.25 → 1.3）。strconv 按二进制的精确值、逢五取偶，个别数会差一位。
func fixed(x float64, places int) string {
	whole, frac, _ := strings.Cut(strconv.FormatFloat(x, 'f', -1, 64), ".")
	if len(frac) <= places {
		frac += strings.Repeat("0", places-len(frac))
		return join(whole, frac)
	}
	up := frac[places] >= '5'
	digits := []byte(whole + frac[:places])
	for i := len(digits) - 1; up && i >= 0; i-- {
		if digits[i] == '9' {
			digits[i] = '0'
			continue
		}
		digits[i]++
		up = false
	}
	s := string(digits)
	if up {
		s = "1" + s
	}
	return join(s[:len(s)-places], s[len(s)-places:])
}

func join(whole, frac string) string {
	if frac == "" {
		return whole
	}
	return whole + "." + frac
}
