package main

import (
	"encoding/json"

	"fast-window-hypercortex-backend/faceplugin"
)

const (
	stateDirName = "state"
	// legacyLibraryName 是历史知识库的目录名，也是迁移链内部使用的作用域名：
	// 运行时的仓库数据一律以仓库 ID 为作用域，客户端请求不允许使用该值。
	legacyLibraryName   = "library"
	notesDir            = "Notes"
	assetsDir           = "Assets"
	trashDir            = "Trash"
	indexFile           = "hypercortex-index.json"
	metadataFile        = "hypercortex-metadata.json"
	repoStateFile       = "hypercortex-repo-state.json"
	favoritesFile       = "hypercortex-favorites.json"
	refsIndexFile       = "hypercortex-refs.json"
	searchIndexFile     = "hypercortex-search.json"
	assetsIndexFile     = "hypercortex-assets-index.json"
	manifestFile        = "manifest.json"
	versionsDirName     = "versions"
	versionsIndexFile   = "index.json"
	versionSnapshotFile = "snapshot.json"
	trashMetaFile       = "trash-meta.json"
)

type requestFrame struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type responseFrame struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	OK     bool           `json:"ok"`
	Result any            `json:"result,omitempty"`
	Error  map[string]any `json:"error,omitempty"`
}

type fileEntry struct {
	Name        string  `json:"name"`
	IsDirectory bool    `json:"isDirectory"`
	IsFile      bool    `json:"isFile"`
	Size        int64   `json:"size"`
	ModifiedMs  float64 `json:"modifiedMs"`
}

// noteIndexVersion 是笔记索引的结构版本：2 起每条元数据都携带 tags 字段。
// 读取到旧版索引（version < 2 或缺少 tags 字段）时由 loadNoteIndex 自动重建并回写。
const noteIndexVersion = 2

type noteMeta struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tags        []string    `json:"tags"`
	Dir         string      `json:"dir"`
	CreatedAtMs float64     `json:"createdAtMs"`
	UpdatedAtMs float64     `json:"updatedAtMs"`
	Icon        *entityIcon `json:"icon,omitempty"`
}

// normalizeNoteMeta 归一笔记索引元数据：缺失的标签切片归一为空切片，
// 保证索引与接口响应中的 tags 始终是 [] 而非 null。
func normalizeNoteMeta(meta noteMeta) noteMeta {
	if meta.Tags == nil {
		meta.Tags = []string{}
	}
	return meta
}

// MarshalJSON 保证 tags 字段始终序列化为 []：旧索引或调用方手写的
// noteMeta 即使没有显式赋值标签，也不会把 null 写回磁盘或透传给客户端。
func (meta noteMeta) MarshalJSON() ([]byte, error) {
	type plain noteMeta
	normalized := plain(normalizeNoteMeta(meta))
	return json.Marshal(normalized)
}

type noteIndex struct {
	Version int                 `json:"version"`
	Notes   map[string]noteMeta `json:"notes"`
}

type resourceRef struct {
	AssetID string `json:"assetId"`
	Mime    string `json:"mime,omitempty"`
	Ext     string `json:"ext,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name,omitempty"`
	// Marker 是可直接写入笔记正文的引用标记语法；仅上传结果携带，不随笔记资源清单持久化。
	Marker string `json:"marker,omitempty"`
	// Reused 标记本次上传是否复用了仓库中已有的附件档案（内容去重命中）；仅上传结果携带。
	Reused bool `json:"reused"`
}

// noteRef 与 faceCapabilities 是协议层类型在宿主内的别名：引用语法与能力画像都属于系统级协议。
type noteRef = faceplugin.Ref

type noteRefIndex map[string]map[string][]noteRef

type faceCapabilities = faceplugin.Capabilities

type noteFaceManifest struct {
	ID           string                     `json:"id"`
	Kind         string                     `json:"kind"`
	Title        string                     `json:"title"`
	File         string                     `json:"file"`
	Settings     map[string]any             `json:"settings"`
	Capabilities faceCapabilities           `json:"capabilities"`
	CreatedAtMs  float64                    `json:"createdAtMs,omitempty"`
	UpdatedAtMs  float64                    `json:"updatedAtMs,omitempty"`
	Extra        map[string]json.RawMessage `json:"-"`
}

var noteFaceKnownJSONKeys = map[string]bool{
	"id":           true,
	"kind":         true,
	"title":        true,
	"file":         true,
	"settings":     true,
	"capabilities": true,
	"createdAtMs":  true,
	"updatedAtMs":  true,
}

var noteFaceRetiredJSONKeys = map[string]bool{
	"role": true,
}

func (face noteFaceManifest) MarshalJSON() ([]byte, error) {
	base := struct {
		ID           string           `json:"id"`
		Kind         string           `json:"kind"`
		Title        string           `json:"title"`
		File         string           `json:"file"`
		Settings     map[string]any   `json:"settings"`
		Capabilities faceCapabilities `json:"capabilities"`
		CreatedAtMs  float64          `json:"createdAtMs,omitempty"`
		UpdatedAtMs  float64          `json:"updatedAtMs,omitempty"`
	}{ID: face.ID, Kind: face.Kind, Title: face.Title, File: face.File, Settings: face.Settings, Capabilities: face.Capabilities, CreatedAtMs: face.CreatedAtMs, UpdatedAtMs: face.UpdatedAtMs}
	raw, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	if len(face.Extra) == 0 {
		return raw, nil
	}
	payload := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	for key, value := range face.Extra {
		if noteFaceKnownJSONKeys[key] {
			continue
		}
		if _, ok := payload[key]; ok {
			continue
		}
		payload[key] = value
	}
	return json.Marshal(payload)
}

func (face *noteFaceManifest) UnmarshalJSON(raw []byte) error {
	base := struct {
		ID           string           `json:"id"`
		Kind         string           `json:"kind"`
		Title        string           `json:"title"`
		File         string           `json:"file"`
		Settings     map[string]any   `json:"settings"`
		Capabilities faceCapabilities `json:"capabilities"`
		CreatedAtMs  float64          `json:"createdAtMs"`
		UpdatedAtMs  float64          `json:"updatedAtMs"`
	}{}
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	payload := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	extra := map[string]json.RawMessage{}
	for key, value := range payload {
		if noteFaceKnownJSONKeys[key] || noteFaceRetiredJSONKeys[key] {
			continue
		}
		extra[key] = value
	}
	*face = noteFaceManifest{ID: base.ID, Kind: base.Kind, Title: base.Title, File: base.File, Settings: base.Settings, Capabilities: base.Capabilities, CreatedAtMs: base.CreatedAtMs, UpdatedAtMs: base.UpdatedAtMs, Extra: extra}
	return nil
}

type noteManifest struct {
	SchemaVersion int                         `json:"schemaVersion"`
	ID            string                      `json:"id"`
	Title         string                      `json:"title"`
	Description   string                      `json:"description"`
	Tags          []string                    `json:"tags"`
	CreatedAtMs   float64                     `json:"createdAtMs"`
	UpdatedAtMs   float64                     `json:"updatedAtMs"`
	FaceOrder     []string                    `json:"faceOrder"`
	Faces         map[string]noteFaceManifest `json:"faces"`
	Resources     []resourceRef               `json:"resources"`
	Icon          *entityIcon                 `json:"icon,omitempty"`
}

type noteFaceDoc struct {
	ID              string           `json:"id"`
	PackageDir      string           `json:"packageDir"`
	NoteID          string           `json:"noteId"`
	NoteTitle       string           `json:"noteTitle"`
	NoteDescription string           `json:"noteDescription"`
	Face            noteFaceManifest `json:"face"`
	Content         string           `json:"content"`
	Exists          bool             `json:"exists"`
	CreatedAtMs     float64          `json:"createdAtMs"`
	UpdatedAtMs     float64          `json:"updatedAtMs"`
	SchemaVersion   int              `json:"schemaVersion"`
}

type assetIndexEntry struct {
	MetadataVersion int         `json:"metadataVersion"`
	AssetID         string      `json:"assetId"`
	Ext             string      `json:"ext"`
	Path            string      `json:"path"`
	Kind            string      `json:"kind"`
	Mime            string      `json:"mime,omitempty"`
	Size            int64       `json:"size"`
	CreatedAtMs     float64     `json:"createdAtMs"`
	UploadedAtMs    float64     `json:"uploadedAtMs"`
	UpdatedAtMs     float64     `json:"updatedAtMs"`
	ModifiedMs      float64     `json:"modifiedMs"`
	SourceName      string      `json:"sourceName,omitempty"`
	DisplayName     string      `json:"displayName,omitempty"`
	Remark          string      `json:"remark,omitempty"`
	Tags            []string    `json:"tags"`
	Icon            *entityIcon `json:"icon,omitempty"`
}

type assetIndex struct {
	Version int                        `json:"version"`
	Assets  map[string]assetIndexEntry `json:"assets"`
}

type assetPoolItem struct {
	RelPath      string      `json:"relPath"`
	Name         string      `json:"name"`
	AssetID      string      `json:"assetId"`
	Ext          string      `json:"ext"`
	Kind         string      `json:"kind"`
	Mime         string      `json:"mime,omitempty"`
	SourceName   string      `json:"sourceName,omitempty"`
	DisplayName  string      `json:"displayName,omitempty"`
	Remark       string      `json:"remark,omitempty"`
	Tags         []string    `json:"tags"`
	Size         int64       `json:"size"`
	CreatedAtMs  float64     `json:"createdAtMs"`
	UploadedAtMs float64     `json:"uploadedAtMs"`
	UpdatedAtMs  float64     `json:"updatedAtMs"`
	ModifiedMs   float64     `json:"modifiedMs"`
	Icon         *entityIcon `json:"icon,omitempty"`
}

type trashItem struct {
	Kind        string  `json:"kind"`
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Dir         string  `json:"dir"`
	AssetID     string  `json:"assetId,omitempty"`
	Ext         string  `json:"ext,omitempty"`
	NoteID      string  `json:"noteId,omitempty"`
	FaceID      string  `json:"faceId,omitempty"`
	CreatedAtMs float64 `json:"createdAtMs"`
	UpdatedAtMs float64 `json:"updatedAtMs"`
	DeletedAtMs float64 `json:"deletedAtMs"`
	OriginalDir string  `json:"originalDir"`
	// Icon 是回收站条目的展示图标：图片图标的 Path 指向图标文件当前所在位置（仓库根相对），
	// 供列表直接渲染；恢复时仍按元数据里记录的原始位置放回。
	Icon *entityIcon `json:"icon,omitempty"`
}

type trashFaceMeta struct {
	NoteID    string           `json:"noteId"`
	NoteTitle string           `json:"noteTitle"`
	FaceID    string           `json:"faceId"`
	Order     int              `json:"order"`
	Face      noteFaceManifest `json:"face"`
}

// trashFolderMeta 是收藏夹回收站条目的完整快照：收藏夹信息与其页面条目清单。
// InboundRefs 记录别处指向该收藏夹、随本体一并移除的引用（所在收藏夹与摆放位置），恢复时原样放回。
type trashFolderMeta struct {
	Folder      favoriteFolder    `json:"folder"`
	Refs        []favoriteItemRef `json:"refs"`
	InboundRefs []favoriteItemRef `json:"inboundRefs,omitempty"`
}

type trashMeta struct {
	Version     int              `json:"version"`
	Kind        string           `json:"kind,omitempty"`
	DeletedAtMs float64          `json:"deletedAtMs"`
	OriginalDir string           `json:"originalDir,omitempty"`
	Asset       assetIndexEntry  `json:"asset,omitempty"`
	Face        *trashFaceMeta   `json:"face,omitempty"`
	Folder      *trashFolderMeta `json:"folder,omitempty"`
	// Refs 记录随本体一并移除的收藏引用（所在收藏夹与摆放位置），恢复时原样放回。
	Refs []favoriteItemRef `json:"refs,omitempty"`
}
