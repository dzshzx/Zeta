// Package agystore 读写 Antigravity CLI（agy）保存在 ~/.gemini/antigravity-cli 下的会话记录、摘要、批注与子代理日志，
// 并按 /proc/<pid>/fd 里的 presence/<id>.lock 识别正在运行的 agy 进程。
package agystore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

var pbtxtMu sync.Mutex

// Annotation 是 ~/.gemini/antigravity-cli/annotations/<id>.pbtxt 里 Zeta 用到的用户批注字段。
type Annotation struct {
	Title    string
	Archived bool
	Pinned   bool
}

type pbtxtField struct {
	name string
	raw  string
	val  string
}

type pbtxtValKind int

const (
	pbtxtValScalar pbtxtValKind = iota
	pbtxtValString
	pbtxtValMessage
	pbtxtValList
)

type pbtxtScanner struct {
	src string
	pos int
}

// AnnotationPath 是会话 id 的 pbtxt 批注文件路径。
func AnnotationPath(agyDir, id string) string {
	return filepath.Join(agyDir, "annotations", id+".pbtxt")
}

// ReadAnnotation 解析 annotations/<id>.pbtxt 里的 title、archived、pinned；文件不在、读不了或格式损坏时返回零值且不改写磁盘。
func ReadAnnotation(agyDir, id string) Annotation {
	data, err := os.ReadFile(AnnotationPath(agyDir, id))
	if err != nil {
		return Annotation{}
	}
	fields, ok := parseAnnotationFields(string(data))
	if !ok {
		return Annotation{}
	}
	var a Annotation
	for _, f := range fields {
		switch f.name {
		case "title":
			a.Title = f.val
		case "archived":
			a.Archived, _ = parsePbtxtBool(f.val)
		case "pinned":
			a.Pinned, _ = parsePbtxtBool(f.val)
		}
	}
	return a
}

func parseAnnotationFields(src string) ([]pbtxtField, bool) {
	if !utf8.ValidString(src) || strings.ContainsRune(src, 0) {
		return nil, false
	}
	sc := pbtxtScanner{src: src}
	var fields []pbtxtField
	for {
		if !sc.skipSpaceAndComments() {
			return nil, false
		}
		if sc.pos >= len(src) {
			break
		}
		fieldStart := sc.pos
		name, ok := sc.scanIdent()
		if !ok || !sc.skipSpaceAndComments() || sc.pos >= len(src) {
			return nil, false
		}
		var kind pbtxtValKind
		var val string
		switch src[sc.pos] {
		case '{', '<':
			if !sc.skipBalancedBlock() {
				return nil, false
			}
			kind = pbtxtValMessage
		case ':':
			sc.pos++
			if !sc.skipSpaceAndComments() {
				return nil, false
			}
			kind, val, ok = sc.scanValue(true)
			if !ok {
				return nil, false
			}
		default:
			return nil, false
		}
		fieldEnd := sc.pos
		if sc.pos < len(src) {
			b := src[sc.pos]
			if b == ';' || b == ',' {
				sc.pos++
			} else if !isPbtxtWS(b) && b != '#' {
				return nil, false
			}
		}
		if !validAnnotationField(name, kind, val) {
			return nil, false
		}
		fields = append(fields, pbtxtField{
			name: name,
			raw:  strings.TrimSpace(src[fieldStart:fieldEnd]),
			val:  val,
		})
	}
	return fields, true
}

func (s *pbtxtScanner) skipSpaceAndComments() bool {
	for s.pos < len(s.src) {
		b := s.src[s.pos]
		if isPbtxtWS(b) {
			s.pos++
			continue
		}
		if b == '#' {
			s.pos++
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				if isBadControlByte(s.src[s.pos]) {
					return false
				}
				s.pos++
			}
			continue
		}
		if isBadControlByte(b) {
			return false
		}
		break
	}
	return true
}

func (s *pbtxtScanner) scanIdent() (string, bool) {
	if s.pos >= len(s.src) || !isIdentStart(s.src[s.pos]) {
		return "", false
	}
	start := s.pos
	s.pos++
	for s.pos < len(s.src) && isIdentPart(s.src[s.pos]) {
		s.pos++
	}
	return s.src[start:s.pos], true
}

func (s *pbtxtScanner) scanValue(allowList bool) (pbtxtValKind, string, bool) {
	if s.pos >= len(s.src) {
		return pbtxtValScalar, "", false
	}
	switch s.src[s.pos] {
	case '"', '\'':
		val, ok := s.scanQuotedStringValue()
		return pbtxtValString, val, ok
	case '{', '<':
		return pbtxtValMessage, "", s.skipBalancedBlock()
	case '[':
		if !allowList {
			return pbtxtValList, "", false
		}
		return pbtxtValList, "", s.scanListValue()
	default:
		val, ok := s.scanScalarToken()
		return pbtxtValScalar, val, ok
	}
}

func (s *pbtxtScanner) scanQuotedStringValue() (string, bool) {
	var out strings.Builder
	for {
		start := s.pos
		if !s.skipQuotedLiteral() {
			return "", false
		}
		part, ok := parsePbtxtString(s.src[start:s.pos])
		if !ok {
			return "", false
		}
		out.WriteString(part)
		saved := s.pos
		if !s.skipSpaceAndComments() {
			return "", false
		}
		if s.pos < len(s.src) && (s.src[s.pos] == '"' || s.src[s.pos] == '\'') {
			continue
		}
		s.pos = saved
		break
	}
	return out.String(), true
}

func (s *pbtxtScanner) skipQuotedLiteral() bool {
	if s.pos >= len(s.src) {
		return false
	}
	quote := s.src[s.pos]
	if quote != '"' && quote != '\'' {
		return false
	}
	s.pos++
	for s.pos < len(s.src) {
		b := s.src[s.pos]
		if b == '\n' || b == '\r' {
			return false
		}
		if b == '\\' {
			if s.pos+1 >= len(s.src) {
				return false
			}
			next := s.src[s.pos+1]
			if next == '\n' || next == '\r' {
				return false
			}
			s.pos += 2
			continue
		}
		s.pos++
		if b == quote {
			return true
		}
	}
	return false
}

func (s *pbtxtScanner) skipBalancedBlock() bool {
	if s.pos >= len(s.src) {
		return false
	}
	var stack []byte
	push := func(open byte) bool {
		switch open {
		case '{':
			stack = append(stack, '}')
		case '<':
			stack = append(stack, '>')
		case '[':
			stack = append(stack, ']')
		default:
			return false
		}
		return true
	}
	if s.src[s.pos] == '[' || !push(s.src[s.pos]) {
		return false
	}
	s.pos++
	for s.pos < len(s.src) && len(stack) > 0 {
		b := s.src[s.pos]
		if b == '"' || b == '\'' {
			if !s.skipQuotedLiteral() {
				return false
			}
			continue
		}
		if b == '#' {
			s.pos++
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				if isBadControlByte(s.src[s.pos]) {
					return false
				}
				s.pos++
			}
			continue
		}
		if isBadControlByte(b) {
			return false
		}
		switch b {
		case '{', '<', '[':
			push(b)
		case '}', '>', ']':
			if stack[len(stack)-1] != b {
				return false
			}
			stack = stack[:len(stack)-1]
		}
		s.pos++
	}
	return len(stack) == 0
}

func (s *pbtxtScanner) scanListValue() bool {
	if s.pos >= len(s.src) || s.src[s.pos] != '[' {
		return false
	}
	s.pos++
	if !s.skipSpaceAndComments() {
		return false
	}
	if s.pos < len(s.src) && s.src[s.pos] == ']' {
		s.pos++
		return true
	}
	for {
		if _, _, ok := s.scanValue(false); !ok {
			return false
		}
		if !s.skipSpaceAndComments() {
			return false
		}
		if s.pos >= len(s.src) {
			return false
		}
		switch s.src[s.pos] {
		case ']':
			s.pos++
			return true
		case ',':
			s.pos++
			if !s.skipSpaceAndComments() {
				return false
			}
		default:
			return false
		}
	}
}

func (s *pbtxtScanner) scanScalarToken() (string, bool) {
	if isIdentStart(s.src[s.pos]) {
		return s.scanIdent()
	}
	return s.scanNumber()
}

func (s *pbtxtScanner) scanNumber() (string, bool) {
	start := s.pos
	if s.src[s.pos] == '+' || s.src[s.pos] == '-' {
		s.pos++
	}
	if s.pos >= len(s.src) {
		return "", false
	}
	if s.src[s.pos] == '0' && s.pos+1 < len(s.src) && (s.src[s.pos+1] == 'x' || s.src[s.pos+1] == 'X') {
		s.pos += 2
		hexStart := s.pos
		for s.pos < len(s.src) && isHexDigit(s.src[s.pos]) {
			s.pos++
		}
		if s.pos == hexStart {
			return "", false
		}
		return s.src[start:s.pos], true
	}
	intStart := s.pos
	for s.pos < len(s.src) && isDigit(s.src[s.pos]) {
		s.pos++
	}
	hasInt := s.pos > intStart
	hasFrac := false
	if s.pos < len(s.src) && s.src[s.pos] == '.' {
		s.pos++
		fracStart := s.pos
		for s.pos < len(s.src) && isDigit(s.src[s.pos]) {
			s.pos++
		}
		hasFrac = s.pos > fracStart
	}
	if !hasInt && !hasFrac {
		return "", false
	}
	if s.pos < len(s.src) && (s.src[s.pos] == 'e' || s.src[s.pos] == 'E') {
		s.pos++
		if s.pos < len(s.src) && (s.src[s.pos] == '+' || s.src[s.pos] == '-') {
			s.pos++
		}
		expStart := s.pos
		for s.pos < len(s.src) && isDigit(s.src[s.pos]) {
			s.pos++
		}
		if s.pos == expStart {
			return "", false
		}
	}
	return s.src[start:s.pos], true
}

func validAnnotationField(name string, kind pbtxtValKind, val string) bool {
	switch name {
	case "title":
		return kind == pbtxtValString
	case "archived", "pinned":
		if kind != pbtxtValScalar {
			return false
		}
		_, ok := parsePbtxtBool(val)
		return ok
	default:
		return true
	}
}

func parsePbtxtBool(s string) (bool, bool) {
	switch s {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func isPbtxtWS(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isBadControlByte(b byte) bool {
	return (b < 0x20 && b != '\t' && b != '\n' && b != '\r') || b == 0x7f
}

func isIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || isDigit(b)
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexDigit(b byte) bool {
	return isDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// SetAnnotationTitle 在 annotations/<id>.pbtxt 里写入或替换 title，保留原文件里的其余合法字段；原文件格式损坏时整份原子替换。
func SetAnnotationTitle(agyDir, id, title string) error {
	return writePbtxtField(agyDir, id, "title", quotePbtxt(title))
}

// SetAnnotationArchived 在 annotations/<id>.pbtxt 里写入或移除 archived: true。
func SetAnnotationArchived(agyDir, id string, archived bool) error {
	val := ""
	if archived {
		val = "true"
	}
	return writePbtxtField(agyDir, id, "archived", val)
}

// SetAnnotationPinned 在 annotations/<id>.pbtxt 里写入或移除 pinned: true。
func SetAnnotationPinned(agyDir, id string, pinned bool) error {
	val := ""
	if pinned {
		val = "true"
	}
	return writePbtxtField(agyDir, id, "pinned", val)
}

func writePbtxtField(agyDir, id, key, valueLiteral string) error {
	pbtxtMu.Lock()
	defer pbtxtMu.Unlock()
	dir := filepath.Join(agyDir, "annotations")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, id+".pbtxt")
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var fields []pbtxtField
	if err == nil {
		if parsed, ok := parseAnnotationFields(string(existing)); ok {
			fields = parsed
		}
	}
	updated := replacePbtxtField(fields, key, valueLiteral)
	return atomicfile.Write(path, []byte(updated), 0o644)
}

func replacePbtxtField(fields []pbtxtField, key, valueLiteral string) string {
	kept := make([]string, 0, len(fields)+1)
	replaced := false
	for _, f := range fields {
		if f.name == key {
			if !replaced && valueLiteral != "" {
				kept = append(kept, key+": "+valueLiteral)
				replaced = true
			}
			continue
		}
		kept = append(kept, f.raw)
	}
	if !replaced && valueLiteral != "" {
		kept = append([]string{key + ": " + valueLiteral}, kept...)
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, "\n") + "\n"
}

func quotePbtxt(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func parsePbtxtString(s string) (string, bool) {
	if len(s) < 2 || (s[0] != '"' && s[0] != '\'') || s[len(s)-1] != s[0] {
		return "", false
	}
	body := s[1 : len(s)-1]
	var out bytes.Buffer
	for i := 0; i < len(body); {
		if body[i] != '\\' || i+1 >= len(body) {
			out.WriteByte(body[i])
			i++
			continue
		}
		next, step := decodePbtxtEscape(body[i+1:])
		out.Write(next)
		i += 1 + step
	}
	res := out.String()
	if !utf8.ValidString(res) {
		res = strings.ToValidUTF8(res, "\uFFFD")
	}
	return res, true
}

var simplePbtxtEscapes = map[byte]byte{
	'n': '\n', 'r': '\r', 't': '\t', '\\': '\\', '"': '"', '\'': '\'',
}

func decodePbtxtEscape(rest string) ([]byte, int) {
	c := rest[0]
	if c >= '0' && c <= '7' {
		return decodePbtxtOctal(rest)
	}
	if b, ok := simplePbtxtEscapes[c]; ok {
		return []byte{b}, 1
	}
	if c == 'x' || c == 'u' {
		return decodePbtxtHex(rest)
	}
	return []byte{c}, 1
}

func decodePbtxtOctal(rest string) ([]byte, int) {
	end := min(3, len(rest))
	j := 1
	for j < end && rest[j] >= '0' && rest[j] <= '7' {
		j++
	}
	v, _ := strconv.ParseUint(rest[:j], 8, 8)
	return []byte{byte(v)}, j
}

func decodePbtxtHex(rest string) ([]byte, int) {
	if rest[0] == 'x' && len(rest) >= 3 {
		if v, err := strconv.ParseUint(rest[1:3], 16, 8); err == nil {
			return []byte{byte(v)}, 3
		}
	}
	if rest[0] == 'u' && len(rest) >= 5 {
		if v, err := strconv.ParseUint(rest[1:5], 16, 32); err == nil {
			return utf8.AppendRune(nil, rune(v)), 5
		}
	}
	return []byte{rest[0]}, 1
}
