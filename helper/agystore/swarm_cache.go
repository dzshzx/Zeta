package agystore

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	maxSwarmAnchorBytes  = 64 * 1024
	maxSwarmMembersBytes = 256 * 1024
	maxSwarmPlanBytes    = 64 * 1024
	maxSwarmBoardBytes   = 16 * 1024 * 1024

	swarmAnchorCheckBytes       = 64
	swarmTranscriptTailBytes    = 256 * 1024
	swarmTranscriptMaxTailBytes = 2 * 1024 * 1024
	swarmTranscriptMaxFullBytes = 16 * 1024 * 1024
	swarmTranscriptTailLines    = 1024

	swarmFileCacheMaxEntries       = 512
	swarmBoardCacheMaxEntries      = 256
	swarmTranscriptCacheMaxEntries = 1024
)

type fileStat struct {
	exists  bool
	regular bool
	size    int64
	mtimeNs int64
	ino     uint64
}

func statFromInfo(fi os.FileInfo) fileStat {
	st := fileStat{
		exists:  true,
		regular: fi.Mode().IsRegular(),
		size:    fi.Size(),
		mtimeNs: fi.ModTime().UnixNano(),
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys != nil {
		st.ino = sys.Ino
	}
	return st
}

func statFile(path string) fileStat {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStat{}
	}
	return statFromInfo(fi)
}

type smallFileEntry struct {
	stat fileStat
	data []byte
}

type smallFileResult struct {
	stat    fileStat
	data    []byte
	readErr string
}

// readRegularFileBounded 以字节上限安全打开并读取普通文件，避免读入超大或非常规文件。
func readRegularFileBounded(path string, maxBytes int64) (st fileStat, data []byte, tooLarge bool, readErr string) {
	f, err := os.Open(path)
	if err != nil {
		return fileStat{}, nil, false, err.Error()
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return fileStat{}, nil, false, err.Error()
	}
	st = statFromInfo(fi)
	if !st.regular {
		return st, nil, false, "not a regular file"
	}
	if st.size > maxBytes {
		return st, nil, true, "file too large"
	}
	data, err = io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return st, nil, false, err.Error()
	}
	if int64(len(data)) > maxBytes {
		return st, nil, true, "file too large"
	}
	return st, data, false, ""
}

func readSmallFileCached(cache map[string]*smallFileEntry, path string, maxBytes int64) smallFileResult {
	st := statFile(path)
	if !st.exists {
		delete(cache, path)
		return smallFileResult{stat: st}
	}
	if !st.regular {
		delete(cache, path)
		return smallFileResult{stat: st, readErr: "not a regular file"}
	}
	if st.size > maxBytes {
		delete(cache, path)
		return smallFileResult{stat: st, readErr: "file too large"}
	}
	if hit, ok := cache[path]; ok && hit.stat == st {
		return smallFileResult{stat: st, data: hit.data}
	}
	realStat, data, tooLarge, readErr := readRegularFileBounded(path, maxBytes)
	if readErr != "" {
		if !realStat.exists {
			return smallFileResult{stat: st, readErr: readErr}
		}
		if !realStat.regular || tooLarge {
			delete(cache, path)
		}
		return smallFileResult{stat: realStat, readErr: readErr}
	}
	if len(cache) >= swarmFileCacheMaxEntries {
		clear(cache)
	}
	cache[path] = &smallFileEntry{stat: realStat, data: data}
	return smallFileResult{stat: realStat, data: data}
}

// rawBoardMsg 是 board.jsonl 中单行原始帖子。
type rawBoardMsg struct {
	Seq       int           `json:"seq"`
	Agent     string        `json:"agent"`
	Text      string        `json:"text"`
	Time      string        `json:"time"`
	Kind      string        `json:"kind"`
	RequestID string        `json:"request_id"`
	Channel   string        `json:"channel"`
	Control   *SwarmControl `json:"control"`
}

type boardFileEntry struct {
	stat         fileStat
	readOffset   int64
	headAnchor   []byte
	tailAnchor   []byte
	rem          []byte
	completeMsgs []rawBoardMsg
	msgs         []rawBoardMsg
	epoch        int
}

type boardReadResult struct {
	stat    fileStat
	msgs    []rawBoardMsg
	epoch   int
	readErr string
}

type fileChunk struct {
	stat        fileStat
	readOffset  int64
	headAnchor  []byte
	tailAnchor  []byte
	completeBuf []byte
	remBuf      []byte
}

func readExactAt(f *os.File, length, offset int64) ([]byte, bool) {
	if length <= 0 {
		return nil, true
	}
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil || int64(n) != length {
		return nil, false
	}
	return buf, true
}

func nextTailAnchor(prev, complete []byte) []byte {
	if len(complete) >= swarmAnchorCheckBytes {
		return bytes.Clone(complete[len(complete)-swarmAnchorCheckBytes:])
	}
	keep := make([]byte, 0, len(prev)+len(complete))
	keep = append(keep, prev...)
	keep = append(keep, complete...)
	if len(keep) > swarmAnchorCheckBytes {
		keep = keep[len(keep)-swarmAnchorCheckBytes:]
	}
	return bytes.Clone(keep)
}

func nextHeadAnchor(prev, complete []byte) []byte {
	if len(prev) >= swarmAnchorCheckBytes || len(complete) == 0 {
		return prev
	}
	keep := make([]byte, 0, len(prev)+len(complete))
	keep = append(keep, prev...)
	keep = append(keep, complete...)
	if len(keep) > swarmAnchorCheckBytes {
		keep = keep[:swarmAnchorCheckBytes]
	}
	return bytes.Clone(keep)
}

func anchorsMatch(f *os.File, offset int64, head, tail []byte) bool {
	if len(head) > 0 {
		got, ok := readExactAt(f, int64(len(head)), 0)
		if !ok || !bytes.Equal(got, head) {
			return false
		}
	}
	if len(tail) > 0 {
		if offset < int64(len(tail)) {
			return false
		}
		got, ok := readExactAt(f, int64(len(tail)), offset-int64(len(tail)))
		if !ok || !bytes.Equal(got, tail) {
			return false
		}
	}
	return true
}

func readAnchors(f *os.File, offset int64) (head, tail []byte) {
	if offset <= 0 {
		return nil, nil
	}
	n := min(int64(swarmAnchorCheckBytes), offset)
	if b, ok := readExactAt(f, n, 0); ok {
		head = b
	}
	if b, ok := readExactAt(f, n, offset-n); ok {
		tail = b
	}
	return head, tail
}

func readAppendedTail(path string, hitStat fileStat, hitOffset int64, hitHead, hitTail, hitRem []byte, maxBytes int64) (*fileChunk, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false
	}
	st := statFromInfo(fi)
	if !st.regular || st.ino != hitStat.ino || st.size < hitStat.size || hitOffset > st.size || st.size > maxBytes {
		return nil, false
	}
	if !anchorsMatch(f, hitOffset, hitHead, hitTail) {
		return nil, false
	}
	slice, ok := readExactAt(f, st.size-hitOffset, hitOffset)
	if !ok {
		return nil, false
	}
	if len(hitRem) > 0 && (len(slice) < len(hitRem) || !bytes.Equal(slice[:len(hitRem)], hitRem)) {
		return nil, false
	}
	lastNl := bytes.LastIndexByte(slice, '\n')
	readOffset := hitOffset
	tailAnchor := hitTail
	headAnchor := hitHead
	var completeBuf []byte
	if lastNl >= 0 {
		completeLen := lastNl + 1
		completeBuf = slice[:completeLen]
		readOffset = hitOffset + int64(completeLen)
		tailAnchor = nextTailAnchor(hitTail, completeBuf)
		headAnchor = nextHeadAnchor(hitHead, completeBuf)
	}
	remBuf := bytes.Clone(slice[lastNl+1:])
	return &fileChunk{
		stat:        st,
		readOffset:  readOffset,
		headAnchor:  headAnchor,
		tailAnchor:  tailAnchor,
		completeBuf: completeBuf,
		remBuf:      remBuf,
	}, true
}

func readFullBounded(path string, maxBytes int64) (*fileChunk, bool, string) {
	st, buf, tooLarge, readErr := readRegularFileBounded(path, maxBytes)
	if readErr != "" {
		return nil, tooLarge, readErr
	}
	lastNl := bytes.LastIndexByte(buf, '\n')
	readOffset := int64(0)
	var completeBuf []byte
	if lastNl >= 0 {
		readOffset = int64(lastNl + 1)
		completeBuf = buf[:readOffset]
	}
	tailStart := max(int64(0), readOffset-swarmAnchorCheckBytes)
	headEnd := min(int64(swarmAnchorCheckBytes), readOffset)
	return &fileChunk{
		stat:        st,
		readOffset:  readOffset,
		headAnchor:  bytes.Clone(buf[:headEnd]),
		tailAnchor:  bytes.Clone(buf[tailStart:readOffset]),
		completeBuf: completeBuf,
		remBuf:      bytes.Clone(buf[lastNl+1:]),
	}, false, ""
}

func parseBoardLines(buf []byte) (msgs []rawBoardMsg, nonEmpty int, failed int) {
	for len(buf) > 0 {
		var line []byte
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
			line = buf[:idx]
			buf = buf[idx+1:]
		} else {
			line = buf
			buf = nil
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		nonEmpty++
		if trimmed[0] != '{' {
			failed++
			continue
		}
		var m rawBoardMsg
		if json.Unmarshal(trimmed, &m) != nil {
			failed++
			continue
		}
		msgs = append(msgs, m)
	}
	return msgs, nonEmpty, failed
}

func (r *SwarmReader) readBoardCached(path string) boardReadResult {
	st := statFile(path)
	if !st.exists {
		delete(r.boards, path)
		return boardReadResult{stat: st}
	}
	if !st.regular {
		return boardReadResult{stat: st, readErr: "board.jsonl is not a regular file"}
	}
	if st.size > r.maxBoardBytes {
		return boardReadResult{stat: st, readErr: "board.jsonl too large"}
	}
	hit := r.boards[path]
	if hit != nil && hit.stat == st {
		r.metrics.boardCacheHits++
		return boardReadResult{stat: st, msgs: hit.msgs, epoch: hit.epoch}
	}

	var chunk *fileChunk
	isAppend := false
	if hit != nil && hit.readOffset > 0 && st.size >= hit.stat.size && st.ino == hit.stat.ino {
		if delta, ok := readAppendedTail(path, hit.stat, hit.readOffset, hit.headAnchor, hit.tailAnchor, hit.rem, r.maxBoardBytes); ok {
			chunk = delta
			isAppend = true
		}
	}
	if chunk == nil {
		full, tooLarge, errText := readFullBounded(path, r.maxBoardBytes)
		if tooLarge {
			return boardReadResult{stat: st, readErr: "board.jsonl too large"}
		}
		if full == nil {
			return boardReadResult{stat: st, readErr: errText}
		}
		chunk = full
	}

	added, addedNonEmpty, addedFailed := parseBoardLines(chunk.completeBuf)
	remMsgs, _, _ := parseBoardLines(chunk.remBuf)
	if !isAppend && addedNonEmpty > 0 && len(added) == 0 && addedFailed == addedNonEmpty {
		return boardReadResult{stat: chunk.stat, readErr: "board.jsonl parse error"}
	}
	var completeMsgs []rawBoardMsg
	if isAppend {
		r.metrics.boardAppendReads++
		if len(added) > 0 {
			completeMsgs = make([]rawBoardMsg, len(hit.completeMsgs)+len(added))
			copy(completeMsgs, hit.completeMsgs)
			copy(completeMsgs[len(hit.completeMsgs):], added)
		} else {
			completeMsgs = hit.completeMsgs
		}
	} else {
		r.metrics.boardFullReads++
		completeMsgs = added
	}
	msgs := completeMsgs
	if len(remMsgs) > 0 {
		msgs = make([]rawBoardMsg, len(completeMsgs)+len(remMsgs))
		copy(msgs, completeMsgs)
		copy(msgs[len(completeMsgs):], remMsgs)
	}
	epoch := 0
	if isAppend && len(hit.msgs) == len(hit.completeMsgs) {
		epoch = hit.epoch
	} else {
		r.nextEpoch++
		epoch = r.nextEpoch
	}
	if len(r.boards) >= swarmBoardCacheMaxEntries {
		clear(r.boards)
	}
	r.boards[path] = &boardFileEntry{
		stat:         chunk.stat,
		readOffset:   chunk.readOffset,
		headAnchor:   chunk.headAnchor,
		tailAnchor:   chunk.tailAnchor,
		rem:          chunk.remBuf,
		completeMsgs: completeMsgs,
		msgs:         msgs,
		epoch:        epoch,
	}
	return boardReadResult{
		stat:  chunk.stat,
		msgs:  msgs,
		epoch: epoch,
	}
}

// ---------------------------------------------------------------------------
// 成员 transcript.jsonl 增量/尾部摘要读取器（移植自 swarm_board/board_cache.mjs + main.mjs）
// ---------------------------------------------------------------------------

type transcriptLastStep struct {
	Type   string
	Status string
	Error  string
}

type transcriptSummary struct {
	Steps        int
	Activity     string
	ActivityKind string
	HasLast      bool
	Last         transcriptLastStep
	LastStepAt   string
	Idle         bool
	MtimeNs      int64
	// Unreadable：记录在，但读不出内容（超过 swarmTranscriptMaxFullBytes 且尾窗推断不出，或读文件出错），只有 MtimeNs 是准的
	Unreadable bool
}

type transcriptCacheEntry struct {
	stat          fileStat
	readOffset    int64
	headAnchor    []byte
	tailAnchor    []byte
	rem           []byte
	completeCount int
	tailLines     []string
	isPartial     bool
	summary       *transcriptSummary
}

type swarmTranscriptStep struct {
	StepIndex *int                  `json:"step_index"`
	Type      string                `json:"type"`
	Status    string                `json:"status"`
	CreatedAt string                `json:"created_at"`
	Error     string                `json:"error"`
	Thinking  string                `json:"thinking"`
	Content   string                `json:"content"`
	ToolCalls []swarmTranscriptCall `json:"tool_calls"`
}

type swarmTranscriptCall struct {
	Name string                     `json:"name"`
	Args map[string]json.RawMessage `json:"args"`
}

var (
	boardActivityLabels = map[string]string{
		"swarm_wait":   "Waiting for posts",
		"read_board":   "Reading the board",
		"post_message": "Posting to the board",
	}
	thinkingHeadingRe = regexp.MustCompile(`(?m)^\s*\*\*([^*\n]{3,96})\*\*\s*$`)
	backtickRe        = regexp.MustCompile("`([^`]+)`")
	boldRe            = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	whitespaceRe      = regexp.MustCompile(`\s+`)
)

func unquoteToolArg(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		trimmed := strings.TrimSpace(s)
		if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
			var inner string
			if json.Unmarshal([]byte(trimmed), &inner) == nil {
				return inner
			}
			return trimmed[1 : len(trimmed)-1]
		}
		return trimmed
	}
	return string(raw)
}

func oneLineText(s string, maxRunes int) string {
	out := backtickRe.ReplaceAllString(s, "$1")
	out = boldRe.ReplaceAllString(out, "$1")
	out = whitespaceRe.ReplaceAllString(out, " ")
	out = strings.TrimSpace(out)
	if maxRunes > 0 && utf8.RuneCountInString(out) > maxRunes {
		r := []rune(out)
		cut := strings.TrimRightFunc(string(r[:maxRunes-1]), unicode.IsSpace)
		return cut + "…"
	}
	return out
}

func describeSwarmToolCall(tc swarmTranscriptCall) string {
	if tc.Name == "" {
		return ""
	}
	if label, ok := boardActivityLabels[tc.Name]; ok {
		return label
	}
	if summary := unquoteToolArg(tc.Args["toolSummary"]); summary != "" {
		return oneLineText(summary, 96)
	}
	if action := unquoteToolArg(tc.Args["toolAction"]); action != "" {
		return oneLineText(action, 96)
	}
	pathVal := unquoteToolArg(tc.Args["Path"])
	if pathVal == "" {
		pathVal = unquoteToolArg(tc.Args["AbsolutePath"])
	}
	if pathVal == "" {
		pathVal = unquoteToolArg(tc.Args["TargetFile"])
	}
	if pathVal != "" {
		switch tc.Name {
		case "read_file":
			return "Read " + filepath.Base(pathVal)
		case "write_file":
			return "Write " + filepath.Base(pathVal)
		case "edit_file":
			return "Edit " + filepath.Base(pathVal)
		}
	}
	if tc.Name == "code_search" {
		if q := unquoteToolArg(tc.Args["Query"]); q != "" {
			return oneLineText("Search "+q, 96)
		}
	}
	if tc.Name == "swarm" {
		if act := unquoteToolArg(tc.Args["action"]); act != "" {
			name := unquoteToolArg(tc.Args["name"])
			return oneLineText("swarm "+act+" "+name, 96)
		}
	}
	return tc.Name
}

func extractThinkingHeading(thinking string) string {
	if thinking == "" {
		return ""
	}
	matches := thinkingHeadingRe.FindAllStringSubmatch(thinking, -1)
	if len(matches) == 0 {
		return ""
	}
	return oneLineText(matches[len(matches)-1][1], 96)
}

// evalPlannerTurnEnded 判定在倒序扫描中遇到的首条 PLANNER_RESPONSE 是否代表本轮已停止（main.mjs turnEnded）。
// trailingGenericStatuses 按倒序收集其后的 GENERIC 状态，下标 len-1-wait 对应第 wait 个调用的结果。
func evalPlannerTurnEnded(step swarmTranscriptStep, trailingGenericStatuses []string) bool {
	if step.Status == "RUNNING" {
		return false
	}
	if len(step.ToolCalls) == 0 {
		return len(trailingGenericStatuses) == 0
	}
	wait := -1
	for idx, c := range step.ToolCalls {
		if c.Name == "swarm_wait" {
			wait = idx
			break
		}
	}
	if wait < 0 || len(trailingGenericStatuses) < len(step.ToolCalls) {
		return false
	}
	return trailingGenericStatuses[len(trailingGenericStatuses)-1-wait] == "DONE"
}

type turnEndedTracker struct {
	genericStatuses []string
	decided         bool
	idle            bool
}

func (t *turnEndedTracker) feed(step swarmTranscriptStep) {
	if t.decided {
		return
	}
	if step.Type == "GENERIC" {
		t.genericStatuses = append(t.genericStatuses, step.Status)
		return
	}
	t.decided = true
	if step.Type == "PLANNER_RESPONSE" {
		t.idle = evalPlannerTurnEnded(step, t.genericStatuses)
	}
}

func plannerActivityOf(step swarmTranscriptStep) (activity, kind string, stop bool) {
	label := ""
	for _, tc := range step.ToolCalls {
		if tc.Name == "swarm_wait" {
			return "", "", true
		}
		if d := describeSwarmToolCall(tc); d != "" {
			label = d
		}
	}
	if label != "" {
		return label, "tool", true
	}
	if heading := extractThinkingHeading(step.Thinking); heading != "" {
		return heading, "thinking", true
	}
	return "", "", false
}

// summarizeTranscriptLines 单次倒序归纳成员 transcript 尾部行（同时判定本轮是否已停止）；
// 局部窗口内找不到本轮边界时返回 nil 触发扩窗或全量读。
func summarizeTranscriptLines(lines []string, totalLines int, mtimeNs int64, isPartial bool) *transcriptSummary {
	steps := totalLines
	activity := ""
	activityKind := ""
	hasLast := false
	var last transcriptLastStep
	lastStepAt := ""
	bounded := !isPartial
	var turn turnEndedTracker

	for i := len(lines) - 1; i >= 0; i-- {
		var step swarmTranscriptStep
		if json.Unmarshal([]byte(lines[i]), &step) != nil {
			turn.decided = true
			continue
		}
		if lastStepAt == "" && step.CreatedAt != "" {
			lastStepAt = step.CreatedAt
		}
		turn.feed(step)
		if !hasLast {
			if step.StepIndex != nil && *step.StepIndex >= 0 {
				steps = max(steps, *step.StepIndex+1+(len(lines)-1-i))
			}
			hasLast = true
			last = transcriptLastStep{
				Type:   step.Type,
				Status: step.Status,
				Error:  oneLineText(step.Error, 240),
			}
		}
		if step.Type == "USER_INPUT" {
			bounded = true
			break
		}
		if step.Type != "PLANNER_RESPONSE" {
			continue
		}
		if act, kind, stop := plannerActivityOf(step); stop {
			activity, activityKind = act, kind
			bounded = true
			break
		}
	}
	if !bounded {
		return nil
	}
	return &transcriptSummary{
		Steps:        steps,
		Activity:     activity,
		ActivityKind: activityKind,
		HasLast:      hasLast,
		Last:         last,
		LastStepAt:   lastStepAt,
		Idle:         turn.idle,
		MtimeNs:      mtimeNs,
	}
}

func nonEmptyTextLines(buf []byte) []string {
	var out []string
	for len(buf) > 0 {
		var line []byte
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
			line = buf[:idx]
			buf = buf[idx+1:]
		} else {
			line = buf
			buf = nil
		}
		if len(bytes.TrimSpace(line)) > 0 {
			out = append(out, string(line))
		}
	}
	return out
}

func inferStepCountFromTail(lines []string) (count int, ok bool, missingIndex bool) {
	for i := len(lines) - 1; i >= 0; i-- {
		var probe struct {
			StepIndex *int `json:"step_index"`
		}
		if json.Unmarshal([]byte(lines[i]), &probe) != nil {
			continue
		}
		if probe.StepIndex == nil || *probe.StepIndex < 0 {
			return 0, false, true
		}
		inferred := *probe.StepIndex + 1 + (len(lines) - 1 - i)
		if inferred < len(lines) {
			return 0, false, true
		}
		return inferred, true, false
	}
	return 0, false, false
}

func readTranscriptTailFromEOF(path string) *transcriptCacheEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	st := statFromInfo(fi)
	if !st.regular || st.size <= swarmTranscriptTailBytes {
		return nil
	}
	for win := int64(swarmTranscriptTailBytes); win < st.size && win <= swarmTranscriptMaxTailBytes; win *= 2 {
		entry, stop := tryTranscriptTailWindow(f, st, win)
		if entry != nil || stop {
			return entry
		}
	}
	return nil
}

func tryTranscriptTailWindow(f *os.File, st fileStat, win int64) (*transcriptCacheEntry, bool) {
	startPos := st.size - win
	buf, ok := readExactAt(f, win, startPos)
	if !ok {
		return nil, true
	}
	firstNl := bytes.IndexByte(buf, '\n')
	if firstNl < 0 {
		return nil, false
	}
	tailBuf := buf[firstNl+1:]
	lastNl := bytes.LastIndexByte(tailBuf, '\n')
	if lastNl < 0 {
		return nil, false
	}
	completeLines := nonEmptyTextLines(tailBuf[:lastNl+1])
	if len(completeLines) == 0 {
		return nil, false
	}
	remBuf := tailBuf[lastNl+1:]
	remText := string(remBuf)
	hasRem := strings.TrimSpace(remText) != ""
	workLines := completeLines
	if hasRem {
		workLines = append(append([]string(nil), completeLines...), remText)
	}
	totalLines, okCount, missingIndex := inferStepCountFromTail(workLines)
	if !okCount {
		return nil, missingIndex
	}
	summary := summarizeTranscriptLines(workLines, totalLines, st.mtimeNs, true)
	if summary == nil {
		return nil, false
	}
	inBufEnd := firstNl + 1 + lastNl + 1
	readOffset := startPos + int64(inBufEnd)
	tailAnchor, ok := sliceOrReadTailAnchor(f, buf, inBufEnd, readOffset)
	if !ok {
		return nil, true
	}
	headAnchor, ok := readExactAt(f, min(int64(swarmAnchorCheckBytes), readOffset), 0)
	if !ok {
		return nil, true
	}
	completeCount := totalLines
	if hasRem {
		completeCount--
	}
	tailLines := completeLines
	if len(tailLines) > swarmTranscriptTailLines {
		tailLines = tailLines[len(tailLines)-swarmTranscriptTailLines:]
	}
	return &transcriptCacheEntry{
		stat:          st,
		readOffset:    readOffset,
		headAnchor:    headAnchor,
		tailAnchor:    tailAnchor,
		rem:           bytes.Clone(remBuf),
		completeCount: completeCount,
		tailLines:     tailLines,
		isPartial:     true,
		summary:       summary,
	}, true
}

func sliceOrReadTailAnchor(f *os.File, buf []byte, inBufEnd int, readOffset int64) ([]byte, bool) {
	if inBufEnd >= swarmAnchorCheckBytes {
		return bytes.Clone(buf[inBufEnd-swarmAnchorCheckBytes : inBufEnd]), true
	}
	return readExactAt(f, min(int64(swarmAnchorCheckBytes), readOffset), max(int64(0), readOffset-swarmAnchorCheckBytes))
}

func applyTranscriptAppend(hit *transcriptCacheEntry, app *fileChunk) *transcriptCacheEntry {
	completeCount := hit.completeCount
	tailLines := hit.tailLines
	isPartial := hit.isPartial
	if len(app.completeBuf) > 0 {
		added := nonEmptyTextLines(app.completeBuf)
		if len(added) > 0 {
			completeCount += len(added)
			tailLines = append(append([]string(nil), tailLines...), added...)
			if len(tailLines) > swarmTranscriptTailLines {
				tailLines = tailLines[len(tailLines)-swarmTranscriptTailLines:]
				isPartial = true
			}
		}
	}
	remText := string(app.remBuf)
	hasRem := strings.TrimSpace(remText) != ""
	workLines := tailLines
	total := completeCount
	if hasRem {
		workLines = append(append([]string(nil), tailLines...), remText)
		total++
	}
	summary := summarizeTranscriptLines(workLines, total, app.stat.mtimeNs, isPartial)
	if summary == nil {
		return nil
	}
	return &transcriptCacheEntry{
		stat:          app.stat,
		readOffset:    app.readOffset,
		headAnchor:    app.headAnchor,
		tailAnchor:    app.tailAnchor,
		rem:           app.remBuf,
		completeCount: completeCount,
		tailLines:     tailLines,
		isPartial:     isPartial,
		summary:       summary,
	}
}

func (r *SwarmReader) readTranscriptSummary(agyDir, convID string) *transcriptSummary {
	if agyDir == "" || !IsSessionID(convID) {
		return nil
	}
	path := TranscriptPath(agyDir, convID)
	st := statFile(path)
	if !st.exists || !st.regular {
		delete(r.transcripts, path)
		return nil
	}
	hit := r.transcripts[path]
	if hit != nil && hit.stat == st {
		return hit.summary
	}
	store := func(e *transcriptCacheEntry) *transcriptSummary {
		if len(r.transcripts) >= swarmTranscriptCacheMaxEntries {
			clear(r.transcripts)
		}
		r.transcripts[path] = e
		r.metrics.transcriptParses++
		return e.summary
	}
	if hit != nil && hit.readOffset > 0 && st.size >= hit.stat.size && st.ino == hit.stat.ino && st.size-hit.readOffset <= swarmTranscriptTailBytes {
		if delta, ok := readAppendedTail(path, hit.stat, hit.readOffset, hit.headAnchor, hit.tailAnchor, hit.rem, swarmTranscriptMaxFullBytes); ok {
			if updated := applyTranscriptAppend(hit, delta); updated != nil {
				return store(updated)
			}
		}
	}
	if st.size > swarmTranscriptTailBytes {
		if tailed := readTranscriptTailFromEOF(path); tailed != nil {
			return store(tailed)
		}
	}
	full, _, _ := readFullBounded(path, swarmTranscriptMaxFullBytes)
	if full == nil {
		// 记录在、读不出：留下文件的修改时刻，在干活的成员照它走卡住判定。readOffset 为 0，文件变了时整份重试，不走增量
		return store(&transcriptCacheEntry{stat: st, summary: &transcriptSummary{MtimeNs: st.mtimeNs, Unreadable: true}})
	}
	completeLines := nonEmptyTextLines(full.completeBuf)
	remText := string(full.remBuf)
	allLines := completeLines
	if strings.TrimSpace(remText) != "" {
		allLines = append(append([]string(nil), completeLines...), remText)
	}
	summary := summarizeTranscriptLines(allLines, len(allLines), full.stat.mtimeNs, false)
	isPartial := len(completeLines) > swarmTranscriptTailLines
	tailLines := completeLines
	if isPartial {
		tailLines = completeLines[len(completeLines)-swarmTranscriptTailLines:]
	}
	return store(&transcriptCacheEntry{
		stat:          full.stat,
		readOffset:    full.readOffset,
		headAnchor:    full.headAnchor,
		tailAnchor:    full.tailAnchor,
		rem:           full.remBuf,
		completeCount: len(completeLines),
		tailLines:     tailLines,
		isPartial:     isPartial,
		summary:       summary,
	})
}
