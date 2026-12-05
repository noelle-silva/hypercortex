package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// runCreateFavoriteFolder 建夹：在指定收藏夹（缺省为根）下新建一个子收藏夹。
func runCreateFavoriteFolder(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionCreateFavoriteFolder)
	if err != nil {
		return failure("open hyp session", err, ActionCreateFavoriteFolder, "", nil)
	}
	title, err := stringArg(input, "title", true)
	if err != nil {
		return s.fail("parse create_favorite_folder request", err, nil)
	}
	folderDescription, err := stringArg(input, "folderDescription", false)
	if err != nil {
		return s.fail("parse create_favorite_folder request", err, nil)
	}
	parentID, err := stringArg(input, "folderId", false)
	if err != nil {
		return s.fail("parse create_favorite_folder request", err, nil)
	}
	expectedVersion, err := favoriteExpectedVersionArg(input)
	if err != nil {
		return s.fail("parse create_favorite_folder request", err, nil)
	}

	params := map[string]any{"title": title}
	setString(params, "description", folderDescription)
	setString(params, "parentId", parentID)
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.favorites.createFolder", params)
	if err != nil {
		return s.fail("create favorite folder", err, nil)
	}
	result, err := decodeFavoriteWriteResult(raw)
	if err != nil {
		return s.fail("decode create favorite folder result", err, nil)
	}
	facts := []resultFact{
		textFact("folderId", result.FolderID),
		textFact("parentId", result.ParentID),
		numberFact("version", result.Version),
	}
	metadata := map[string]any{"folderId": result.FolderID, "parentId": result.ParentID, "version": int64(result.Version)}
	return s.succeed(ActionCreateFavoriteFolder, renderFavoriteWrite("新建收藏夹", result), facts, metadata)
}

// runUpdateFavoriteFolder 改夹：更新收藏夹的标题与说明（只提交要改的字段）。
func runUpdateFavoriteFolder(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionUpdateFavoriteFolder)
	if err != nil {
		return failure("open hyp session", err, ActionUpdateFavoriteFolder, "", nil)
	}
	folderID, err := stringArg(input, "folderId", true)
	if err != nil {
		return s.fail("parse update_favorite_folder request", err, nil)
	}
	patch := map[string]any{}
	if _, ok := argumentValue(input, "title"); ok {
		title, err := stringArg(input, "title", false)
		if err != nil {
			return s.fail("parse update_favorite_folder request", err, nil)
		}
		patch["title"] = title
	}
	if _, ok := argumentValue(input, "folderDescription"); ok {
		folderDescription, err := stringArg(input, "folderDescription", false)
		if err != nil {
			return s.fail("parse update_favorite_folder request", err, nil)
		}
		patch["description"] = folderDescription
	}
	if len(patch) == 0 {
		return s.fail("parse update_favorite_folder request", fmt.Errorf("at least one of title, folderDescription is required"), nil)
	}
	expectedVersion, err := favoriteExpectedVersionArg(input)
	if err != nil {
		return s.fail("parse update_favorite_folder request", err, nil)
	}

	params := map[string]any{"folderId": folderID, "patch": patch}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.favorites.updateFolder", params)
	if err != nil {
		return s.fail("update favorite folder", err, map[string]any{"folderId": folderID})
	}
	result, err := decodeFavoriteWriteResult(raw)
	if err != nil {
		return s.fail("decode update favorite folder result", err, nil)
	}
	changed := result.Changed == nil || *result.Changed
	facts := []resultFact{
		textFact("folderId", result.FolderID),
		numberFact("version", result.Version),
		textFact("changed", boolText(changed)),
	}
	metadata := map[string]any{"folderId": result.FolderID, "version": int64(result.Version), "changed": changed}
	return s.succeed(ActionUpdateFavoriteFolder, renderFavoriteWrite("修改收藏夹", result), facts, metadata)
}

// runAddFavoriteItem 放入：把笔记、附件或子收藏夹收进指定收藏夹。
func runAddFavoriteItem(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionAddFavoriteItem)
	if err != nil {
		return failure("open hyp session", err, ActionAddFavoriteItem, "", nil)
	}
	folderID, err := stringArg(input, "folderId", true)
	if err != nil {
		return s.fail("parse add_favorite_item request", err, nil)
	}
	kind, err := favoriteItemKindArg(input)
	if err != nil {
		return s.fail("parse add_favorite_item request", err, nil)
	}
	targetID, err := stringArg(input, "targetId", true)
	if err != nil {
		return s.fail("parse add_favorite_item request", err, nil)
	}
	expectedVersion, err := favoriteExpectedVersionArg(input)
	if err != nil {
		return s.fail("parse add_favorite_item request", err, nil)
	}

	params := map[string]any{"folderId": folderID, "kind": kind, "targetId": targetID}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.favorites.addItem", params)
	if err != nil {
		return s.fail("add favorite item", err, map[string]any{"folderId": folderID, "kind": kind, "targetId": targetID})
	}
	result, err := decodeFavoriteWriteResult(raw)
	if err != nil {
		return s.fail("decode add favorite item result", err, nil)
	}
	resolvedTargetID := favoriteResolvedTargetID(result, kind, targetID)
	facts := []resultFact{
		textFact("folderId", result.FolderID),
		textFact("kind", kind),
		textFact("targetId", resolvedTargetID),
		numberFact("version", result.Version),
	}
	metadata := map[string]any{"folderId": result.FolderID, "kind": kind, "targetId": resolvedTargetID, "version": int64(result.Version)}
	if kind == "asset" {
		metadata["resolvedTargetId"] = resolvedTargetID
	}
	if result.RefID != "" {
		metadata["refId"] = result.RefID
	}
	return s.succeed(ActionAddFavoriteItem, renderFavoriteItemWrite("放入收藏夹", result, kind, targetID, resolvedTargetID), facts, metadata)
}

// runRemoveFavoriteItem 移出：把条目从收藏夹中摘除（不动被收藏的对象本身）。
func runRemoveFavoriteItem(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionRemoveFavoriteItem)
	if err != nil {
		return failure("open hyp session", err, ActionRemoveFavoriteItem, "", nil)
	}
	folderID, err := stringArg(input, "folderId", true)
	if err != nil {
		return s.fail("parse remove_favorite_item request", err, nil)
	}
	kind, err := favoriteItemKindArg(input)
	if err != nil {
		return s.fail("parse remove_favorite_item request", err, nil)
	}
	targetID, err := stringArg(input, "targetId", true)
	if err != nil {
		return s.fail("parse remove_favorite_item request", err, nil)
	}
	expectedVersion, err := favoriteExpectedVersionArg(input)
	if err != nil {
		return s.fail("parse remove_favorite_item request", err, nil)
	}

	params := map[string]any{"folderId": folderID, "kind": kind, "targetId": targetID}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.favorites.removeItem", params)
	if err != nil {
		return s.fail("remove favorite item", err, map[string]any{"folderId": folderID, "kind": kind, "targetId": targetID})
	}
	result, err := decodeFavoriteWriteResult(raw)
	if err != nil {
		return s.fail("decode remove favorite item result", err, nil)
	}
	resolvedTargetID := favoriteResolvedTargetID(result, kind, targetID)
	facts := []resultFact{
		textFact("folderId", result.FolderID),
		textFact("kind", kind),
		textFact("targetId", resolvedTargetID),
		numberFact("version", result.Version),
	}
	metadata := map[string]any{"folderId": result.FolderID, "kind": kind, "targetId": resolvedTargetID, "version": int64(result.Version)}
	if kind == "asset" {
		metadata["resolvedTargetId"] = resolvedTargetID
	}
	return s.succeed(ActionRemoveFavoriteItem, renderFavoriteItemWrite("移出收藏夹", result, kind, targetID, resolvedTargetID), facts, metadata)
}

// runMoveFavoriteItem 挪夹：把条目从一个收藏夹移到另一个收藏夹。
func runMoveFavoriteItem(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionMoveFavoriteItem)
	if err != nil {
		return failure("open hyp session", err, ActionMoveFavoriteItem, "", nil)
	}
	fromFolderID, err := stringArg(input, "fromFolderId", true)
	if err != nil {
		return s.fail("parse move_favorite_item request", err, nil)
	}
	toFolderID, err := stringArg(input, "toFolderId", true)
	if err != nil {
		return s.fail("parse move_favorite_item request", err, nil)
	}
	kind, err := favoriteItemKindArg(input)
	if err != nil {
		return s.fail("parse move_favorite_item request", err, nil)
	}
	targetID, err := stringArg(input, "targetId", true)
	if err != nil {
		return s.fail("parse move_favorite_item request", err, nil)
	}
	expectedVersion, err := favoriteExpectedVersionArg(input)
	if err != nil {
		return s.fail("parse move_favorite_item request", err, nil)
	}

	params := map[string]any{"fromFolderId": fromFolderID, "toFolderId": toFolderID, "kind": kind, "targetId": targetID}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.favorites.moveItem", params)
	if err != nil {
		return s.fail("move favorite item", err, map[string]any{"fromFolderId": fromFolderID, "toFolderId": toFolderID})
	}
	result, err := decodeFavoriteWriteResult(raw)
	if err != nil {
		return s.fail("decode move favorite item result", err, nil)
	}
	resolvedTargetID := favoriteResolvedTargetID(result, kind, targetID)
	facts := []resultFact{
		textFact("fromFolderId", result.FromFolderID),
		textFact("toFolderId", result.ToFolderID),
		textFact("kind", kind),
		textFact("targetId", resolvedTargetID),
		numberFact("version", result.Version),
	}
	metadata := map[string]any{"fromFolderId": result.FromFolderID, "toFolderId": result.ToFolderID, "kind": kind, "targetId": resolvedTargetID, "version": int64(result.Version)}
	if kind == "asset" {
		metadata["resolvedTargetId"] = resolvedTargetID
	}
	if result.RefID != "" {
		metadata["refId"] = result.RefID
	}
	return s.succeed(ActionMoveFavoriteItem, renderFavoriteMove(result, kind, targetID, resolvedTargetID), facts, metadata)
}

// favoriteExpectedVersionArg 读取乐观锁版本：显式传入时必须为正整数；
// 绝不因 setNumber 忽略 0 而让调用方误以为乐观锁生效。
func favoriteExpectedVersionArg(input ExecutionInput) (float64, error) {
	version, err := numberArg(input, "expectedVersion")
	if err != nil {
		return 0, err
	}
	if _, provided := argumentValue(input, "expectedVersion"); provided && version <= 0 {
		return 0, coded(codeAssetsFavInvalidArgument, "argument \"expectedVersion\" must be a positive integer")
	}
	return version, nil
}

// favoriteItemKindArg 读取收藏条目类型：只接受 note / asset / folder。
func favoriteItemKindArg(input ExecutionInput) (string, error) {
	kind, err := stringArg(input, "kind", true)
	if err != nil {
		return "", err
	}
	switch kind {
	case "note", "asset", "folder":
		return kind, nil
	default:
		return "", fmt.Errorf("argument \"kind\" must be one of note, asset, folder")
	}
}

// favoriteResolvedTargetID 取后端归一后的收藏目标标识：
// 附件裸 hash 由后端补全为 <hash>.<ext>，这里以它作为入库身份展示与回传；
// 旧后端不返回该字段时回落到调用方提交值，保持完全向后兼容。
func favoriteResolvedTargetID(result favoriteWriteResult, kind string, submitted string) string {
	if kind == "asset" {
		if resolved := strings.TrimSpace(result.ResolvedTargetID); resolved != "" {
			return resolved
		}
	}
	return submitted
}

func decodeFavoriteWriteResult(raw json.RawMessage) (favoriteWriteResult, error) {
	result := favoriteWriteResult{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return favoriteWriteResult{}, err
	}
	return result, nil
}

// renderFavoriteWrite 渲染收藏夹写入结果的公共头部。
func renderFavoriteWrite(heading string, result favoriteWriteResult) string {
	var builder strings.Builder
	builder.WriteString("## " + heading + "\n\n")
	if result.FolderID != "" {
		fmt.Fprintf(&builder, "- 收藏夹：%s\n", result.FolderID)
	}
	if result.ParentID != "" {
		fmt.Fprintf(&builder, "- 上级收藏夹：%s\n", result.ParentID)
	}
	if result.Changed != nil && !*result.Changed {
		builder.WriteString("- 结果：与提交值一致，未发生变化\n")
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(result.Version)))
	return builder.String()
}

// favoriteTargetLines 渲染条目目标：首行是实际入库的规范标识（与后端存储一致）；
// 提交标识与规范标识不同（如附件裸 hash 被补全扩展名）时额外标注归一结果。
func favoriteTargetLines(kind string, submittedTargetID string, resolvedTargetID string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "- 条目：%s %s\n", kind, resolvedTargetID)
	if resolvedTargetID != submittedTargetID {
		fmt.Fprintf(&builder, "- 提交标识：%s（已归一为 %s，与入库身份一致）\n", submittedTargetID, resolvedTargetID)
	}
	return builder.String()
}

// renderFavoriteItemWrite 渲染条目放入 / 移出结果。
// refId 只是收藏记录自身的标识：remove / move 必须以「类型 + 目标标识」寻址，
// 绝不能拿它当 target-id 使用，因此在这里显式标注。
func renderFavoriteItemWrite(heading string, result favoriteWriteResult, kind string, submittedTargetID string, resolvedTargetID string) string {
	var builder strings.Builder
	builder.WriteString("## " + heading + "\n\n")
	fmt.Fprintf(&builder, "- 收藏夹：%s\n", result.FolderID)
	builder.WriteString(favoriteTargetLines(kind, submittedTargetID, resolvedTargetID))
	if result.RefID != "" {
		fmt.Fprintf(&builder, "- 收藏记录 id（refId，仅展示）：%s\n", result.RefID)
		fmt.Fprintf(&builder, "  （remove / move 请用 --kind %s --target-id %s，不要使用 refId）\n", kind, resolvedTargetID)
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(result.Version)))
	return builder.String()
}

// renderFavoriteMove 渲染条目挪夹结果。
func renderFavoriteMove(result favoriteWriteResult, kind string, submittedTargetID string, resolvedTargetID string) string {
	var builder strings.Builder
	builder.WriteString("## 移动收藏条目\n\n")
	fmt.Fprintf(&builder, "- 来源收藏夹：%s\n", result.FromFolderID)
	fmt.Fprintf(&builder, "- 目标收藏夹：%s\n", result.ToFolderID)
	builder.WriteString(favoriteTargetLines(kind, submittedTargetID, resolvedTargetID))
	if result.RefID != "" {
		fmt.Fprintf(&builder, "- 收藏记录 id（refId，仅展示）：%s\n", result.RefID)
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(result.Version)))
	return builder.String()
}
