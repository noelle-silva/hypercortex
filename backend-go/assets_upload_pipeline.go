package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type assetUploadFileInput struct {
	Path                    string `json:"path"`
	Name                    string `json:"name"`
	DisplayName             string `json:"displayName"`
	Size                    int64  `json:"size"`
	DeleteSourceAfterUpload bool   `json:"deleteSourceAfterUpload"`
}

type preparedAssetUploadFile struct {
	tempPath   string
	targetPath string
	relPath    string
	fileIndex  int
	fileName   string
	assetID    string
	mimeType   string
	ext        string
	kind       string
	// displayName 是本次上传对应的展示名：显式提交时即提交值，缺省为源文件名回落值。
	displayName string
	// explicitDisplayName 标记 displayName 是否来自调用方的显式提交：
	// 内容去重命中已有附件时，显式提交的展示名必须生效（它是本次上传的明确意图）；
	// 未显式提交时沿用已有展示名，绝不把回落值当成用户命名覆盖既有展示名。
	explicitDisplayName bool
	sourceName          string
	size                int64
	modifiedMs          float64
	existed             bool
}

type committedAssetUploadFile struct {
	fileIndex int
	resource  resourceRef
}

const pastedUploadStagingDirName = "pasted"

func (svc *service) dispatchAssetUploadTask(method string, params json.RawMessage) (any, bool, error) {
	switch method {
	case "hypercortex.assets.upload.start":
		result, err := svc.startAssetUploadTask(requireScope(params), rawField(params, "files"))
		return result, true, err
	case "hypercortex.assets.upload.sync":
		result, err := svc.uploadAssetsSync(requireScope(params), rawField(params, "files"))
		return result, true, err
	case "hypercortex.assets.upload.list":
		return svc.listAssetUploadTasks(), true, nil
	case "hypercortex.assets.upload.pause":
		result, err := svc.pauseAssetUploadTask(stringField(params, "taskId"))
		return result, true, err
	case "hypercortex.assets.upload.resume":
		result, err := svc.resumeAssetUploadTask(stringField(params, "taskId"))
		return result, true, err
	case "hypercortex.assets.upload.cancel":
		result, err := svc.cancelAssetUploadTask(stringField(params, "taskId"))
		return result, true, err
	default:
		return nil, false, nil
	}
}

func (svc *service) startAssetUploadTask(scope string, raw json.RawMessage) (assetUploadTaskSnapshot, error) {
	var inputs []assetUploadFileInput
	if err := json.Unmarshal(raw, &inputs); err != nil {
		return assetUploadTaskSnapshot{}, err
	}
	if len(inputs) == 0 {
		return assetUploadTaskSnapshot{}, errors.New("没有选择任何附件")
	}
	task := svc.uploadTasks.create(scope, newAssetUploadTaskFiles(inputs))
	go svc.runAssetUploadTask(task, inputs)
	return task.snapshot(), nil
}

// uploadAssetsSync 是附件的同步上传入口：复用同一条上传管道，等待全部文件落盘后
// 直接返回附件引用清单（含附件编号与引用标记）；任何一步失败都快速失败并如实报告。
// 它不创建界面用的上传任务记录，供工具与外部访问等调用者使用。
func (svc *service) uploadAssetsSync(scope string, raw json.RawMessage) ([]resourceRef, error) {
	var inputs []assetUploadFileInput
	if err := json.Unmarshal(raw, &inputs); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, errors.New("没有选择任何附件")
	}
	return svc.runAssetUploadPipeline(scope, inputs, nil)
}

func (svc *service) runAssetUploadTask(task *assetUploadTask, inputs []assetUploadFileInput) {
	if err := task.markRunning(); err != nil {
		if errors.Is(err, errAssetUploadCanceled) {
			task.markCanceled()
			return
		}
		task.markFailed(err)
		return
	}
	result, err := svc.runAssetUploadPipeline(task.Scope, inputs, task)
	if err != nil {
		if errors.Is(err, errAssetUploadCanceled) {
			task.markCanceled()
			return
		}
		task.markFailed(err)
		return
	}
	task.markCompleted(result)
}

func (svc *service) listAssetUploadTasks() []assetUploadTaskSnapshot {
	return svc.uploadTasks.list()
}

func (svc *service) pauseAssetUploadTask(taskID string) (assetUploadTaskSnapshot, error) {
	task, ok := svc.uploadTasks.get(taskID)
	if !ok {
		return assetUploadTaskSnapshot{}, errors.New("上传任务不存在")
	}
	return task.pause(), nil
}

func (svc *service) resumeAssetUploadTask(taskID string) (assetUploadTaskSnapshot, error) {
	task, ok := svc.uploadTasks.get(taskID)
	if !ok {
		return assetUploadTaskSnapshot{}, errors.New("上传任务不存在")
	}
	return task.resume(), nil
}

func (svc *service) cancelAssetUploadTask(taskID string) (assetUploadTaskSnapshot, error) {
	task, ok := svc.uploadTasks.get(taskID)
	if !ok {
		return assetUploadTaskSnapshot{}, errors.New("上传任务不存在")
	}
	return task.cancel(), nil
}

func (svc *service) runAssetUploadPipeline(scope string, inputs []assetUploadFileInput, task *assetUploadTask) ([]resourceRef, error) {
	if len(inputs) == 0 {
		return []resourceRef{}, nil
	}

	stagingDir, err := svc.assetUploadStagingDir(scope)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return nil, err
	}

	prepared, err := svc.prepareAssetUploadFiles(scope, stagingDir, inputs, task)
	if err != nil {
		return nil, err
	}
	if task != nil {
		if err := waitAssetUploadCommit(task); err != nil {
			cleanupPreparedUploadFiles(prepared)
			return nil, err
		}
	}

	svc.mu.Lock()
	defer svc.mu.Unlock()

	return svc.commitAssetUploadFiles(scope, prepared, task)
}

// prepareAssetUploadFiles 逐个准备上传文件：任一失败即清理已准备的文件并返回错误。
func (svc *service) prepareAssetUploadFiles(scope string, stagingDir string, inputs []assetUploadFileInput, task *assetUploadTask) ([]preparedAssetUploadFile, error) {
	prepared := []preparedAssetUploadFile{}
	for index, input := range inputs {
		item, err := svc.prepareAssetUploadFile(scope, stagingDir, input, task, index)
		if err != nil {
			if task != nil && !errors.Is(err, errAssetUploadCanceled) {
				task.failFile(index, err)
			}
			cleanupPreparedUploadFiles(prepared)
			return nil, err
		}
		prepared = append(prepared, item)
	}
	return prepared, nil
}

// waitAssetUploadCommit 等待任务离开暂停/取消态并进入提交阶段。
func waitAssetUploadCommit(task *assetUploadTask) error {
	if err := task.waitIfPausedOrCanceled(); err != nil {
		return err
	}
	return task.beginCommit()
}

// commitAssetUploadFiles 在持有服务锁的前提下把已准备文件落盘并刷新附件索引。
func (svc *service) commitAssetUploadFiles(scope string, prepared []preparedAssetUploadFile, task *assetUploadTask) ([]resourceRef, error) {
	idx, err := svc.ensureAssetIndex(scope)
	if err != nil {
		cleanupPreparedUploadFiles(prepared)
		return nil, err
	}
	commitMs := nowMs()
	createdTargets := []string{}
	committedTargets := map[string]bool{}
	committed := false
	defer cleanupUncommittedAssetUploads(prepared, &createdTargets, &committed)

	out := make([]resourceRef, 0, len(prepared))
	committedFiles := make([]committedAssetUploadFile, 0, len(prepared))
	for _, item := range prepared {
		if err := commitPreparedUploadFile(item, &createdTargets, committedTargets); err != nil {
			return nil, err
		}
		entry := newUploadedAssetEntry(idx.Assets[item.fileName], item, commitMs)
		idx.Assets[item.fileName] = entry
		// 引用名以持久化档案为准（含规范化后的展示名）：调用方据它判断「这次上传叫什么名字」，
		// 返回值与后续 search_assets / update_asset_metadata 看到的必须是同一个名字。
		// Reused 如实标记本次是否命中内容去重（附件文件已存在，直接复用既有档案）。
		ref := resourceRef{AssetID: entry.AssetID, Mime: entry.Mime, Ext: entry.Ext, Kind: entry.Kind, Name: entry.DisplayName, Marker: assetMarker(entry.AssetID, entry.Ext, entry.Kind), Reused: item.existed}
		out = append(out, ref)
		committedFiles = append(committedFiles, committedAssetUploadFile{fileIndex: item.fileIndex, resource: ref})
	}

	if err := svc.saveAssetIndex(scope, idx); err != nil {
		return nil, err
	}
	committed = true
	if task != nil {
		for _, item := range committedFiles {
			task.completeFile(item.fileIndex, item.resource)
		}
	}
	return out, nil
}

// cleanupUncommittedAssetUploads 清理暂存输入；提交未完成时同时删除本次新建的目标文件。
func cleanupUncommittedAssetUploads(prepared []preparedAssetUploadFile, createdTargets *[]string, committed *bool) {
	cleanupPreparedUploadFiles(prepared)
	if *committed {
		return
	}
	for _, target := range *createdTargets {
		_ = os.Remove(target)
	}
}

// commitPreparedUploadFile 把单个已准备文件落到目标路径；已存在内容按去重语义复用。
func commitPreparedUploadFile(item preparedAssetUploadFile, createdTargets *[]string, committedTargets map[string]bool) error {
	if item.existed {
		return nil
	}
	if committedTargets[item.targetPath] || exists(item.targetPath) {
		_ = os.Remove(item.tempPath)
		return nil
	}
	if err := ensureParent(item.targetPath); err != nil {
		return err
	}
	if err := os.Rename(item.tempPath, item.targetPath); err != nil {
		return err
	}
	*createdTargets = append(*createdTargets, item.targetPath)
	committedTargets[item.targetPath] = true
	return nil
}

// newUploadedAssetEntry 生成上传后的附件档案：显式展示名必须生效，未提交时沿用既有展示名。
func newUploadedAssetEntry(previous assetIndexEntry, item preparedAssetUploadFile, commitMs float64) assetIndexEntry {
	displayName := firstNonEmpty(previous.DisplayName, item.displayName)
	if item.explicitDisplayName {
		displayName = item.displayName
	}
	return newAssetMetadata(assetIndexEntry{
		AssetID:      item.assetID,
		Ext:          item.ext,
		Path:         item.relPath,
		Kind:         item.kind,
		Mime:         item.mimeType,
		Size:         item.size,
		CreatedAtMs:  previous.CreatedAtMs,
		UploadedAtMs: firstPositiveMs(previous.UploadedAtMs, commitMs),
		UpdatedAtMs:  commitMs,
		ModifiedMs:   item.modifiedMs,
		SourceName:   firstNonEmpty(previous.SourceName, item.sourceName),
		DisplayName:  displayName,
		Remark:       previous.Remark,
		Tags:         previous.Tags,
	})
}

func (svc *service) prepareAssetUploadFile(scope string, stagingDir string, input assetUploadFileInput, task *assetUploadTask, fileIndex int) (preparedAssetUploadFile, error) {
	sourcePath, err := normalizeAssetUploadSourcePath(input.Path)
	if err != nil {
		return preparedAssetUploadFile{}, err
	}
	cleanupSource := svc.shouldCleanupAssetUploadSource(scope, stagingDir, input, sourcePath)
	if cleanupSource {
		defer cleanupAssetUploadSource(sourcePath)
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return preparedAssetUploadFile{}, errors.New("源文件不存在：请检查上传的本地文件路径是否正确")
		}
		return preparedAssetUploadFile{}, fmt.Errorf("读取源文件失败：%w", err)
	}
	if info.IsDir() {
		return preparedAssetUploadFile{}, errors.New("不能导入文件夹")
	}

	ext := normalizeAssetFileExt(filepath.Ext(sourcePath))
	if !isAllowedAssetExt(ext) {
		return preparedAssetUploadFile{}, fmt.Errorf("不支持的附件类型：.%s", ext)
	}
	mimeType := mimeFromExt(ext)
	kind := kindFromMime(mimeType)
	source, err := os.Open(sourcePath)
	if err != nil {
		return preparedAssetUploadFile{}, err
	}
	defer func() { _ = source.Close() }()

	sourceName := strings.TrimSpace(input.Name)
	if sourceName == "" {
		sourceName = filepath.Base(sourcePath)
	}
	return svc.prepareAssetUploadStoredFile(scope, stagingDir, source, ext, mimeType, kind, assetUploadDisplayName(input.DisplayName, sourcePath), strings.TrimSpace(input.DisplayName) != "", sourceName, float64(info.ModTime().UnixMilli()), task, fileIndex)
}

func (svc *service) shouldCleanupAssetUploadSource(scope string, stagingDir string, input assetUploadFileInput, sourcePath string) bool {
	if !input.DeleteSourceAfterUpload || strings.TrimSpace(sourcePath) == "" {
		return false
	}
	assetStagingDir, err := svc.pastedAssetUploadStagingDir(scope)
	if err != nil {
		return false
	}
	return isInside(assetStagingDir, sourcePath) && isInside(stagingDir, sourcePath)
}

func cleanupAssetUploadSource(path string) {
	if strings.TrimSpace(path) != "" {
		_ = os.Remove(path)
	}
}

func (svc *service) prepareAssetUploadStoredFile(scope string, stagingDir string, source io.Reader, ext string, mimeType string, kind string, displayName string, explicitDisplayName bool, sourceName string, modifiedMs float64, task *assetUploadTask, fileIndex int) (preparedAssetUploadFile, error) {
	if task != nil {
		if err := task.startFile(fileIndex); err != nil {
			return preparedAssetUploadFile{}, err
		}
	}

	tempFile, err := os.CreateTemp(stagingDir, "asset-upload-*")
	if err != nil {
		return preparedAssetUploadFile{}, err
	}
	tempPath := tempFile.Name()
	assetID, size, copyErr := copyReaderAndHash(source, tempFile, task, fileIndex)
	closeErr := tempFile.Close()
	if copyErr != nil {
		_ = os.Remove(tempPath)
		return preparedAssetUploadFile{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return preparedAssetUploadFile{}, closeErr
	}

	fileName := assetKey(assetID, ext)
	relPath, err := svc.assetUploadTargetRelPath(scope, assetID, ext, kind)
	if err != nil {
		_ = os.Remove(tempPath)
		return preparedAssetUploadFile{}, err
	}
	targetPath, err := svc.resolvePath(scope, relPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return preparedAssetUploadFile{}, err
	}
	existed := exists(targetPath)
	if existed {
		_ = os.Remove(tempPath)
		tempPath = ""
		if targetInfo, err := os.Stat(targetPath); err == nil {
			size = targetInfo.Size()
			modifiedMs = float64(targetInfo.ModTime().UnixMilli())
		}
	}

	return preparedAssetUploadFile{
		tempPath:            tempPath,
		targetPath:          targetPath,
		relPath:             relPath,
		fileIndex:           fileIndex,
		fileName:            fileName,
		assetID:             assetID,
		mimeType:            mimeType,
		ext:                 ext,
		kind:                kind,
		displayName:         displayName,
		explicitDisplayName: explicitDisplayName,
		sourceName:          sourceName,
		size:                size,
		modifiedMs:          modifiedMs,
		existed:             existed,
	}, nil
}

func firstPositiveMs(values ...float64) float64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		text := strings.TrimSpace(value)
		if text != "" {
			return text
		}
	}
	return ""
}

func assetUploadDisplayName(input string, sourcePath string) string {
	name := strings.TrimSpace(input)
	if name != "" {
		return name
	}
	return strings.TrimSpace(filepath.Base(sourcePath))
}

func (svc *service) assetUploadTargetRelPath(scope string, assetID string, ext string, kind string) (string, error) {
	if relPath, err := svc.resolveAssetPath(scope, assetID, ext); err == nil {
		return relPath, nil
	}
	month := time.Now().Format("2006-01")
	return filepath.ToSlash(filepath.Join(assetsDir, categoryFromKind(kind), month, assetKey(assetID, ext))), nil
}

func (svc *service) assetUploadStagingDir(scope string) (string, error) {
	return svc.resolvePath(scope, filepath.Join(assetsDir, ".uploading"))
}

func (svc *service) pastedAssetUploadStagingDir(scope string) (string, error) {
	return svc.resolvePath(scope, filepath.Join(assetsDir, ".uploading", pastedUploadStagingDirName))
}

func normalizeAssetUploadSourcePath(input string) (string, error) {
	path := strings.TrimSpace(input)
	if path == "" {
		return "", errors.New("源文件路径为空")
	}
	if strings.ContainsRune(path, 0) {
		return "", errors.New("源文件路径包含非法空字节")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return abs, nil
}

func copyReaderAndHash(source io.Reader, target *os.File, task *assetUploadTask, fileIndex int) (string, int64, error) {
	hasher := sha256.New()
	writer := io.MultiWriter(target, hasher)
	buffer := make([]byte, 1024*1024)
	var written int64
	for {
		if task != nil {
			if err := task.waitIfPausedOrCanceled(); err != nil {
				return "", written, err
			}
		}
		n, readErr := source.Read(buffer)
		if n > 0 {
			if _, err := writer.Write(buffer[:n]); err != nil {
				return "", written, err
			}
			written += int64(n)
			if task != nil {
				if err := task.addProgress(fileIndex, int64(n)); err != nil {
					return "", written, err
				}
			}
		}
		if readErr == nil {
			continue
		}
		if readErr == io.EOF {
			break
		}
		return "", written, readErr
	}
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

func cleanupPreparedUploadFiles(prepared []preparedAssetUploadFile) {
	for _, item := range prepared {
		if strings.TrimSpace(item.tempPath) != "" {
			_ = os.Remove(item.tempPath)
		}
	}
}
