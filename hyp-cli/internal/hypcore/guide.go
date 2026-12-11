package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GuideEntry 描述 HyperCortex 应用托管目录中的一篇可用指南（不含正文）。
type GuideEntry struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
}

// GuideDocument 描述一篇完整平台指南（元数据 + Markdown 原文）。
type GuideDocument struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	Content string `json:"content"`
}

// GuideListResult 是应用 /guides 目录接口的返回结构。
type GuideListResult struct {
	Guides []GuideEntry `json:"guides"`
}

// GuideInput 是拉取平台指南的公共入参：仅依赖便携配置中的 endpoint，不需要仓库密钥或 -r。
type GuideInput struct {
	DataDir   string
	Config    *PortableConfig // 非空时优先于 DataDir（便于测试注入）
	TimeoutMs int
}

// FetchGuideList 从当前运行的 HyperCortex 应用拉取全部可用平台指南目录。
func FetchGuideList(ctx context.Context, input GuideInput) (GuideListResult, error) {
	if err := ctx.Err(); err != nil {
		return GuideListResult{}, err
	}
	endpoint, err := loadGuideEndpoint(input.Config, input.DataDir)
	if err != nil {
		return GuideListResult{}, err
	}
	client := newRPCClient(endpoint, "", input.TimeoutMs)
	raw, err := client.getJSON(ctx, "/guides")
	if err != nil {
		return GuideListResult{}, err
	}
	var res GuideListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return GuideListResult{}, coded(CodeInvalidResponse, "解析平台指南目录失败：%v", err)
	}
	if res.Guides == nil {
		res.Guides = []GuideEntry{}
	}
	return res, nil
}

// FetchGuide 从当前运行的 HyperCortex 应用按主题名拉取指定平台指南全文。
func FetchGuide(ctx context.Context, input GuideInput, name string) (GuideDocument, error) {
	if err := ctx.Err(); err != nil {
		return GuideDocument{}, err
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return GuideDocument{}, coded(CodeMissingRequiredArgument, "需要指定指南主题名（运行 hyp guide 查看可用目录）")
	}
	endpoint, err := loadGuideEndpoint(input.Config, input.DataDir)
	if err != nil {
		return GuideDocument{}, err
	}
	client := newRPCClient(endpoint, "", input.TimeoutMs)
	raw, err := client.getJSON(ctx, "/guides/"+url.PathEscape(trimmed))
	if err != nil {
		return GuideDocument{}, err
	}
	var doc GuideDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return GuideDocument{}, coded(CodeInvalidResponse, "解析平台指南内容失败：%v", err)
	}
	return doc, nil
}

// loadGuideEndpoint 仅加载并校验便携配置中的 endpoint，不要求已注册任何仓库。
func loadGuideEndpoint(override *PortableConfig, explicitDataDir string) (string, error) {
	var rawEndpoint string
	if override != nil {
		rawEndpoint = override.Endpoint
	} else {
		dataDir, err := ResolveDataDir(explicitDataDir)
		if err != nil {
			return "", coded(CodeConfigInvalid, "%s", err.Error())
		}
		cfg, exists, err := LoadPortableConfigRaw(dataDir)
		if err != nil {
			return "", coded(CodeConfigInvalid, "%s", err.Error())
		}
		if !exists {
			return "", coded(CodeConfigNotFound, "配置文件尚未初始化（%s）：请先运行 hyp config set --endpoint <地址>", ConfigPath(dataDir))
		}
		rawEndpoint = cfg.Endpoint
	}
	endpoint, err := NormalizeAccessEndpoint(rawEndpoint)
	if err != nil {
		return "", coded(CodeConfigInvalid, "%s", err.Error())
	}
	return endpoint, nil
}

// getJSON 向外部访问服务的只读 GET 路径发起请求并解码统一 {ok, result, error} 信封。
// 传输层错误复用 rpcClient.requestError 诊断口径，保证超时 / 断连 / DNS 统一退出码 4。
func (c *rpcClient) getJSON(ctx context.Context, path string) (json.RawMessage, error) {
	reqCtx := ctx
	effectiveTimeout := c.timeout
	var cancel context.CancelFunc
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		effectiveTimeout = time.Until(deadline)
	} else if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.endpoint+path, nil)
	if err != nil {
		return nil, coded(CodeInternalError, "构造 HTTP 请求失败：%v", err)
	}
	req.Header.Set("Accept", "application/json")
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
		if resp.StatusCode == http.StatusNotFound {
			return nil, coded(CodeExecutionFailed, "当前连接的 HyperCortex 服务不支持平台指南接口（HTTP 404，端点 %s）；请升级 HyperCortex 到最新版本", c.endpoint)
		}
		body, _ := truncateRunes(string(bodyBytes), 200)
		return nil, coded(CodeInvalidResponse, "HyperCortex 响应格式无效（HTTP %d，端点 %s）：%s", resp.StatusCode, c.endpoint, body)
	}
	if !envelope.OK {
		message := errorMessage(envelope.Error)
		if message == "" {
			message = fmt.Sprintf("HyperCortex 指南请求失败（HTTP %d）", resp.StatusCode)
		}
		if code, _ := envelope.Error["code"].(string); strings.TrimSpace(code) != "" {
			return nil, coded(strings.TrimSpace(code), "%s", message)
		}
		return nil, coded(CodeExecutionFailed, "%s", message)
	}
	return envelope.Result, nil
}
