package hypcore

import (
	"fmt"
	"strconv"
	"strings"
)

const hypRefDirectivePrefix = "hyp-ref:"

// ParsedRef 表示从 Markdown 文档中提取出的一条 hyp-ref HTML 注释。
// 若 FormatError 非空，表示该条注释语法非法（仍保留行号与原文用于报错定位）。
type ParsedRef struct {
	Line          int    `json:"line"`
	StartOffset   int    `json:"-"`
	EndOffset     int    `json:"-"`
	Raw           string `json:"raw"`
	RepoID        string `json:"repo,omitempty"`
	NoteID        string `json:"noteId,omitempty"`
	HasVersion    bool   `json:"hasVersion,omitempty"`
	PinnedVersion int64  `json:"pinnedVersion,omitempty"`
	FormatError   string `json:"formatError,omitempty"`
}

// FormatRefComment 生成规范格式的 hyp-ref HTML 注释。
func FormatRefComment(repoID string, noteID string, updatedAtMs int64, withVersion bool) string {
	repoID = strings.TrimSpace(repoID)
	noteID = strings.TrimSpace(noteID)
	if withVersion && updatedAtMs > 0 {
		return fmt.Sprintf("<!-- hyp-ref: %s @ %s @ %d -->", repoID, noteID, updatedAtMs)
	}
	return fmt.Sprintf("<!-- hyp-ref: %s @ %s -->", repoID, noteID)
}

type lineSpan struct {
	number int // 1-based
	start  int // inclusive byte offset
	end    int // exclusive byte offset (excluding \n, may include \r)
	text   string
	fenced bool
	blank  bool
}

// ParseMarkdownRefs 扫描 Markdown 文本，提取全部不在围栏代码块与行内反引号内的 hyp-ref 注释。
func ParseMarkdownRefs(content string) []ParsedRef {
	lines := splitLineSpans(content)
	markFencedLines(lines)

	var refs []ParsedRef
	idx := 0
	for idx < len(lines) {
		if lines[idx].fenced || lines[idx].blank {
			idx++
			continue
		}
		// 将连续的非围栏、非空行作为一个段落区段扫描：支持跨单行的行内反引号代码段，
		// 同时在空行或围栏边界自动断开，防止未闭合反引号吞掉后续段落。
		segStart := idx
		for idx < len(lines) && !lines[idx].fenced && !lines[idx].blank {
			idx++
		}
		segEnd := idx
		refs = append(refs, scanSegmentRefs(content, lines[segStart:segEnd])...)
	}
	return refs
}

// splitLineSpans 把原文切分为带字节区间的行列表，保留准确偏移供原地替换使用。
func splitLineSpans(content string) []lineSpan {
	if content == "" {
		return nil
	}
	var lines []lineSpan
	lineNo := 1
	start := 0
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' {
			text := strings.TrimSuffix(content[start:i], "\r")
			if lineNo == 1 {
				text = strings.TrimPrefix(text, "\ufeff")
			}
			lines = append(lines, lineSpan{
				number: lineNo,
				start:  start,
				end:    i,
				text:   text,
				blank:  strings.TrimSpace(text) == "",
			})
			lineNo++
			start = i + 1
		}
	}
	if start < len(content) {
		text := strings.TrimSuffix(content[start:], "\r")
		if lineNo == 1 {
			text = strings.TrimPrefix(text, "\ufeff")
		}
		lines = append(lines, lineSpan{
			number: lineNo,
			start:  start,
			end:    len(content),
			text:   text,
			blank:  strings.TrimSpace(text) == "",
		})
	}
	return lines
}

// markFencedLines 按 CommonMark 围栏代码块规则标注所有围栏行（支持 ``` 与 ~~~ 及缩进围栏）。
func markFencedLines(lines []lineSpan) {
	inFence := false
	var fenceChar byte
	fenceLen := 0

	for i := range lines {
		trimmed := strings.TrimLeft(lines[i].text, " \t")
		if !inFence {
			if ch, length, ok := parseOpeningFence(trimmed); ok {
				inFence = true
				fenceChar = ch
				fenceLen = length
				lines[i].fenced = true
			}
			continue
		}
		lines[i].fenced = true
		if isClosingFence(trimmed, fenceChar, fenceLen) {
			inFence = false
			fenceChar = 0
			fenceLen = 0
		}
	}
}

func parseOpeningFence(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	rest := trimmed[n:]
	// 反引号围栏的 info string 不能含反引号，避免把单行 ```code``` 行内代码误判为围栏起始。
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isClosingFence(trimmed string, fenceChar byte, fenceLen int) bool {
	if len(trimmed) < fenceLen || trimmed[0] != fenceChar {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == fenceChar {
		n++
	}
	if n < fenceLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

// scanSegmentRefs 在一段连续的非围栏非空行中扫描行内代码与 HTML 注释。
func scanSegmentRefs(content string, seg []lineSpan) []ParsedRef {
	if len(seg) == 0 {
		return nil
	}
	segStart := seg[0].start
	segEnd := seg[len(seg)-1].end

	var refs []ParsedRef
	i := segStart
	for i < segEnd {
		// 跳过行内反引号代码段（按精确反引号数配对）。
		if content[i] == '`' {
			tickCount := 0
			for i+tickCount < segEnd && content[i+tickCount] == '`' {
				tickCount++
			}
			if closeEnd, ok := findClosingBackticks(content, i+tickCount, segEnd, tickCount); ok {
				i = closeEnd
				continue
			}
			i += tickCount
			continue
		}

		// 检查 HTML 注释起始。
		if strings.HasPrefix(content[i:segEnd], "<!--") {
			line := lineNumberAtOffset(seg, i)
			lineEnd := lineEndAtOffset(seg, i)
			afterOpen := i + 4
			// 跳过 <!-- 后的同行水平空白，判断是否以 hyp-ref: 开头。
			p := afterOpen
			for p < lineEnd && (content[p] == ' ' || content[p] == '\t') {
				p++
			}
			if strings.HasPrefix(content[p:lineEnd], hypRefDirectivePrefix) {
				closeRel := strings.Index(content[p:lineEnd], "-->")
				if closeRel < 0 {
					// 同行未闭合：只把当前行从 <!-- 起记为格式错误，避免吞掉后文。
					raw := strings.TrimSuffix(content[i:lineEnd], "\r")
					refs = append(refs, ParsedRef{
						Line:        line,
						StartOffset: i,
						EndOffset:   lineEnd,
						Raw:         raw,
						FormatError: "hyp-ref 注释缺少结束符 -->",
					})
					i = lineEnd
					continue
				}
				closeIdx := p + closeRel
				endOffset := closeIdx + 3
				body := content[p+len(hypRefDirectivePrefix) : closeIdx]
				refs = append(refs, parseHypRefBody(line, i, endOffset, content[i:endOffset], body))
				i = endOffset
				continue
			}

			// 普通 HTML 注释：若有闭合则直接跳过整段注释。
			if closeRel := strings.Index(content[afterOpen:segEnd], "-->"); closeRel >= 0 {
				i = afterOpen + closeRel + 3
				continue
			}
			i = afterOpen
			continue
		}

		i++
	}
	return refs
}

// findClosingBackticks 在 [from, limit) 内查找精确长度为 count 的反引号序列，返回其后的偏移。
func findClosingBackticks(content string, from int, limit int, count int) (int, bool) {
	i := from
	for i < limit {
		if content[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < limit && content[i+run] == '`' {
			run++
		}
		if run == count {
			return i + run, true
		}
		i += run
	}
	return 0, false
}

func lineNumberAtOffset(seg []lineSpan, offset int) int {
	for _, span := range seg {
		if offset >= span.start && offset <= span.end {
			return span.number
		}
	}
	return seg[len(seg)-1].number
}

func lineEndAtOffset(seg []lineSpan, offset int) int {
	for _, span := range seg {
		if offset >= span.start && offset <= span.end {
			return span.end
		}
	}
	return seg[len(seg)-1].end
}

// parseHypRefBody 解析 `hyp-ref:` 之后的负载：
//
//	<仓库id> @ <noteId>
//	<仓库id> @ <noteId> @ <updatedAtMs>
func parseHypRefBody(line int, start int, end int, raw string, body string) ParsedRef {
	ref := ParsedRef{
		Line:        line,
		StartOffset: start,
		EndOffset:   end,
		Raw:         raw,
	}
	parts := strings.Split(body, "@")
	if len(parts) != 2 && len(parts) != 3 {
		ref.FormatError = "格式错误：应为 <!-- hyp-ref: <仓库id> @ <noteId> [@ <updatedAtMs>] -->"
		return ref
	}
	repoID := strings.TrimSpace(parts[0])
	noteID := strings.TrimSpace(parts[1])
	if repoID == "" {
		ref.FormatError = "格式错误：缺少仓库 id（应为 <!-- hyp-ref: <仓库id> @ <noteId> -->）"
		return ref
	}
	if noteID == "" {
		ref.FormatError = "格式错误：缺少笔记 noteId（应为 <!-- hyp-ref: <仓库id> @ <noteId> -->）"
		return ref
	}
	if strings.ContainsAny(noteID, " \t\r\n") {
		ref.FormatError = fmt.Sprintf("格式错误：noteId 不能包含空白字符（%q）", noteID)
		return ref
	}
	ref.RepoID = repoID
	ref.NoteID = noteID

	if len(parts) == 3 {
		verText := strings.TrimSpace(parts[2])
		ver, err := parsePositiveInt64Digits(verText)
		if err != nil {
			ref.FormatError = fmt.Sprintf("格式错误：版本号 updatedAtMs 必须为正整数（%q）", verText)
			return ref
		}
		ref.HasVersion = true
		ref.PinnedVersion = ver
	}
	return ref
}

func parsePositiveInt64Digits(text string) (int64, error) {
	if text == "" {
		return 0, fmt.Errorf("empty")
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, fmt.Errorf("non-digit")
		}
	}
	val, err := strconv.ParseInt(text, 10, 64)
	if err != nil || val <= 0 {
		return 0, fmt.Errorf("invalid")
	}
	return val, nil
}
