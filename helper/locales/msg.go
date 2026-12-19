package locales

import (
	"errors"
	"maps"
	"strings"
)

// 核心的文字表：核心按客户端的语言出的字（应答里的出错、导出），和客户端按核心给的种类码出的字（条目里的提示、状态等），
// 做法见 docs/i18n.md。核心里只用 Msg 和 Error（按某个客户端的语言 In(lang) 出字），不用生成的不带语言的取字函数：
// 那些按「程序当前的语言」出字，核心不是界面程序，没有这个语言。

// Msg 是一句按语言出字的话：文字表里的键和参数。推给客户端时 Key 是种类码（code），Args 是参数（args）。
//
// 参数可以是另一句话（Msg，编成 JSON 是 {"code","args"} 对象，客户端解回来是带 code 的 map）或几句话（[]Msg，按这种语言的
// 顿号连起来，只用在核心自己出字的地方），出字时按同一种语言先说出来。推给客户端的几项并列用 List，不用 []Msg：
// 中枢与桌面版解回 JSON 的数组不展开。
type Msg struct {
	Key  string         `json:"code"`
	Args map[string]any `json:"args,omitempty"`
}

// M 是键 key 的一句话，args 是成对的参数名和值。
func M(key string, args ...any) Msg {
	m := Msg{Key: key}
	for i := 0; i+1 < len(args); i += 2 {
		if m.Args == nil {
			m.Args = map[string]any{}
		}
		m.Args[args[i].(string)] = args[i+1]
	}
	return m
}

// In 是这句话在语言 lang 里怎么说（"" 是源语言简体中文；没有译文时也是源语言）。文字表里没有这个键时是键名本身。
func (m Msg) In(lang string) string { return Catalog.Format(lang, m.Key, m.argsIn(lang)) }

// InOr 是核心推来的一句话在语言 lang 里怎么说，text 是核心附带的源语言原文。没有种类码，或这句话、嵌在参数里的话有
// 文字表里没有的种类码（出字的中枢、客户端比核心旧，核心带来了新加的码）时整句是 text，不显示种类码。
func (m Msg) InOr(lang, text string) string {
	if m.Key == "" || !m.known() {
		return text
	}
	return m.In(lang)
}

func (m Msg) known() bool {
	if _, _, ok := Catalog.Message("", m.Key); !ok {
		return false
	}
	for _, v := range m.Args {
		switch v := v.(type) {
		case Msg:
			if !v.known() {
				return false
			}
		case []Msg:
			for _, n := range v {
				if !n.known() {
					return false
				}
			}
		case map[string]any:
			if n, ok := decoded(v); ok && !n.known() {
				return false
			}
		}
	}
	return true
}

func decoded(v map[string]any) (Msg, bool) {
	code, ok := v["code"].(string)
	if !ok {
		return Msg{}, false
	}
	args, _ := v["args"].(map[string]any)
	return Msg{Key: code, Args: args}, true
}

func (m Msg) argsIn(lang string) map[string]any {
	var out map[string]any
	for k, v := range m.Args {
		var said string
		switch v := v.(type) {
		case Msg:
			said = v.In(lang)
		case []Msg:
			said = joinIn(lang, v)
		case map[string]any:
			n, ok := decoded(v)
			if !ok {
				continue
			}
			said = n.In(lang)
		default:
			continue
		}
		if out == nil {
			out = maps.Clone(m.Args)
		}
		out[k] = said
	}
	if out == nil {
		return m.Args
	}
	return out
}

func joinIn(lang string, msgs []Msg) string {
	parts := make([]string, len(msgs))
	for i, m := range msgs {
		parts[i] = m.In(lang)
	}
	return strings.Join(parts, M("listSeparator").In(lang))
}

// List 把几项连成一个参数，推给客户端的话里几项并列时用它：listJoin 两两嵌套，客户端按界面语言的顿号出字。
// 项是一句话（Msg）或原样的文字；没有项时是空串。
func List(items ...any) any {
	if len(items) == 0 {
		return ""
	}
	joined := items[0]
	for _, it := range items[1:] {
		joined = M("listJoin", "head", joined, "tail", it)
	}
	return joined
}

// String 是这句话的源语言，写日志。
func (m Msg) String() string { return m.In("") }

// Clone 返回 m 的深拷贝（m 为 nil 时返回 nil），按 Args 约定递归复制嵌套的 Msg、[]Msg 与 map[string]any。
func (m *Msg) Clone() *Msg {
	if m == nil {
		return nil
	}
	cp := m.cloneValue()
	return &cp
}

func (m Msg) cloneValue() Msg {
	if len(m.Args) == 0 {
		m.Args = nil
		return m
	}
	args := make(map[string]any, len(m.Args))
	for k, v := range m.Args {
		args[k] = cloneArg(v)
	}
	m.Args = args
	return m
}

func cloneArg(v any) any {
	switch x := v.(type) {
	case Msg:
		return x.cloneValue()
	case *Msg:
		return x.Clone()
	case []Msg:
		out := make([]Msg, len(x))
		for i, it := range x {
			out[i] = it.cloneValue()
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = cloneArg(val)
		}
		return out
	default:
		return v
	}
}

// Equal 报告两份消息种类码与参数是否等价（无反射快路径，兼容 JSON 解回的 float64 与嵌套对象）。
func (m *Msg) Equal(other *Msg) bool {
	if m == other {
		return true
	}
	if m == nil || other == nil {
		return false
	}
	return m.equalValue(*other)
}

func (m Msg) equalValue(other Msg) bool {
	if m.Key != other.Key || len(m.Args) != len(other.Args) {
		return false
	}
	for k, av := range m.Args {
		bv, ok := other.Args[k]
		if !ok || !argEqual(av, bv) {
			return false
		}
	}
	return true
}

func argEqual(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int:
		switch y := b.(type) {
		case int:
			return x == y
		case int64:
			return int64(x) == y
		case float64:
			return float64(x) == y
		}
		return false
	case int64:
		switch y := b.(type) {
		case int64:
			return x == y
		case int:
			return x == int64(y)
		case float64:
			return float64(x) == y
		}
		return false
	case float64:
		switch y := b.(type) {
		case float64:
			return x == y
		case int:
			return x == float64(y)
		case int64:
			return x == float64(y)
		}
		return false
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case Msg:
		switch y := b.(type) {
		case Msg:
			return x.equalValue(y)
		case map[string]any:
			dm, ok := decoded(y)
			return ok && x.equalValue(dm)
		}
		return false
	case *Msg:
		y, ok := b.(*Msg)
		return ok && x.Equal(y)
	case []Msg:
		y, ok := b.([]Msg)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !x[i].equalValue(y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		switch y := b.(type) {
		case map[string]any:
			if len(x) != len(y) {
				return false
			}
			for k, xv := range x {
				yv, ok := y[k]
				if !ok || !argEqual(xv, yv) {
					return false
				}
			}
			return true
		case Msg:
			dm, ok := decoded(x)
			return ok && dm.equalValue(y)
		}
		return false
	default:
		return a == nil && b == nil
	}
}

// Error 是给客户端看的出错：Error() 是源语言，core.Client.Reply 按那条连接的语言出字，并带上种类码和参数。
// 用指针（Err 给的就是）：哨兵错误能用 == 和 errors.Is 比较。
type Error struct{ Msg }

// Err 是键 key 的出错，args 同 M。
func Err(key string, args ...any) *Error { return &Error{M(key, args...)} }

func (e *Error) Error() string { return e.String() }

// Code 是种类码，客户端按它判断是哪种出错，不比对文字。
func (e *Error) Code() string { return e.Key }

// ErrArg 是把 err（不能为 nil）放进另一句话的参数时的值：错误链里有 *Error 时是它那句话（按出字的语言说），否则是 err.Error() 原文。
func ErrArg(err error) any {
	if said, ok := errors.AsType[*Error](err); ok {
		return said.Msg
	}
	return err.Error()
}

// Said 是 err 在语言 lang 里怎么说：错误链里有 *Error 时按它出字，否则是 err.Error()（原文，比如 Claude Code 给的）。
func Said(err error, lang string) string {
	if said, ok := errors.AsType[*Error](err); ok {
		return said.In(lang)
	}
	return err.Error()
}
