package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"fast-window-hypercortex-backend/faceplugin"
	"fast-window-hypercortex-backend/guides"
)

// dispatch 按方法名分派 RPC：上传任务拥有独立生命周期，先于服务锁处理；
// 其余方法按领域前缀路由到各自的原子分派函数，避免单一巨型 switch 持续膨胀。
func (svc *service) dispatch(method string, params json.RawMessage) (any, error) {
	if result, handled, err := svc.dispatchAssetUploadTask(method, params); handled {
		return result, err
	}

	svc.mu.Lock()
	defer svc.mu.Unlock()

	switch {
	case strings.HasPrefix(method, "hypercortex.changes."), strings.HasPrefix(method, "hypercortex.metadata."):
		return svc.dispatchState(method, params)
	case strings.HasPrefix(method, "hypercortex.favorites."):
		return svc.dispatchFavorites(method, params)
	case strings.HasPrefix(method, "hypercortex.repos."), strings.HasPrefix(method, "hypercortex.repoState."):
		return svc.dispatchRepos(method, params)
	case strings.HasPrefix(method, "hypercortex.notes."):
		return svc.dispatchNotes(method, params)
	case strings.HasPrefix(method, "hypercortex.icons."):
		return svc.dispatchIcons(method, params)
	case strings.HasPrefix(method, "hypercortex.assets."):
		return svc.dispatchAssets(method, params)
	case strings.HasPrefix(method, "hypercortex.refs."):
		return svc.dispatchRefs(method, params)
	case strings.HasPrefix(method, "hypercortex.search."):
		return svc.dispatchSearch(method, params)
	case strings.HasPrefix(method, "hypercortex.trash."):
		return svc.dispatchTrash(method, params)
	case strings.HasPrefix(method, "hypercortex.access."):
		return svc.dispatchAccess(method, params)
	case strings.HasPrefix(method, "hypercortex.guides."), strings.HasPrefix(method, "hypercortex.host."):
		return svc.dispatchGuidesAndHost(method, params)
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchState 处理应用设置域的状态读写。
func (svc *service) dispatchState(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.changes.revision":
		return map[string]any{"revision": svc.changes.revision(requireScope(params))}, nil
	case "hypercortex.metadata.tryLoad":
		return svc.tryLoadJSON("data", metadataFile)
	case "hypercortex.metadata.ensure":
		return svc.ensureJSON("data", metadataFile, map[string]any{"version": 1})
	case "hypercortex.metadata.save":
		payload := map[string]json.RawMessage{}
		_ = json.Unmarshal(params, &payload)
		return nil, svc.writeRawJSON("data", metadataFile, payload["meta"])
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchFavorites 处理收藏夹的读写动作。
func (svc *service) dispatchFavorites(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.favorites.tryLoad":
		scope := requireScope(params)
		doc, changed, err := svc.tryLoadFavorites(scope)
		if err != nil || doc.Version != 1 {
			return nil, err
		}
		if changed {
			version, err := svc.saveFavoritesDoc(scope, doc)
			if err != nil {
				return nil, err
			}
			// 规范化落盘已刷新版本标记：返回值必须与磁盘一致，供调用者写回时对暗号。
			doc.UpdatedAtMs = version
		}
		return doc, nil
	case "hypercortex.favorites.ensure":
		return svc.ensureFavorites(requireScope(params))
	case "hypercortex.favorites.createFolder":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.createFavoriteFolder(requireScope(params), stringField(params, "parentId"), stringField(params, "title"), stringField(params, "description"), optionalStringField(params, "id"), expectedVersion)
	case "hypercortex.favorites.updateFolder":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.updateFavoriteFolder(requireScope(params), stringField(params, "folderId"), rawField(params, "patch"), expectedVersion)
	case "hypercortex.favorites.addItem":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.addFavoriteItem(requireScope(params), stringField(params, "folderId"), stringField(params, "kind"), stringField(params, "targetId"), expectedVersion)
	case "hypercortex.favorites.removeItem":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.removeFavoriteItem(requireScope(params), stringField(params, "folderId"), stringField(params, "kind"), stringField(params, "targetId"), expectedVersion)
	case "hypercortex.favorites.moveItem":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.moveFavoriteItem(requireScope(params), stringField(params, "fromFolderId"), stringField(params, "toFolderId"), stringField(params, "kind"), stringField(params, "targetId"), expectedVersion)
	case "hypercortex.favorites.reorderItems":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.reorderFavoriteItems(requireScope(params), stringField(params, "folderId"), favoriteRefIdentitiesField(params, "orderedRefs"), expectedVersion)
	case "hypercortex.favorites.updateItemLayout":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.updateFavoriteItemLayout(requireScope(params), stringField(params, "folderId"), stringField(params, "kind"), stringField(params, "targetId"), normalizeFavoriteLayout(rawField(params, "layout")), expectedVersion)
	case "hypercortex.favorites.deleteFolder":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.deleteFavoriteFolder(requireScope(params), stringField(params, "folderId"), expectedVersion)
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchRepos 处理仓库池与仓库状态的读写动作。
func (svc *service) dispatchRepos(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.repos.list":
		return svc.listRepos()
	case "hypercortex.repos.create":
		return svc.createRepo(stringField(params, "title"))
	case "hypercortex.repos.activate":
		return svc.activateRepo(stringField(params, "repoId"))
	case "hypercortex.repos.rename":
		return svc.renameRepo(stringField(params, "repoId"), stringField(params, "title"))
	case "hypercortex.repos.delete":
		return nil, svc.deleteRepo(stringField(params, "repoId"))
	case "hypercortex.repos.listDeleted":
		return svc.listDeletedRepos()
	case "hypercortex.repos.restore":
		return svc.restoreRepo(stringField(params, "repoId"))
	case "hypercortex.repos.purge":
		return nil, svc.purgeDeletedRepo(stringField(params, "repoId"))
	case "hypercortex.repoState.tryLoad":
		return svc.tryLoadJSON(requireScope(params), repoStateFile)
	case "hypercortex.repoState.ensure":
		return svc.ensureJSON(requireScope(params), repoStateFile, map[string]any{"version": 1})
	case "hypercortex.repoState.save":
		payload := map[string]json.RawMessage{}
		_ = json.Unmarshal(params, &payload)
		return nil, svc.writeRawJSON(requireScope(params), repoStateFile, payload["state"])
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchNotes 处理笔记、面与版本快照的读写动作。
func (svc *service) dispatchNotes(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.notes.loadIndex":
		return svc.loadNoteIndex(requireScope(params))
	case "hypercortex.notes.rebuildIndex":
		return svc.rebuildNoteIndex(requireScope(params))
	case "hypercortex.notes.listFacePlugins":
		return faceplugin.ListDeclarations(), nil
	case "hypercortex.notes.create":
		return svc.createNote(requireScope(params), rawField(params, "input"))
	case "hypercortex.notes.loadManifest":
		return svc.loadNoteManifest(requireScope(params), stringField(params, "packageDir"))
	case "hypercortex.notes.tryReadManifest":
		manifest, err := svc.loadNoteManifest(requireScope(params), stringField(params, "packageDir"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			// 清单损坏或不可读时快速失败，不以「不存在」掩盖真实错误。
			return nil, err
		}
		return manifest, nil
	case "hypercortex.notes.loadFace":
		return svc.loadNoteFace(requireScope(params), stringField(params, "packageDir"), stringField(params, "faceId"))
	case "hypercortex.notes.saveFaces":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.saveNoteFaces(requireScope(params), rawField(params, "input"), expectedVersion)
	case "hypercortex.notes.updateMetadata":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.updateNoteMetadata(requireScope(params), stringField(params, "packageDir"), rawField(params, "metadata"), expectedVersion)
	case "hypercortex.notes.patchFace":
		return svc.dispatchNotePatchFace(params)
	case "hypercortex.notes.saveFaceOrder":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.saveNoteFaceOrder(requireScope(params), stringField(params, "packageDir"), stringSliceField(params, "faceOrder"), expectedVersion)
	case "hypercortex.notes.deleteFace":
		return svc.deleteNoteFace(requireScope(params), stringField(params, "packageDir"), stringField(params, "faceId"), optionalStringField(params, "mode"))
	case "hypercortex.notes.saveFaceSettings":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.saveNoteFaceSettings(requireScope(params), stringField(params, "packageDir"), stringField(params, "faceId"), rawField(params, "settings"), expectedVersion)
	case "hypercortex.notes.versions.publish":
		return svc.publishNoteVersion(requireScope(params), stringField(params, "packageDir"), stringField(params, "commitName"))
	case "hypercortex.notes.versions.list":
		return svc.listNoteVersions(requireScope(params), stringField(params, "packageDir"))
	case "hypercortex.notes.versions.load":
		return svc.loadNoteVersion(requireScope(params), stringField(params, "packageDir"), stringField(params, "versionId"))
	case "hypercortex.notes.versions.restore":
		return svc.restoreNoteVersion(requireScope(params), stringField(params, "packageDir"), stringField(params, "versionId"))
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchNotePatchFace 处理面精确改字：批量补丁与单段替换共用版本保险丝。
func (svc *service) dispatchNotePatchFace(params json.RawMessage) (any, error) {
	expectedVersion, err := optionalVersionField(params, "expectedVersion")
	if err != nil {
		return nil, err
	}
	edits, hasEdits, err := facePatchEditsField(params)
	if err != nil {
		return nil, err
	}
	if hasEdits {
		return svc.patchNoteFaceEdits(
			requireScope(params),
			stringField(params, "packageDir"),
			stringField(params, "faceId"),
			edits,
			expectedVersion,
		)
	}
	return svc.patchNoteFace(
		requireScope(params),
		stringField(params, "packageDir"),
		stringField(params, "faceId"),
		rawStringField(params, "oldString"),
		rawStringField(params, "newString"),
		boolField(params, "replaceAll"),
		expectedVersion,
	)
}

// dispatchIcons 处理笔记、收藏夹与附件的图标动作。
func (svc *service) dispatchIcons(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.icons.updateNote":
		expectedVersion, err := optionalVersionField(params, "expectedVersion")
		if err != nil {
			return nil, err
		}
		return svc.updateNoteIcon(requireScope(params), params, expectedVersion)
	case "hypercortex.icons.updateFolder":
		return svc.updateFolderIcon(requireScope(params), params)
	case "hypercortex.icons.updateAsset":
		return svc.updateAssetIcon(requireScope(params), params)
	case "hypercortex.icons.readImage":
		return svc.readEntityIconImage(requireScope(params), params)
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchAssets 处理附件池的查询、缩略图与元数据动作。
func (svc *service) dispatchAssets(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.assets.ensureIndex":
		return svc.ensureAssetIndex(requireScope(params))
	case "hypercortex.assets.list":
		return svc.listAssets(requireScope(params))
	case "hypercortex.assets.listPage":
		return svc.listAssetsPageEnvelope(requireScope(params), intField(params, "limit"), intField(params, "offset"))
	case "hypercortex.assets.readDataUrl":
		return svc.readAssetDataURL(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"))
	case "hypercortex.assets.delete":
		return nil, svc.deleteAsset(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"))
	case "hypercortex.assets.updateMetadata":
		return svc.updateAssetUserMetadata(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"), rawField(params, "metadata"))
	case "hypercortex.assets.getThumbnail":
		return svc.getAssetThumbnail(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"), intField(params, "width"), intField(params, "height"), false)
	case "hypercortex.assets.rebuildThumbnail":
		return svc.rebuildAssetThumbnail(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"), intField(params, "width"), intField(params, "height"))
	case "hypercortex.assets.rebuildAllThumbnails":
		return svc.rebuildAllThumbnails(requireScope(params), intField(params, "width"), intField(params, "height"))
	case "hypercortex.assets.getVideoThumbnail":
		result, err := svc.getAssetThumbnailByRelPath(requireScope(params), stringField(params, "path"), intField(params, "width"), intField(params, "height"), false)
		if err != nil {
			return nil, err
		}
		return result.DataURL, nil
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchRefs 处理引用索引与引用关系查询。
func (svc *service) dispatchRefs(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.refs.loadIndex":
		return svc.loadRefIndex(requireScope(params))
	case "hypercortex.refs.queryRelations":
		radius, present, err := optionalPositiveIntField(params, "radius")
		if err != nil {
			return nil, err
		}
		if !present {
			// 缺省不传：交给关系查询按默认半径（1 跳）处理。
			radius = 0
		}
		return svc.queryRefRelations(requireScope(params), stringField(params, "noteId"), radius, stringField(params, "direction"))
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchSearch 处理笔记与附件搜索。
func (svc *service) dispatchSearch(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.search.options":
		return buildSearchCatalog(), nil
	case "hypercortex.search.query":
		return svc.queryNoteSearch(noteSearchQuery{
			Scope:         requireScope(params),
			Query:         stringField(params, "query"),
			Fields:        stringSliceField(params, "fields"),
			FaceKinds:     stringSliceField(params, "faceKinds"),
			FolderID:      stringField(params, "folderId"),
			UpdatedFromMs: numberField(params, "updatedFromMs"),
			UpdatedToMs:   numberField(params, "updatedToMs"),
			Limit:         intField(params, "limit"),
			Offset:        intField(params, "offset"),
		})
	case "hypercortex.search.queryAssets":
		return svc.queryAssetSearch(assetSearchQuery{
			Scope:         requireScope(params),
			Query:         stringField(params, "query"),
			Fields:        stringSliceField(params, "fields"),
			Kind:          stringField(params, "kind"),
			SizeFrom:      numberField(params, "sizeFrom"),
			SizeTo:        numberField(params, "sizeTo"),
			UpdatedFromMs: numberField(params, "updatedFromMs"),
			UpdatedToMs:   numberField(params, "updatedToMs"),
			Limit:         intField(params, "limit"),
			Offset:        intField(params, "offset"),
		})
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchTrash 处理回收站的移入、恢复与永久删除。
func (svc *service) dispatchTrash(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.trash.list":
		return svc.listTrash(requireScope(params))
	case "hypercortex.trash.moveNote":
		return svc.moveNoteToTrash(requireScope(params), rawField(params, "note"), rawField(params, "refs"))
	case "hypercortex.trash.moveAsset":
		return svc.moveAssetToTrash(requireScope(params), stringField(params, "assetId"), optionalStringField(params, "ext"), rawField(params, "refs"))
	case "hypercortex.trash.moveFolder":
		return svc.moveFolderToTrash(requireScope(params), rawField(params, "folder"))
	case "hypercortex.trash.permanentlyDeleteNoteDir":
		return nil, svc.permanentlyDeleteNoteDir(requireScope(params), stringField(params, "noteId"), stringField(params, "dir"))
	case "hypercortex.trash.permanentlyDeleteItem":
		return nil, svc.permanentlyDeleteTrashItem(requireScope(params), rawField(params, "item"))
	case "hypercortex.trash.restore":
		return svc.restoreTrashItem(requireScope(params), rawField(params, "item"))
	case "hypercortex.trash.maybeAutoCleanup":
		return svc.maybeAutoCleanupTrash(requireScope(params), numberField(params, "days"))
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchAccess 处理外部访问密钥与端口配置。
func (svc *service) dispatchAccess(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.access.load":
		return svc.loadExternalAccess()
	case "hypercortex.access.createKey":
		return svc.createExternalAccessKey(stringField(params, "repoId"), stringField(params, "name"))
	case "hypercortex.access.updateKey":
		return svc.updateExternalAccessKey(stringField(params, "key"), stringField(params, "repoId"), stringField(params, "name"))
	case "hypercortex.access.deleteKey":
		return svc.deleteExternalAccessKey(stringField(params, "key"))
	case "hypercortex.access.savePort":
		return svc.saveExternalAccessPort(numberField(params, "port"))
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}

// dispatchGuidesAndHost 处理平台指南与宿主外壳动作。
func (svc *service) dispatchGuidesAndHost(method string, params json.RawMessage) (any, error) {
	switch method {
	case "hypercortex.guides.list":
		return guides.ListResult{Guides: guides.List()}, nil
	case "hypercortex.guides.get":
		return loadPlatformGuide(stringField(params, "name"))
	case "hypercortex.host.openDir":
		return nil, svc.openDir(stringField(params, "dir"))
	case "hypercortex.host.openVaultDir":
		return nil, svc.openVaultDir(requireScope(params), stringField(params, "dir"))
	case "hypercortex.host.importLegacyData":
		return svc.importLegacyData(stringField(params, "dir"))
	default:
		return nil, fmt.Errorf("未知请求：%s", method)
	}
}
