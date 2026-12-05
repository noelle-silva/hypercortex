package main

import (
	"sort"
	"strings"

	"fast-window-hypercortex-backend/faceplugin"
)

const noteFaceSchemaVersion = 2

func defaultFaceForKind(kind string, input noteFaceManifest) (noteFaceManifest, error) {
	adapter, err := faceplugin.Require(kind)
	if err != nil {
		return noteFaceManifest{}, err
	}
	settings := input.Settings
	if settings == nil {
		settings = map[string]any{}
	}
	return noteFaceManifest{
		ID:           nonEmpty(input.ID, adapter.DefaultFaceID),
		Kind:         adapter.Kind,
		Title:        nonEmpty(input.Title, adapter.Label),
		File:         nonEmpty(input.File, adapter.DefaultFileName),
		Settings:     adapter.NormalizeSettings(settings),
		Capabilities: adapter.Capabilities,
		CreatedAtMs:  input.CreatedAtMs,
		UpdatedAtMs:  input.UpdatedAtMs,
		Extra:        input.Extra,
	}, nil
}

func noteFaceDocFromManifest(manifest noteManifest, packageDir string, face noteFaceManifest, content string, exists bool) noteFaceDoc {
	return noteFaceDoc{ID: face.ID, PackageDir: packageDir, NoteID: manifest.ID, NoteTitle: manifest.Title, NoteDescription: manifest.Description, Face: face, Content: content, Exists: exists, CreatedAtMs: manifest.CreatedAtMs, UpdatedAtMs: manifest.UpdatedAtMs, SchemaVersion: manifest.SchemaVersion}
}

// maskFencedCodeBlocks 等引用语法工具已迁入协议包 faceplugin（见 faceplugin/refs.go）。

func tagsOrExisting(value any, existing []string) []string {
	if _, ok := value.([]any); ok {
		return normalizeTags(value)
	}
	return existing
}

func faceKindsFromAny(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := []string{}
	seen := map[string]bool{}
	for _, item := range list {
		kind := strings.TrimSpace(asString(item))
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		out = append(out, kind)
	}
	return out
}

func faceKindExists(faces map[string]noteFaceManifest, kind string) bool {
	return faceIDForKind(faces, kind) != ""
}

func faceIDForKind(faces map[string]noteFaceManifest, kind string) string {
	for id, face := range faces {
		if face.Kind == kind {
			return id
		}
	}
	return ""
}

// fullWidthFaceIDSeparators 是面标识中不该出现的全角分隔符：出现即说明调用方把多个
// 面标识用中文标点拼成了一个字符串，而非传入数组。
const fullWidthFaceIDSeparators = "、，"

// quoteFaceIDs 用反引号逐个包裹面标识再以顿号连接：未知标识因此不会与
// 「已有面」清单（明文顿号连接）在文案上无法区分。
func quoteFaceIDs(ids []string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, "`"+id+"`")
	}
	return strings.Join(quoted, "、")
}

// fullWidthSeparatorHint 在全角分隔符混入面标识时给出明确的改用提示；否则返回空串。
func fullWidthSeparatorHint(ids []string) string {
	for _, id := range ids {
		if strings.ContainsAny(id, fullWidthFaceIDSeparators) {
			return "（含全角分隔符，请改用半角逗号 , 分隔）"
		}
	}
	return ""
}

// validateFaceOrderIDs 校验面顺序清单中的每个面标识都存在于当前笔记：未知标识快速失败，
// 绝不静默丢弃后把顺序重置为默认排序（那会让调用方误以为排序已生效）。
// 已知面类型但该笔记没有对应面时同样是未知标识：顺序只能排列真实存在的面。
// 未知标识逐个反引号包裹，与已有面清单明确区分；混入全角分隔符时额外提示改用半角逗号。
func validateFaceOrderIDs(manifest noteManifest, faceOrder []string) error {
	unknown := []string{}
	for _, id := range faceOrder {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := manifest.Faces[id]; !ok {
			unknown = appendIfMissing(unknown, id)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	known := make([]string, 0, len(manifest.Faces))
	for id := range manifest.Faces {
		known = append(known, id)
	}
	sort.Strings(known)
	existingText := "当前笔记还没有任何面"
	if len(known) > 0 {
		existingText = "当前笔记已有面：" + strings.Join(known, "、")
	}
	return coded(codeFaceNotFound, "面顺序清单包含笔记中不存在的面：%s（%s）%s", quoteFaceIDs(unknown), existingText, fullWidthSeparatorHint(unknown))
}
