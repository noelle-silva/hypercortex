package hypcore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// RefPinInput 是向本地 Markdown 文档锚定 / 更新一条 hyp-ref 注释的入参。
type RefPinInput struct {
	FilePath    string
	Repo        string
	NoteID      string
	WithVersion bool
	DryRun      bool
	DataDir     string
	Config      *PortableConfig // 非空时优先于 DataDir（便于测试注入）
	TimeoutMs   int
}

// RefPinResult 描述一次 ref pin 的执行结果。
type RefPinResult struct {
	File        string `json:"file"`
	Repo        string `json:"repo"`
	NoteID      string `json:"noteId"`
	Title       string `json:"title,omitempty"`
	Dir         string `json:"dir,omitempty"`
	UpdatedAtMs int64  `json:"updatedAtMs,omitempty"`
	WithVersion bool   `json:"withVersion"`
	DryRun      bool   `json:"dryRun"`
	Mode        string `json:"mode"` // "append" | "update" | "unchanged"
	Changed     bool   `json:"changed"`
	Comment     string `json:"comment"`
}

// PinRef 先校验文档与目标笔记存在，再将规范的 <!-- hyp-ref: ... --> 注释
// 原地更新或追加到文档末尾；开启 DryRun 时仅计算结果不改写磁盘文件。
func PinRef(ctx context.Context, input RefPinInput) (RefPinResult, error) {
	if err := ctx.Err(); err != nil {
		return RefPinResult{}, err
	}
	filePath := strings.TrimSpace(input.FilePath)
	if filePath == "" {
		return RefPinResult{}, coded(CodeMissingRequiredArgument, "需要指定要写入引用的文档路径")
	}
	noteID := strings.TrimSpace(input.NoteID)
	if noteID == "" {
		return RefPinResult{}, coded(CodeMissingRequiredArgument, "flag --note-id is required")
	}
	if strings.ContainsAny(noteID, " \t\r\n@") {
		return RefPinResult{}, coded(CodeInvalidArgument, "flag --note-id 不能包含空白或 @ 字符：%q", noteID)
	}

	info, err := os.Stat(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RefPinResult{}, coded(CodeFileNotFound, "目标文档不存在：%s", filePath)
		}
		return RefPinResult{}, coded(CodeExecutionFailed, "访问目标文档失败（%s）：%v", filePath, err)
	}
	if info.IsDir() {
		return RefPinResult{}, coded(CodeInvalidArgument, "目标路径是目录而非文档文件：%s", filePath)
	}

	cfg, err := loadValidatedConfig(ExecutionInput{
		DataDir: input.DataDir,
		Config:  input.Config,
	})
	if err != nil {
		return RefPinResult{}, err
	}
	repoEntry, err := cfg.Resolve(input.Repo)
	if err != nil {
		return RefPinResult{}, err
	}

	client := newRPCClient(cfg.Endpoint, repoEntry.Key, input.TimeoutMs)
	notes, err := fetchRepoNoteIndex(ctx, client)
	if err != nil {
		return RefPinResult{}, err
	}
	meta, exists := notes[noteID]
	if !exists {
		trashNotes, trashErr := fetchRepoTrashNotes(ctx, client)
		if trashErr != nil && IsNetworkError(trashErr) {
			return RefPinResult{}, trashErr
		}
		if trashed, inTrash := trashNotes[noteID]; inTrash {
			if title := strings.TrimSpace(trashed.Title); title != "" {
				return RefPinResult{}, coded(CodeNoteNotFound, "笔记 %s（《%s》）已进回收站，无法锚定引用", noteID, title)
			}
			return RefPinResult{}, coded(CodeNoteNotFound, "笔记 %s 已进回收站，无法锚定引用", noteID)
		}
		return RefPinResult{}, coded(CodeNoteNotFound, "笔记不存在：%s（仓库 %s）", noteID, repoEntry.ID)
	}

	updatedAtMs := int64(meta.UpdatedAtMs)
	if input.WithVersion && updatedAtMs <= 0 {
		return RefPinResult{}, coded(CodeExecutionFailed, "笔记 %s 缺少有效的 updatedAtMs 版本号，无法使用 --with-version", noteID)
	}

	comment := FormatRefComment(repoEntry.ID, noteID, updatedAtMs, input.WithVersion)
	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		return RefPinResult{}, coded(CodeExecutionFailed, "读取目标文档失败（%s）：%v", filePath, err)
	}
	original := string(rawBytes)
	updatedContent, mode, changed := applyRefPinToMarkdown(original, repoEntry.ID, noteID, comment)

	if changed && !input.DryRun {
		if err := writeFileAtomicWithPerm(filePath, []byte(updatedContent), info.Mode().Perm()); err != nil {
			return RefPinResult{}, coded(CodeExecutionFailed, "写入目标文档失败（%s）：%v", filePath, err)
		}
	}

	return RefPinResult{
		File:        filepath.ToSlash(filePath),
		Repo:        repoEntry.ID,
		NoteID:      noteID,
		Title:       meta.Title,
		Dir:         meta.Dir,
		UpdatedAtMs: updatedAtMs,
		WithVersion: input.WithVersion,
		DryRun:      input.DryRun,
		Mode:        mode,
		Changed:     changed,
		Comment:     comment,
	}, nil
}

// applyRefPinToMarkdown 在 Markdown 文本中原地更新同 (repo, noteId) 注释，
// 若不存在则以整洁格式追加到文档末尾；围栏代码块与行内反引号内的示例不会被修改。
func applyRefPinToMarkdown(content string, repoID string, noteID string, comment string) (string, string, bool) {
	refs := ParseMarkdownRefs(content)
	matches := make([]ParsedRef, 0)
	for _, ref := range refs {
		if ref.FormatError == "" && ref.RepoID == repoID && ref.NoteID == noteID {
			matches = append(matches, ref)
		}
	}

	if len(matches) > 0 {
		allIdentical := true
		for _, m := range matches {
			if m.Raw != comment {
				allIdentical = false
				break
			}
		}
		if allIdentical {
			return content, "unchanged", false
		}
		// 从后往前按字节偏移替换，保证前序匹配偏移始终有效。
		out := content
		for i := len(matches) - 1; i >= 0; i-- {
			m := matches[i]
			out = out[:m.StartOffset] + comment + out[m.EndOffset:]
		}
		return out, "update", true
	}

	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	trimmedRight := strings.TrimRight(content, " \t\r\n")
	if trimmedRight == "" {
		return comment + eol, "append", true
	}

	lastLine := trimmedRight
	if idx := strings.LastIndexByte(trimmedRight, '\n'); idx >= 0 {
		lastLine = trimmedRight[idx+1:]
	}
	lastLineTrimmed := strings.TrimSpace(lastLine)
	// 若文档末尾已经是 HTML 注释锚点（如 hyp-ref / edm-dep），紧贴下一行追加，避免注释间出现多余空行；
	// 否则先留一个空行与正文分隔。
	sep := eol + eol
	if strings.HasPrefix(lastLineTrimmed, "<!--") && strings.HasSuffix(lastLineTrimmed, "-->") {
		sep = eol
	}
	return trimmedRight + sep + comment + eol, "append", true
}

// writeFileAtomicWithPerm 在目标文件同目录写临时文件后原子替换，保留原文件权限。
func writeFileAtomicWithPerm(target string, payload []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	tmpFile, err := os.CreateTemp(dir, ".hyp-ref-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if perm != 0 {
		_ = tmpFile.Chmod(perm)
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		// Windows 覆盖已存在文件时若 rename 失败，回退为覆盖写。
		if writeErr := os.WriteFile(target, payload, perm); writeErr == nil {
			return nil
		}
		return err
	}
	cleanup = false
	return nil
}
