package agystore

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const (
	maxSwarmAnchorBytes  = 64 * 1024
	maxSwarmMembersBytes = 256 * 1024
	maxSwarmPlanBytes    = 64 * 1024
	maxSwarmBoardBytes   = 16 * 1024 * 1024

	swarmAnchorCheckBytes       = fileAnchorBytes
	swarmTranscriptTailBytes    = 256 * 1024
	swarmTranscriptMaxTailBytes = 2 * 1024 * 1024
	swarmTranscriptMaxFullBytes = 16 * 1024 * 1024
	swarmTranscriptTailLines    = 1024

	swarmFileCacheMaxEntries       = 512
	swarmBoardCacheMaxEntries      = 256
	swarmTranscriptCacheMaxEntries = 1024
)

type smallFileEntry struct {
	stat fsutil.FileStat
	data []byte
}

type smallFileResult struct {
	stat    fsutil.FileStat
	data    []byte
	readErr string
}

// readRegularFileBounded 以字节上限安全打开并读取普通文件，避免读入超大或非常规文件。
func readRegularFileBounded(path string, maxBytes int64) (st fsutil.FileStat, data []byte, tooLarge bool, readErr string) {
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrInvalid) {
			return st, nil, false, "not a regular file"
		}
		return fsutil.FileStat{}, nil, false, err.Error()
	}
	defer f.Close()
	if st.Size > maxBytes {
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
	stat         fsutil.FileStat
	readOffset   int64
	headAnchor   []byte
	tailAnchor   []byte
	rem          []byte
	completeMsgs []rawBoardMsg
	msgs         []rawBoardMsg
	epoch        int
}

type boardReadResult struct {
	stat    fsutil.FileStat
	msgs    []rawBoardMsg
	epoch   int
	readErr string
}

type fileChunk struct {
	stat        fsutil.FileStat
	readOffset  int64
	headAnchor  []byte
	tailAnchor  []byte
	completeBuf []byte
	remBuf      []byte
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

func readAppendedTail(path string, hitStat fsutil.FileStat, hitOffset int64, hitHead, hitTail, hitRem []byte, maxBytes int64) (*fileChunk, bool) {
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if st.Ino != hitStat.Ino || st.Size < hitStat.Size || hitOffset > st.Size || st.Size > maxBytes {
		return nil, false
	}
	if !anchorsMatch(f, hitOffset, hitHead, hitTail) {
		return nil, false
	}
	slice, ok := readExactAt(f, st.Size-hitOffset, hitOffset)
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
	st := fsutil.StatFile(path)
	if !st.Exists {
		delete(r.boards, path)
		return boardReadResult{stat: st}
	}
	if !st.Regular {
		return boardReadResult{stat: st, readErr: "board.jsonl is not a regular file"}
	}
	if st.Size > r.maxBoardBytes {
		return boardReadResult{stat: st, readErr: "board.jsonl too large"}
	}
	hit := r.boards[path]
	if hit != nil && hit.stat == st {
		r.metrics.boardCacheHits++
		return boardReadResult{stat: st, msgs: hit.msgs, epoch: hit.epoch}
	}

	var chunk *fileChunk
	isAppend := false
	if hit != nil && hit.readOffset > 0 && st.Size >= hit.stat.Size && st.Ino == hit.stat.Ino {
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
	Model        string
	LastAnswer   string
	SwarmWait    bool
	HasLast      bool
	Last         transcriptLastStep
	LastStepAt   string
	Idle         bool
	MtimeNs      int64
	// Unreadable：记录在，但读不出内容（超过 swarmTranscriptMaxFullBytes 且尾窗推断不出，或读文件出错），只有 MtimeNs 是准的
	Unreadable bool
}

type transcriptCacheEntry struct {
	stat          fsutil.FileStat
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
	Source    string                `json:"source"`
	Status    string                `json:"status"`
	Model     string                `json:"model"`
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

// evalPlannerTurnEnded 判定在倒序扫描中遇到的首条 PLANNER_RESPONSE 是否代表本轮已停止（main.mjs turnEnded），
// 同时返回是否为 swarm_wait 引起的等待休眠。
// trailingGenericStatuses 按倒序收集其后的 GENERIC 状态，下标 len-1-wait 对应第 wait 个调用的结果。
func evalPlannerTurnEnded(step swarmTranscriptStep, trailingGenericStatuses []string) (idle, swarmWait bool) {
	if step.Status == "RUNNING" || step.Status == "ERROR" {
		return false, false
	}
	if len(step.ToolCalls) == 0 {
		return len(trailingGenericStatuses) == 0, false
	}
	wait := -1
	for idx, c := range step.ToolCalls {
		if c.Name == "swarm_wait" {
			wait = idx
			break
		}
	}
	if wait < 0 || len(trailingGenericStatuses) < len(step.ToolCalls) {
		return false, false
	}
	done := trailingGenericStatuses[len(trailingGenericStatuses)-1-wait] == "DONE"
	return done, done
}

type turnEndedTracker struct {
	genericStatuses []string
	decided         bool
	idle            bool
	swarmWait       bool
}

func (t *turnEndedTracker) feed(step swarmTranscriptStep) {
	if t.decided {
		return
	}
	if step.Type == "GENERIC" {
		t.genericStatuses = append(t.genericStatuses, step.Status)
		return
	}
	if step.Type == "SYSTEM_MESSAGE" && step.Source == "SYSTEM_SDK" {
		return
	}
	t.decided = true
	if step.Type == "PLANNER_RESPONSE" {
		t.idle, t.swarmWait = evalPlannerTurnEnded(step, t.genericStatuses)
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

type transcriptSummaryAcc struct {
	steps        int
	activity     string
	activityKind string
	model        string
	lastAnswer   string
	hasLast      bool
	last         transcriptLastStep
	lastStepAt   string
	bounded      bool
	turn         turnEndedTracker
}

func (a *transcriptSummaryAcc) recordLast(step swarmTranscriptStep, tailOffset int) {
	if step.StepIndex != nil && *step.StepIndex >= 0 {
		a.steps = max(a.steps, *step.StepIndex+1+tailOffset)
	}
	if step.Type == "SYSTEM_MESSAGE" && step.Source == "SYSTEM_SDK" {
		return
	}
	if a.lastStepAt == "" && step.CreatedAt != "" {
		a.lastStepAt = step.CreatedAt
	}
	a.turn.feed(step)
	if a.hasLast {
		return
	}
	errText := oneLineText(step.Error, 240)
	if errText == "" && step.Type == "GENERIC" && step.Status == "ERROR" {
		errText = oneLineText(step.Content, 240)
	}
	a.hasLast = true
	a.last = transcriptLastStep{
		Type:   step.Type,
		Status: step.Status,
		Error:  errText,
	}
}

func isTranscriptTurnBoundary(step swarmTranscriptStep) bool {
	if step.Type == "USER_INPUT" {
		return true
	}
	if step.Type == "SYSTEM_MESSAGE" && step.Source == "SYSTEM" {
		_, ok := ExtractSystemMessageBody(step.Content)
		return ok
	}
	return false
}

func (a *transcriptSummaryAcc) applyPlanner(step swarmTranscriptStep) bool {
	if a.model == "" && !isInternalWorkerModel(step.Model) && realModelName(step.Model) {
		a.model = step.Model
	}
	if a.lastAnswer == "" && len(step.ToolCalls) == 0 {
		if txt := strings.TrimSpace(step.Content); txt != "" {
			a.lastAnswer = txt
		}
	}
	if act, kind, stop := plannerActivityOf(step); stop {
		a.activity, a.activityKind = act, kind
		a.bounded = true
		return true
	}
	return false
}

// summarizeTranscriptLines 单次倒序归纳成员 transcript 尾部行（同时判定本轮是否已停止）；
// 局部窗口内找不到本轮边界时返回 nil 触发扩窗或全量读。
func summarizeTranscriptLines(lines []string, totalLines int, mtimeNs int64, isPartial bool) *transcriptSummary {
	acc := transcriptSummaryAcc{
		steps:   totalLines,
		bounded: !isPartial,
	}
	for i := len(lines) - 1; i >= 0; i-- {
		var step swarmTranscriptStep
		if json.Unmarshal([]byte(lines[i]), &step) != nil {
			acc.turn.decided = true
			continue
		}
		acc.recordLast(step, len(lines)-1-i)
		if isTranscriptTurnBoundary(step) {
			acc.bounded = true
			break
		}
		if step.Type == "PLANNER_RESPONSE" && acc.applyPlanner(step) {
			break
		}
	}
	if !acc.bounded {
		return nil
	}
	return &transcriptSummary{
		Steps:        acc.steps,
		Activity:     acc.activity,
		ActivityKind: acc.activityKind,
		Model:        acc.model,
		LastAnswer:   acc.lastAnswer,
		SwarmWait:    acc.turn.swarmWait,
		HasLast:      acc.hasLast,
		Last:         acc.last,
		LastStepAt:   acc.lastStepAt,
		Idle:         acc.turn.idle,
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
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if st.Size <= swarmTranscriptTailBytes {
		return nil
	}
	for win := int64(swarmTranscriptTailBytes); win < st.Size && win <= swarmTranscriptMaxTailBytes; win *= 2 {
		entry, stop := tryTranscriptTailWindow(f, st, win)
		if entry != nil || stop {
			return entry
		}
	}
	return nil
}

func tryTranscriptTailWindow(f *os.File, st fsutil.FileStat, win int64) (*transcriptCacheEntry, bool) {
	startPos := st.Size - win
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
	summary := summarizeTranscriptLines(workLines, totalLines, st.MtimeNs, true)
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
	summary := summarizeTranscriptLines(workLines, total, app.stat.MtimeNs, isPartial)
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
	sum, parsed := r.cache.ReadTranscriptSummary(agyDir, convID)
	if parsed {
		r.metrics.transcriptParses++
	}
	return sum
}
