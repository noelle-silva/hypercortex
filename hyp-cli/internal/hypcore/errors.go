package hypcore

import (
	"errors"
	"fmt"
)

// 机器可读错误码：文案可改，码不变，供调用方程序化区分错误类型。
// 后端错误码经响应信封透传；CLI 自身的用法、配置与网络错误使用本地码。
// 码与进程退出码的映射见 cli.ExitCodeForError（0 成功，1 其他，2 用法，3 配置/仓库，
// 4 网络，5 资源不存在，6 并发/状态冲突）。
const (
	// 参数 / 用法 / 校验（退出码 2）
	CodeInvalidArgument         = "INVALID_ARGUMENT"
	CodeUnknownFlag             = "UNKNOWN_FLAG"
	CodeUnknownCommand          = "UNKNOWN_COMMAND"
	CodeMissingRequiredArgument = "MISSING_REQUIRED_ARGUMENT"
	CodeInvalidJSON             = "INVALID_JSON"
	CodeConfirmationRequired    = "CONFIRMATION_REQUIRED"
	CodeOutputBudgetTooSmall    = "OUTPUT_BUDGET_TOO_SMALL"
	CodeUnknownFaceKind         = "UNKNOWN_FACE_KIND"
	CodeUnknownFaceSetting      = "UNKNOWN_FACE_SETTING"
	CodeInvalidFaceSetting      = "INVALID_FACE_SETTING"
	CodeDuplicateFaceKind       = "DUPLICATE_FACE_KIND"
	CodeUnknownSearchField      = "UNKNOWN_SEARCH_FIELD"
	// 引用方向非法：后端与本地同一语义，统一归入 INVALID_ARGUMENT（退出码 2）。
	CodeUnknownRelationDirection = "UNKNOWN_RELATION_DIRECTION"

	// 精确改字的语义失败（调用方输入无法唯一命中）
	CodePatchNotUnique = "PATCH_NOT_UNIQUE"
	CodePatchNotFound  = "PATCH_NOT_FOUND"

	// 配置 / 仓库（退出码 3）
	CodeConfigNotFound    = "CONFIG_NOT_FOUND"
	CodeConfigInvalid     = "CONFIG_INVALID"
	CodeConfigIncomplete  = "CONFIG_INCOMPLETE"
	CodeRepoRequired      = "REPO_REQUIRED"
	CodeRepoNotRegistered = "REPO_NOT_REGISTERED"

	// 网络 / 超时（退出码 4）
	CodeTimeout          = "TIMEOUT"
	CodeConnectionFailed = "CONNECTION_FAILED"
	CodeDNSFailed        = "DNS_FAILED"
	CodeNetworkError     = "NETWORK_ERROR"
	CodeInvalidResponse  = "INVALID_RESPONSE"

	// 资源不存在（退出码 5）
	CodeNoteNotFound    = "NOTE_NOT_FOUND"
	CodeFaceNotFound    = "FACE_NOT_FOUND"
	CodeVersionNotFound = "VERSION_NOT_FOUND"
	CodeFolderNotFound  = "FOLDER_NOT_FOUND"
	CodeAssetNotFound   = "ASSET_NOT_FOUND"
	CodeFileNotFound    = "FILE_NOT_FOUND"
	CodeGuideNotFound   = "GUIDE_NOT_FOUND"

	// 并发 / 状态冲突（退出码 6）
	CodeVersionConflict   = "VERSION_CONFLICT"
	CodeDuplicateFavorite = "DUPLICATE_FAVORITE"

	// 其他通用错误（退出码 1）
	CodeInternalError   = "INTERNAL_ERROR"
	CodeExecutionFailed = "EXECUTION_FAILED"
	CodeRefCheckFailed  = "REF_CHECK_FAILED"
)

// codedError 是带错误码的错误：Error 只给可读文案，码经 ErrorCode 提取。
type codedError struct {
	code    string
	message string
}

func (e *codedError) Error() string { return e.message }

// coded 构造带机器可读错误码的错误。
// 错误文案不承担 Wrapping 语义（错误码已随错误结构透传），故仅支持 %v 等普通动词。
func coded(code string, format string, args ...any) error {
	return &codedError{code: code, message: fmt.Sprintf(format, args...)}
}

// Errorf 构造带机器可读错误码的错误：供 CLI 层标注用法、JSON 与网络错误。
func Errorf(code string, format string, args ...any) error {
	return coded(code, format, args...)
}

// errorCode 提取错误链上的机器可读错误码；没有码时返回空串。
func errorCode(err error) string {
	var target *codedError
	if errors.As(err, &target) {
		return target.code
	}
	return ""
}

// ErrorCode 提取错误链上的机器可读错误码；没有码时返回空串。
func ErrorCode(err error) string {
	return errorCode(err)
}
