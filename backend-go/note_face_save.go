package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fast-window-hypercortex-backend/faceplugin"
)

// noteFaceContentInput 是批量保存时提交的单个面内容。
type noteFaceContentInput struct {
	FaceID  string
	Kind    string
	Content string
}

// faceContentsFromAny 解析批量保存的提交面清单；结构非法或缺少面类型时快速失败，
// 避免静默丢弃用户明确要求保存的内容。
func faceContentsFromAny(value any) ([]noteFaceContentInput, error) {
	if value == nil {
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, errors.New("faces 必须是数组")
	}
	out := make([]noteFaceContentInput, 0, len(list))
	for _, item := range list {
		rec, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("faces 条目必须是对象")
		}
		kind := strings.TrimSpace(asString(rec["kind"]))
		if kind == "" {
			return nil, errors.New("faces 条目缺少面类型")
		}
		out = append(out, noteFaceContentInput{FaceID: strings.TrimSpace(asString(rec["faceId"])), Kind: kind, Content: asString(rec["content"])})
	}
	return out, nil
}

// saveNoteFaces 一次保存整篇笔记的所有面内容与笔记级元数据（Q24）。
// expectedVersion 为防覆盖保险丝：显式提供时必须与笔记当前版本一致才允许写入，不一致说明读取后
// 笔记已被其他修改更新，直接拒绝并回报当前版本；未提供时不启用保险丝（新建笔记的常规路径）。
// 写入成功后结果显式携带新版本标记。
// 提交的面内容全部写盘成功后再写 manifest、更新笔记索引并刷新派生索引，
// 不使用多面逐次保存，避免出现“部分面已保存”的中间状态。
func (svc *service) saveNoteFaces(scope string, raw json.RawMessage, expectedVersion *float64) (any, error) {
	input := map[string]any{}
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	if expectedVersion != nil {
		packageDir := strings.TrimSpace(asString(input["packageDir"]))
		manifest, err := svc.loadNoteManifest(scope, packageDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, coded(codeVersionConflict, "笔记版本不匹配：期望版本 %.0f，但目标笔记不存在", *expectedVersion)
			}
			return nil, err
		}
		if err := checkVersionConflict(noteVersionScope, expectedVersion, manifest.UpdatedAtMs); err != nil {
			return nil, err
		}
	}
	saved, err := svc.saveNoteFacesInput(scope, input)
	if err != nil {
		return nil, err
	}
	return attachSaveVersion(saved), nil
}

// saveNoteFacesInput 是保存逻辑的结构化入口：接受已解析的输入对象，供 RPC 入口与内部调用共用；
// 字段存在性语义（缺失沿用旧值、显式提供采用提交值）由调用方在输入对象中表达。
func (svc *service) saveNoteFacesInput(scope string, input map[string]any) (any, error) {
	if err := svc.ensureRoots(); err != nil {
		return nil, err
	}
	resolved, err := resolveNoteFaceInputs(input["faces"])
	if err != nil {
		return nil, err
	}
	target, err := svc.resolveNoteSaveTarget(scope, input)
	if err != nil {
		return nil, err
	}
	// 面身份守卫：已存在的面不允许改变类型，也不允许为同一面类型创建第二个面
	// （在产生磁盘副作用之前快速失败）。
	if err := validateResolvedFaceIdentity(target.existing, resolved); err != nil {
		return nil, err
	}
	manifest := buildNoteManifestForSave(target, input)
	if err := svc.ensureFaceKinds(scope, target.desiredDir, &manifest, faceKindsFromAny(input["faceKinds"]), len(target.existing.FaceOrder) == 0, manifest.UpdatedAtMs); err != nil {
		return nil, err
	}
	if target.rawTitle == "" && len(manifest.Faces) == 0 {
		return nil, errors.New("无面笔记至少需要一个标题")
	}
	manifest.Resources = resolveNoteResources(input, target.existing.Resources)
	// 面被写回即面更新（Q30）：提交的面按协议规范化内容，并在落盘后刷新面级时间戳。
	writes, err := buildPendingFaceWrites(&manifest, resolved, manifest.UpdatedAtMs)
	if err != nil {
		return nil, err
	}
	manifest = normalizeManifest(manifest)
	if err := validateUniqueFaceFiles(manifest); err != nil {
		return nil, err
	}
	return svc.persistNoteFaces(scope, target, manifest, writes)
}

// resolvedFaceInput 是已通过协议校验的提交面：插件、面 ID 与规范化内容。
type resolvedFaceInput struct {
	adapter faceplugin.Plugin
	faceID  string
	content string
}

// pendingFaceWrite 是待落盘的面：清单条目与已规范化的内容。
type pendingFaceWrite struct {
	face    noteFaceManifest
	content string
}

// resolveNoteFaceInputs 解析全部提交面的协议输入：任何未知面类型都在产生磁盘副作用之前快速失败。
func resolveNoteFaceInputs(raw any) ([]resolvedFaceInput, error) {
	submitted, err := faceContentsFromAny(raw)
	if err != nil {
		return nil, err
	}
	resolved := make([]resolvedFaceInput, 0, len(submitted))
	for _, item := range submitted {
		adapter, err := faceplugin.Require(item.Kind)
		if err != nil {
			return nil, coded(codeUnknownFaceKind, "未知笔记面类型：%s", item.Kind)
		}
		resolved = append(resolved, resolvedFaceInput{adapter: adapter, faceID: nonEmpty(item.FaceID, adapter.DefaultFaceID), content: adapter.NormalizeContent(item.Content)})
	}
	return resolved, nil
}

// noteSaveTarget 汇总一次保存的目标身份、目录与既有清单。
type noteSaveTarget struct {
	id         string
	rawTitle   string
	title      string
	currentDir string
	desiredDir string
	existing   noteManifest
}

// resolveNoteSaveTarget 解析保存目标并完成归属守卫与目录改名：提交目录内已有笔记时身份必须一致。
func (svc *service) resolveNoteSaveTarget(scope string, input map[string]any) (noteSaveTarget, error) {
	id := strings.TrimSpace(asString(input["id"]))
	if id == "" {
		id = noteID()
	}
	rawTitle := strings.TrimSpace(asString(input["title"]))
	target := noteSaveTarget{id: id, rawTitle: rawTitle, title: nonEmpty(rawTitle, "未命名"), currentDir: strings.TrimSpace(asString(input["packageDir"]))}
	desiredDir, err := notePackageDirForID(id)
	if err != nil {
		return noteSaveTarget{}, err
	}
	target.desiredDir = desiredDir

	if target.currentDir != "" {
		current, err := svc.loadNoteManifest(scope, target.currentDir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return noteSaveTarget{}, fmt.Errorf("读取笔记清单失败：%w", err)
		}
		if current.ID != "" && current.ID != id {
			return noteSaveTarget{}, fmt.Errorf("笔记目录归属不匹配：%s 属于笔记 %s", target.currentDir, current.ID)
		}
	}
	if target.currentDir != "" && filepath.ToSlash(target.currentDir) != desiredDir {
		if err := svc.renamePackageIfNeeded(scope, target.currentDir, desiredDir); err != nil {
			return noteSaveTarget{}, err
		}
	}

	existing, err := svc.loadNoteManifest(scope, desiredDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return noteSaveTarget{}, fmt.Errorf("读取笔记清单失败：%w", err)
	}
	if existing.ID != "" && existing.ID != id {
		return noteSaveTarget{}, fmt.Errorf("笔记目录归属不匹配：%s 属于笔记 %s", desiredDir, existing.ID)
	}
	// 目录改名已发生：立即同步笔记索引目录，缩短「磁盘已改名、索引未更新」的窗口。
	if existing.ID != "" && target.currentDir != "" && filepath.ToSlash(target.currentDir) != desiredDir {
		meta := noteMeta{ID: existing.ID, Title: existing.Title, Description: existing.Description, Tags: existing.Tags, Dir: desiredDir, CreatedAtMs: existing.CreatedAtMs, UpdatedAtMs: existing.UpdatedAtMs, Icon: existing.Icon}
		if err := svc.upsertNoteMeta(scope, meta); err != nil {
			// 索引更新失败：回滚目录改名，保持索引与磁盘一致。
			_ = svc.renamePackageIfNeeded(scope, desiredDir, target.currentDir)
			return noteSaveTarget{}, fmt.Errorf("更新笔记索引失败：%w", err)
		}
	}
	target.existing = existing
	return target, nil
}

// validateResolvedFaceIdentity 校验面身份：不允许改变既有面类型，也不允许同类型出现第二个面。
func validateResolvedFaceIdentity(existing noteManifest, resolved []resolvedFaceInput) error {
	for _, item := range resolved {
		if existingFace, ok := existing.Faces[item.faceID]; ok && strings.TrimSpace(existingFace.Kind) != "" && existingFace.Kind != item.adapter.Kind {
			return fmt.Errorf("面 %s 的类型不匹配：现有 %s，提交 %s", item.faceID, existingFace.Kind, item.adapter.Kind)
		}
		if existingID := faceIDForKind(existing.Faces, item.adapter.Kind); existingID != "" && existingID != item.faceID {
			return coded(codeDuplicateFaceKind, "面重名：每篇笔记每种面类型（%s）最多只能有一个面，当前已存在面 %s；如需添加不同视图请改用其他面类型", item.adapter.Kind, existingID)
		}
	}
	return nil
}

// buildNoteManifestForSave 汇总保存后的笔记清单骨架（面写入前的字段语义）。
func buildNoteManifestForSave(target noteSaveTarget, input map[string]any) noteManifest {
	existing := target.existing
	faces := existing.Faces
	if faces == nil {
		faces = map[string]noteFaceManifest{}
	}
	created := asFloat(input["createdAtMs"])
	if created <= 0 {
		created = existing.CreatedAtMs
	}
	if created <= 0 {
		created = nowMs()
	}
	updated := nowMs()
	// 字段保留语义：缺失则沿用旧值，显式提供（含空串）则采用提交值。
	description := existing.Description
	if raw, ok := input["description"]; ok {
		description = strings.TrimSpace(asString(raw))
	}
	return noteManifest{ID: target.id, Title: target.title, Description: description, Tags: tagsOrExisting(input["tags"], existing.Tags), CreatedAtMs: created, UpdatedAtMs: updated, FaceOrder: existing.FaceOrder, Faces: faces, Resources: nil, Icon: existing.Icon}
}

// resolveNoteResources 仅在提交值为合法列表时更新资源清单；缺失或类型非法一律保留旧值。
func resolveNoteResources(input map[string]any, existing []resourceRef) []resourceRef {
	raw, ok := input["resources"]
	if !ok {
		return existing
	}
	if _, isList := raw.([]any); !isList {
		return existing
	}
	return normalizeResources(raw)
}

// buildPendingFaceWrites 按面协议规范化提交内容并登记面级时间戳。
func buildPendingFaceWrites(manifest *noteManifest, resolved []resolvedFaceInput, updated float64) ([]pendingFaceWrite, error) {
	writes := make([]pendingFaceWrite, 0, len(resolved))
	for _, item := range resolved {
		existingFace := manifest.Faces[item.faceID]
		face, err := defaultFaceForKind(item.adapter.Kind, noteFaceManifest{ID: item.faceID, Title: existingFace.Title, File: existingFace.File, Settings: existingFace.Settings, Extra: existingFace.Extra})
		if err != nil {
			return nil, err
		}
		face.CreatedAtMs = nonZeroFloat(existingFace.CreatedAtMs, updated)
		face.UpdatedAtMs = updated
		manifest.Faces[face.ID] = face
		manifest.FaceOrder = appendIfMissing(manifest.FaceOrder, face.ID)
		writes = append(writes, pendingFaceWrite{face: face, content: item.content})
	}
	return writes, nil
}

// persistNoteFaces 以事务写入面文件与清单，成功后刷新笔记元数据与派生索引。
func (svc *service) persistNoteFaces(scope string, target noteSaveTarget, manifest noteManifest, writes []pendingFaceWrite) (any, error) {
	// 面内容写入为事务：任一失败恢复全部已写文件，清单写入失败同样回滚，不留半更新状态。
	fileWrites := make([]faceFileWrite, 0, len(writes))
	for _, write := range writes {
		fileWrites = append(fileWrites, faceFileWrite{RelPath: filepath.ToSlash(filepath.Join(target.desiredDir, write.face.File)), Content: write.content})
	}
	tx, err := svc.writeFaceFiles(scope, fileWrites)
	if err != nil {
		return nil, err
	}
	if err := svc.writeJSON(scope, filepath.ToSlash(filepath.Join(target.desiredDir, manifestFile)), manifest); err != nil {
		tx.rollback()
		return nil, err
	}
	meta := noteMeta{ID: manifest.ID, Title: manifest.Title, Description: manifest.Description, Tags: manifest.Tags, Dir: target.desiredDir, CreatedAtMs: manifest.CreatedAtMs, UpdatedAtMs: manifest.UpdatedAtMs, Icon: manifest.Icon}
	if err := svc.upsertNoteMeta(scope, meta); err != nil {
		return nil, err
	}
	refs, err := svc.refreshDerivedIndexesForNote(scope, target.desiredDir, manifest)
	if err != nil {
		return nil, err
	}
	return map[string]any{"meta": meta, "manifest": manifest, "refs": refs}, nil
}

// attachSaveVersion 把保存结果中的新版本标记显式附在结果上，供调用者下一次修改时作为期望版本回传。
func attachSaveVersion(saved any) any {
	if record, ok := saved.(map[string]any); ok {
		if manifest, ok := record["manifest"].(noteManifest); ok {
			record["version"] = manifest.UpdatedAtMs
		}
	}
	return saved
}

// saveNoteFaceOrder 保存笔记级面顺序（Q35 统一优先级机制的笔记级覆盖）。
// 只接受笔记内已存在的面，未列出的面由规范化逻辑补齐，任何面都不会因排序而丢失。
// expectedVersion 与保存接口共用同一防覆盖保险丝语义：不一致时拒绝写入并回报当前版本；
// 写入成功后结果显式携带新版本标记。
func (svc *service) saveNoteFaceOrder(scope string, packageDir string, faceOrder []string, expectedVersion *float64) (any, error) {
	manifest, err := svc.loadNoteManifest(scope, packageDir)
	if err != nil {
		return nil, err
	}
	if err := checkVersionConflict(noteVersionScope, expectedVersion, manifest.UpdatedAtMs); err != nil {
		return nil, err
	}
	if err := validateFaceOrderIDs(manifest, faceOrder); err != nil {
		return nil, err
	}
	manifest.FaceOrder = faceOrder
	manifest.UpdatedAtMs = nowMs()
	manifest = normalizeManifest(manifest)
	if err := svc.writeJSON(scope, filepath.ToSlash(filepath.Join(packageDir, manifestFile)), manifest); err != nil {
		return nil, err
	}
	meta := noteMeta{ID: manifest.ID, Title: manifest.Title, Description: manifest.Description, Tags: manifest.Tags, Dir: filepath.ToSlash(packageDir), CreatedAtMs: manifest.CreatedAtMs, UpdatedAtMs: manifest.UpdatedAtMs, Icon: manifest.Icon}
	if err := svc.upsertNoteMeta(scope, meta); err != nil {
		return nil, err
	}
	return attachSaveVersion(map[string]any{"meta": meta, "manifest": manifest}), nil
}

// saveNoteFaceSettings 以补丁语义更新笔记级面设置：
// 补丁中值为 null 表示删除该字段，其余字段与既有设置合并后按面协议规范化。
// 这是笔记包内面设置的唯一写入通道，优先级解析由前端统一机制负责。
// expectedVersion 与保存接口共用同一防覆盖保险丝语义：不一致时拒绝写入并回报当前版本；
// 写入成功后结果显式携带新版本标记。
func (svc *service) saveNoteFaceSettings(scope string, packageDir string, faceID string, rawSettings json.RawMessage, expectedVersion *float64) (any, error) {
	manifest, err := svc.loadNoteManifest(scope, packageDir)
	if err != nil {
		return nil, err
	}
	if err := checkVersionConflict(noteVersionScope, expectedVersion, manifest.UpdatedAtMs); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(faceID)
	face, ok := manifest.Faces[id]
	if !ok {
		return nil, errors.New("笔记面不存在")
	}
	patch := map[string]any{}
	if len(rawSettings) > 0 && string(rawSettings) != "null" {
		rawPatch := map[string]any{}
		if err := json.Unmarshal(rawSettings, &rawPatch); err != nil {
			return nil, err
		}
		// 键统一修剪空白后再校验与合并：校验与生效使用同一份归一后的补丁。
		for key, value := range rawPatch {
			if key = strings.TrimSpace(key); key != "" {
				patch[key] = value
			}
		}
	}
	adapter, err := faceplugin.Require(face.Kind)
	if err != nil {
		return nil, coded(codeUnknownFaceKind, "未知笔记面类型：%s", face.Kind)
	}
	// 补丁先按面协议声明校验：未知键、类型不符、枚举非法、数值越界各自给出准确原因，
	// 绝不把「写了但没生效」当作成功。
	if err := validateFaceSettingsPatch(adapter, patch); err != nil {
		return nil, err
	}
	settings := map[string]any{}
	for key, value := range face.Settings {
		settings[key] = value
	}
	for key, value := range patch {
		if value == nil {
			delete(settings, key)
			continue
		}
		settings[key] = value
	}
	normalized := adapter.NormalizeSettings(settings)
	// 空操作短路：规范化结果与现有设置一致时不写盘、不推进版本，
	// 让空补丁与重复提交成为真无副作用；设置回显照常给出，可用于探读当前设置。
	if faceSettingsEqual(face.Settings, normalized) {
		meta := noteMeta{ID: manifest.ID, Title: manifest.Title, Description: manifest.Description, Tags: manifest.Tags, Dir: filepath.ToSlash(packageDir), CreatedAtMs: manifest.CreatedAtMs, UpdatedAtMs: manifest.UpdatedAtMs, Icon: manifest.Icon}
		return map[string]any{"meta": meta, "manifest": manifest, "version": manifest.UpdatedAtMs, "changed": false}, nil
	}
	updated := nowMs()
	face.Settings = normalized
	face.UpdatedAtMs = updated
	face.CreatedAtMs = nonZeroFloat(face.CreatedAtMs, manifest.CreatedAtMs)
	manifest.Faces[id] = face
	manifest.UpdatedAtMs = updated
	manifest = normalizeManifest(manifest)
	if err := svc.writeJSON(scope, filepath.ToSlash(filepath.Join(packageDir, manifestFile)), manifest); err != nil {
		return nil, err
	}
	meta := noteMeta{ID: manifest.ID, Title: manifest.Title, Description: manifest.Description, Tags: manifest.Tags, Dir: filepath.ToSlash(packageDir), CreatedAtMs: manifest.CreatedAtMs, UpdatedAtMs: manifest.UpdatedAtMs, Icon: manifest.Icon}
	if err := svc.upsertNoteMeta(scope, meta); err != nil {
		return nil, err
	}
	return attachSaveVersion(map[string]any{"meta": meta, "manifest": manifest, "changed": true}), nil
}

// faceSettingsEqual 判断两份面设置是否逐项相等：map 经 JSON 序列化后比较（键有序）。
func faceSettingsEqual(left map[string]any, right map[string]any) bool {
	if len(left) == 0 && len(right) == 0 {
		return true
	}
	if len(left) != len(right) {
		return false
	}
	leftRaw, err := json.Marshal(left)
	if err != nil {
		return false
	}
	rightRaw, err := json.Marshal(right)
	if err != nil {
		return false
	}
	return string(leftRaw) == string(rightRaw)
}

// validateUniqueFaceFiles 校验笔记内所有面的落盘文件名唯一，防止两个面互写同一文件。
// 同一面类型重复创建是触发重名的主因，因此错误以领域语义给出（每种面类型最多一个面），
// 不把底层磁盘文件名暴露给调用方；两个不同类型共用存储位置同样按面身份冲突报告。
func validateUniqueFaceFiles(manifest noteManifest) error {
	seen := map[string]string{}
	for faceID, face := range manifest.Faces {
		file := strings.TrimSpace(face.File)
		if file == "" {
			continue
		}
		owner, exists := seen[file]
		if !exists {
			seen[file] = faceID
			continue
		}
		if owner == faceID {
			continue
		}
		ownerFace := manifest.Faces[owner]
		if ownerFace.Kind == face.Kind {
			return coded(codeDuplicateFaceKind, "面重名：每篇笔记每种面类型（%s）最多只能有一个面，当前已存在面 %s；如需添加不同视图请改用其他面类型", face.Kind, owner)
		}
		return coded(codeDuplicateFaceKind, "面重名：面 %s（%s）与面 %s（%s）使用了同一个存储位置；每篇笔记每种面类型最多只能有一个面", owner, ownerFace.Kind, faceID, face.Kind)
	}
	return nil
}
