package hypcore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultDataDirName 是默认便携数据目录名：固定位于 hyp 可执行文件同级目录下。
	DefaultDataDirName = "hyp-data"
	// ConfigFileName 是便携数据目录下的主配置文件名。
	ConfigFileName = "config.json"
	// DefaultMaxOutputChars 是默认（也是允许上限）的单次正文输出字符数上限。
	DefaultMaxOutputChars = 50000
	// DataDirEnvVar 是覆盖便携数据目录位置的环境变量名。
	DataDirEnvVar = "HYP_DATA_DIR"
)

// RepoEntry 是配置中注册的一个仓库条目：仓库 id（可含中文）、描述与对应访问钥匙。
type RepoEntry struct {
	ID          string `json:"id"`
	Description string `json:"description,omitempty"`
	Key         string `json:"key"`
}

// PortableConfig 是存储在便携数据目录 config.json 里的完整配置。
type PortableConfig struct {
	Endpoint       string      `json:"endpoint"`
	MaxOutputChars int         `json:"maxOutputChars,omitempty"`
	Repos          []RepoEntry `json:"repos"`
}

// DefaultDataDir 返回可执行文件同级目录下的便携数据目录路径。
func DefaultDataDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv(DataDirEnvVar)); env != "" {
		return filepath.Clean(env), nil
	}
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位可执行文件路径：%w", err)
	}
	return filepath.Join(filepath.Dir(exePath), DefaultDataDirName), nil
}

// ResolveDataDir 解析有效的数据目录：优先显式参数，其次环境变量，最后可执行文件同级 hyp-data。
func ResolveDataDir(explicit string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return filepath.Clean(trimmed), nil
	}
	return DefaultDataDir()
}

// ConfigPath 返回指定数据目录下的配置文件完整路径。
func ConfigPath(dataDir string) string {
	return filepath.Join(dataDir, ConfigFileName)
}

// LoadPortableConfigRaw 读取便携配置文件原文（不做运行期强校验，便于 config/repo 命令增量修改）。
// 若文件不存在，返回空配置与 exists=false。
func LoadPortableConfigRaw(dataDir string) (PortableConfig, bool, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return PortableConfig{}, false, errors.New("data directory is required")
	}
	path := ConfigPath(dataDir)
	payload, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PortableConfig{}, false, nil
		}
		return PortableConfig{}, false, fmt.Errorf("读取配置文件失败（%s）：%w", path, err)
	}
	var cfg PortableConfig
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return PortableConfig{}, true, fmt.Errorf("配置文件格式无效（%s）：%w", path, err)
	}
	return cfg, true, nil
}

// SavePortableConfig 将配置原子写入 <dataDir>/config.json（自动建目录）。
func SavePortableConfig(dataDir string, cfg PortableConfig) error {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return errors.New("data directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("创建便携数据目录失败（%s）：%w", dataDir, err)
	}
	payload, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败：%w", err)
	}
	payload = append(payload, '\n')

	target := ConfigPath(dataDir)
	tmpFile, err := os.CreateTemp(dataDir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时配置文件失败：%w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("写入临时配置文件失败：%w", err)
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("设置配置文件权限失败：%w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭临时配置文件失败：%w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		// Windows 上覆盖已存在文件时若 rename 失败，先删后移。
		if removeErr := os.Remove(target); removeErr == nil || errors.Is(removeErr, os.ErrNotExist) {
			if retryErr := os.Rename(tmpPath, target); retryErr == nil {
				cleanup = false
				return nil
			}
		}
		return fmt.Errorf("保存配置文件失败（%s）：%w", target, err)
	}
	cleanup = false
	return nil
}

// loadValidatedConfig 为动作执行加载并校验配置：支持内存覆盖或从便携目录读取。
func loadValidatedConfig(input ExecutionInput) (PortableConfig, error) {
	if input.Config != nil {
		return NormalizePortableConfig(*input.Config)
	}
	dataDir, err := ResolveDataDir(input.DataDir)
	if err != nil {
		return PortableConfig{}, err
	}
	cfg, exists, err := LoadPortableConfigRaw(dataDir)
	if err != nil {
		return PortableConfig{}, err
	}
	if !exists {
		return PortableConfig{}, repoConfigError(fmt.Sprintf("未找到配置文件（%s）：请先运行 hyp config set --endpoint <地址> 与 hyp repo add --id <仓库名> --key <访问钥匙>", ConfigPath(dataDir)))
	}
	return NormalizePortableConfig(cfg)
}

// NormalizePortableConfig 校验并归一便携配置：地址合法、上限合法、条目齐全不重复。
func NormalizePortableConfig(cfg PortableConfig) (PortableConfig, error) {
	endpoint, err := NormalizeAccessEndpoint(cfg.Endpoint)
	if err != nil {
		return PortableConfig{}, err
	}
	cfg.Endpoint = endpoint
	if cfg.MaxOutputChars < 0 || cfg.MaxOutputChars > DefaultMaxOutputChars {
		return PortableConfig{}, fmt.Errorf("config.maxOutputChars must be between 1 and %d", DefaultMaxOutputChars)
	}
	if len(cfg.Repos) == 0 {
		return PortableConfig{}, repoConfigError("必须至少注册一条仓库条目（repos）")
	}
	seen := map[string]bool{}
	normalized := make([]RepoEntry, 0, len(cfg.Repos))
	for index := range cfg.Repos {
		entry := cfg.Repos[index]
		entry.ID = strings.TrimSpace(entry.ID)
		entry.Description = strings.TrimSpace(entry.Description)
		entry.Key = strings.TrimSpace(entry.Key)
		if entry.ID == "" {
			return PortableConfig{}, repoConfigError(fmt.Sprintf("第 %d 条仓库条目缺少 id", index+1))
		}
		if seen[entry.ID] {
			return PortableConfig{}, repoConfigError("存在重复的仓库 id：" + entry.ID)
		}
		if entry.Key == "" {
			return PortableConfig{}, repoConfigError("仓库 " + entry.ID + " 缺少访问钥匙（key）")
		}
		seen[entry.ID] = true
		normalized = append(normalized, entry)
	}
	cfg.Repos = normalized
	return cfg, nil
}

// NormalizeAccessEndpoint 归一 HyperCortex 访问地址：去尾部斜杠、必须是纯 http/https 地址。
func NormalizeAccessEndpoint(value string) (string, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(value), "/")
	if endpoint == "" {
		return "", repoConfigError("缺少访问地址（endpoint）：请运行 hyp config set --endpoint http://127.0.0.1:43210")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", repoConfigError("访问地址（endpoint）必须是绝对地址，例如 http://127.0.0.1:43210")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", repoConfigError("访问地址（endpoint）只支持 http/https")
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", repoConfigError("访问地址（endpoint）必须是纯地址，不能携带路径、参数或片段")
	}
	return endpoint, nil
}

// ConfigCompleteness 是便携配置的完整度快照：
// 访问地址已配置且至少注册一条仓库条目才算完整，缺失项逐个点名。
type ConfigCompleteness struct {
	Complete           bool     `json:"complete"`
	Missing            []string `json:"missing"`
	EndpointConfigured bool     `json:"endpointConfigured"`
	RepoConfigured     bool     `json:"repoConfigured"`
}

// CheckCompleteness 评估便携配置是否完整可用（只读，不做归一校验）。
func (cfg PortableConfig) CheckCompleteness() ConfigCompleteness {
	state := ConfigCompleteness{
		EndpointConfigured: strings.TrimSpace(cfg.Endpoint) != "",
		RepoConfigured:     len(cfg.Repos) > 0,
		Missing:            []string{},
	}
	if !state.EndpointConfigured {
		state.Missing = append(state.Missing, "endpoint")
	}
	if !state.RepoConfigured {
		state.Missing = append(state.Missing, "repos")
	}
	state.Complete = len(state.Missing) == 0
	return state
}

// Resolve 解析动作选择的仓库：必须显式指定仓库条目 id，按 id 精确匹配；不设默认仓库兜底。
func (cfg PortableConfig) Resolve(selector string) (RepoEntry, error) {
	available := make([]string, 0, len(cfg.Repos))
	for _, entry := range cfg.Repos {
		available = append(available, entry.ID)
	}
	id := strings.TrimSpace(selector)
	if id == "" {
		return RepoEntry{}, coded(CodeRepoRequired, "必须显式指定仓库（-r/--repo <仓库id>）；已注册：%s", strings.Join(available, "、"))
	}
	for _, entry := range cfg.Repos {
		if entry.ID == id {
			return entry, nil
		}
	}
	return RepoEntry{}, coded(CodeRepoNotRegistered, "未注册的仓库：%s（已注册：%s）", id, strings.Join(available, "、"))
}

// effectiveMaxOutputChars 计算本次输出的字符上限：
// 默认上限为底，配置文件可下调；调用参数可在当前上限内再下调。两者越界都快速失败。
func effectiveMaxOutputChars(input ExecutionInput, cfg PortableConfig) (int, error) {
	limit := DefaultMaxOutputChars
	if cfg.MaxOutputChars != 0 {
		if cfg.MaxOutputChars < 1 || cfg.MaxOutputChars > limit {
			return 0, fmt.Errorf("config.maxOutputChars must be between 1 and %d", limit)
		}
		limit = cfg.MaxOutputChars
	}
	if value, ok := input.Arguments["maxOutputChars"]; ok && value != nil {
		parsed, err := intValue(value, "maxOutputChars")
		if err != nil {
			return 0, err
		}
		if parsed < 1 || parsed > limit {
			return 0, fmt.Errorf("argument \"maxOutputChars\" must be between 1 and %d", limit)
		}
		limit = parsed
	}
	return limit, nil
}

func repoConfigError(message string) error {
	return fmt.Errorf("仓库配置无效：%s", message)
}
