package hypcore

import (
	"sort"
	"strings"
)

// Status 表示一次动作执行的结果状态。
type Status string

const (
	StatusSuccess Status = "success"
	StatusFailed  Status = "failed"
)

// ExecutionInput 是核心业务引擎的统一入参：剥离了 eucli-box 宿主协议，
// 仅保留本次调用的动作参数、便携数据目录与可选配置覆盖。
type ExecutionInput struct {
	Arguments map[string]any
	DataDir   string
	Config    *PortableConfig // 非空时优先于 DataDir 中的文件（主要用于测试与内存配置）
	TimeoutMs int
}

// ExecutionOutput 是核心业务引擎的统一出参。
// Data 承载本次动作的结构化结果：--json 模式下由 CLI 层提升为干净的顶层 data 字段。
type ExecutionOutput struct {
	Status   Status         `json:"status"`
	Content  string         `json:"content"`
	Error    string         `json:"error,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
	Data     any            `json:"data,omitempty"`
}

// ActionArguments 返回动作允许的动作专属参数名（不含 action/repo 等公共参数），按字典序排列；
// 未受支持的动作返回 nil。供 CLI 自省与外部工具生成调用说明，避免参数清单与引擎漂移。
func ActionArguments(action string) []string {
	names, ok := actionArgumentNames[strings.ToLower(strings.TrimSpace(action))]
	if !ok {
		return nil
	}
	out := make([]string, len(names))
	copy(out, names)
	sort.Strings(out)
	return out
}
