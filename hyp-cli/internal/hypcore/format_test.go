package hypcore

import (
	"strings"
	"testing"
)

func TestTruncateBodyPrefersLineBoundary(t *testing.T) {
	kept, truncated := truncateBody("第一行\n第二行\n第三行", 10)
	if !truncated || kept != "第一行\n第二行" {
		t.Fatalf("kept = %q, truncated = %v", kept, truncated)
	}
}

func TestTruncateBodyFallsBackToRuneCutForLongSingleLine(t *testing.T) {
	kept, truncated := truncateBody(strings.Repeat("字", 50), 10)
	if !truncated || len([]rune(kept)) != 10 {
		t.Fatalf("kept runes = %d, truncated = %v", len([]rune(kept)), truncated)
	}
}

func TestTruncateBodyKeepsShortTextWhole(t *testing.T) {
	if kept, truncated := truncateBody("短文本", 10); truncated || kept != "短文本" {
		t.Fatalf("kept = %q, truncated = %v", kept, truncated)
	}
}

// 装行规则：整行入预算，装不下的行原样延后（不切残段）。
func TestLinePackerDefersLinesThatDoNotFit(t *testing.T) {
	packer := newLinePacker(10)
	if !packer.tryAppend("短") || !packer.tryAppend("也短") {
		t.Fatal("short lines must fit")
	}
	if packer.tryAppend("这一行很长很长超过预算") {
		t.Fatal("long line must be deferred, not cut")
	}
	if packer.text() != "短\n也短" {
		t.Fatalf("text = %q", packer.text())
	}
}

// 信息条不计入正文预算、永久完整；正文按预算截断，总输出允许超出预算（正文＋信息条）。
func TestComposeContentKeepsEnvelopeCompleteAndBodyWithinBudget(t *testing.T) {
	body := strings.Repeat("正文内容很长\n", 40)
	content, truncated := composeContent(body, "search_notes", "notes", []resultFact{intFact("count", 3)}, 100)
	if !truncated {
		t.Fatal("long body must be truncated")
	}
	index := strings.LastIndex(content, "\n[hyp]")
	if index < 0 {
		t.Fatalf("envelope missing: %q", content)
	}
	bodyPart := content[:index]
	if runes := len([]rune(bodyPart)); runes > 100 {
		t.Fatalf("body runes = %d, want <= 100", runes)
	}
	for _, fragment := range []string{"[hyp]", "action=search_notes", "repo=notes", "count=3", "truncated=true"} {
		if !strings.Contains(content, fragment) {
			t.Fatalf("envelope missing %q: %q", fragment, content)
		}
	}
}

// SplitEnvelope 把正文与末尾 [hyp] 信息条拆开：正文绝不残留状态尾巴。
func TestSplitEnvelopeSeparatesBodyAndStatusLine(t *testing.T) {
	body, statusLine := SplitEnvelope("## 笔记\n\n正文内容\n[hyp] action=read_note repo=notes lines=2")
	if body != "## 笔记\n\n正文内容" || statusLine != "[hyp] action=read_note repo=notes lines=2" {
		t.Fatalf("body = %q, statusLine = %q", body, statusLine)
	}

	// 只有信息条时正文为空串。
	body, statusLine = SplitEnvelope("[hyp] action=config_path repo=local")
	if body != "" || statusLine != "[hyp] action=config_path repo=local" {
		t.Fatalf("body = %q, statusLine = %q", body, statusLine)
	}

	// 没有信息条时原样返回正文，状态行为空串。
	body, statusLine = SplitEnvelope("纯正文\n第二行")
	if body != "纯正文\n第二行" || statusLine != "" {
		t.Fatalf("body = %q, statusLine = %q", body, statusLine)
	}
}

// AppendFactToEnvelope 给信息条补事实：同名键不重复追加，无信息条时新建一行。
func TestAppendFactToEnvelopeAddsOrExtendsStatusLine(t *testing.T) {
	extended := AppendFactToEnvelope("正文\n[hyp] action=read_note", "code", CodeNoteNotFound)
	if extended != "正文\n[hyp] action=read_note code=NOTE_NOT_FOUND" {
		t.Fatalf("extended = %q", extended)
	}

	duplicate := AppendFactToEnvelope("正文\n[hyp] action=read_note code=NOTE_NOT_FOUND", "code", "OTHER")
	if duplicate != "正文\n[hyp] action=read_note code=NOTE_NOT_FOUND" {
		t.Fatalf("duplicate = %q", duplicate)
	}

	created := AppendFactToEnvelope("正文", "code", CodeExecutionFailed)
	if created != "正文\n[hyp] code=EXECUTION_FAILED" {
		t.Fatalf("created = %q", created)
	}

	onlyEnvelope := AppendFactToEnvelope("", "code", CodeExecutionFailed)
	if onlyEnvelope != "[hyp] code=EXECUTION_FAILED" {
		t.Fatalf("onlyEnvelope = %q", onlyEnvelope)
	}
}
