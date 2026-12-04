package hypcore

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
type ExecutionOutput struct {
	Status   Status         `json:"status"`
	Content  string         `json:"content"`
	Error    string         `json:"error,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}
