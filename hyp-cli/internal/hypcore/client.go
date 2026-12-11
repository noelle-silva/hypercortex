package hypcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

const (
	defaultRPCTimeout = 60 * time.Second
	maxRPCResponseLen = 64 << 20 // 64 MiB 安全上限
	// wsaECONNREFUSED 是 Windows 的 WSAECONNREFUSED 真实错误值：
	// Windows 上 Go 的 syscall.ECONNREFUSED 是虚构常量，无法直接与之比较。
	wsaECONNREFUSED = syscall.Errno(10061)
)

// rpcClient 是 HyperCortex 外部访问接口的最小客户端：
// 以仓库条目的访问钥匙发起 JSON-RPC 请求，并统一归一响应与错误。
type rpcClient struct {
	httpClient *http.Client
	endpoint   string
	key        string
	timeout    time.Duration
}

func newRPCClient(endpoint string, key string, timeoutMs int) *rpcClient {
	timeout := defaultRPCTimeout
	if timeoutMs > 0 {
		timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	return &rpcClient{
		httpClient: &http.Client{},
		endpoint:   endpoint,
		key:        key,
		timeout:    timeout,
	}
}

// call 发起一次外部访问请求：成功返回 result 原文；失败返回带机器可读错误码的可读错误。
// 请求参数不携带仓库作用域：仓库身份由访问钥匙自身决定，工具无权也无法越权指定。
func (c *rpcClient) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return nil, coded(CodeInternalError, "构造请求失败：%v", err)
	}
	reqCtx := ctx
	effectiveTimeout := c.timeout
	var cancel context.CancelFunc
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		// 调用方自带截止时间时以它为准，如实反映本次实际生效的超时。
		effectiveTimeout = time.Until(deadline)
	} else if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.endpoint+"/rpc", bytes.NewReader(payload))
	if err != nil {
		return nil, coded(CodeInternalError, "构造 HTTP 请求失败：%v", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "hyp-cli/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.requestError(err, effectiveTimeout)
	}
	defer func() { _ = resp.Body.Close() }()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxRPCResponseLen))
	if err != nil {
		return nil, coded(CodeInvalidResponse, "读取 HyperCortex 响应失败（端点 %s）：%v", c.endpoint, err)
	}
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  map[string]any  `json:"error"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		body, _ := truncateRunes(string(bodyBytes), 200)
		return nil, coded(CodeInvalidResponse, "HyperCortex 响应格式无效（HTTP %d，端点 %s）：%s", resp.StatusCode, c.endpoint, body)
	}
	if !envelope.OK {
		message := errorMessage(envelope.Error)
		if message == "" {
			message = fmt.Sprintf("HyperCortex 请求失败（HTTP %d）", resp.StatusCode)
		}
		// 后端错误信封带机器可读错误码：原样透传给调用方。
		if code, _ := envelope.Error["code"].(string); strings.TrimSpace(code) != "" {
			return nil, coded(strings.TrimSpace(code), "%s", message)
		}
		return nil, errors.New(message)
	}
	return envelope.Result, nil
}

// requestError 把传输层错误还原成可操作的诊断：超时、DNS、连接被拒、网络不可达与其他网络错误
// 各自带独立错误码与不同修复建议，绝不把超时误诊为「服务未运行」。
func (c *rpcClient) requestError(err error, effectiveTimeout time.Duration) error {
	if isTimeoutError(err) {
		return coded(CodeTimeout, "请求超时（timeoutMs=%d 毫秒，端点 %s）；请调大 --timeout-ms（例如 30000）后重试", effectiveTimeout.Milliseconds(), c.endpoint)
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return coded(CodeDNSFailed, "无法解析 HyperCortex 主机名（端点 %s）：%v；请检查 --endpoint 中的主机名与网络 DNS 设置", c.endpoint, dnsErr)
	}
	if isConnectionRefusedOrUnreachable(err) {
		return coded(CodeConnectionFailed, "无法连接 HyperCortex 外部访问服务（%s）：%v；请确认 HyperCortex 正在运行，且访问地址与开放端口一致", c.endpoint, err)
	}
	return coded(CodeNetworkError, "访问 HyperCortex 外部访问服务失败（%s）：%v；请检查网络连通性后重试", c.endpoint, err)
}

// isTimeoutError 判断错误是否为本次请求超时（截止时间耗尽或底层网络超时）。
func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// isConnectionRefusedOrUnreachable 判断错误是否为连接被拒绝 / 网络不可达：
// 同平台错误值比较优先，文案特征兜底，覆盖 Windows 上 syscall 常量不等的差异。
func isConnectionRefusedOrUnreachable(err error) bool {
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno == wsaECONNREFUSED {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"connection refused", "actively refused", "connectex",
		"network is unreachable", "no route to host", "host is down", "host unreachable",
	} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

// errorMessage 提取错误信封中的消息文本。
func errorMessage(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	message, _ := payload["message"].(string)
	return strings.TrimSpace(message)
}
