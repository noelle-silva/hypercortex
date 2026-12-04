package hypcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultRPCTimeout = 60 * time.Second
	maxRPCResponseLen = 64 << 20 // 64 MiB 安全上限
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

// call 发起一次外部访问请求：成功返回 result 原文；失败返回可读的错误。
// 请求参数不携带仓库作用域：仓库身份由访问钥匙自身决定，工具无权也无法越权指定。
func (c *rpcClient) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	payload, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return nil, fmt.Errorf("构造请求失败：%w", err)
	}
	reqCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.endpoint+"/rpc", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("构造 HTTP 请求失败：%w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("User-Agent", "hyp-cli/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 HyperCortex 外部访问服务（%s）：%w；请确认 HyperCortex 正在运行，且访问地址与开放端口一致", c.endpoint, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxRPCResponseLen))
	if err != nil {
		return nil, fmt.Errorf("读取 HyperCortex 响应失败：%w", err)
	}
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  map[string]any  `json:"error"`
	}
	if err := json.Unmarshal(bodyBytes, &envelope); err != nil {
		body, _ := truncateRunes(string(bodyBytes), 200)
		return nil, fmt.Errorf("HyperCortex 响应格式无效（HTTP %d）：%s", resp.StatusCode, body)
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

// errorMessage 提取错误信封中的消息文本。
func errorMessage(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	message, _ := payload["message"].(string)
	return strings.TrimSpace(message)
}
