package hypcore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func decodeConfig(t *testing.T, payload string) PortableConfig {
	t.Helper()
	var cfg PortableConfig
	dec := json.NewDecoder(strings.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		t.Fatalf("decode failed unexpectedly: %v", err)
	}
	return cfg
}

func TestNormalizePortableConfigEntries(t *testing.T) {
	raw := decodeConfig(t, `{"endpoint":" http://127.0.0.1:1234/ ","repos":[{"id":" 笔记 ","description":" 描述 ","key":" secret "}]}`)

	cfg, err := NormalizePortableConfig(raw)
	if err != nil {
		t.Fatalf("NormalizePortableConfig failed: %v", err)
	}
	if cfg.Endpoint != "http://127.0.0.1:1234" {
		t.Fatalf("endpoint = %q", cfg.Endpoint)
	}
	if len(cfg.Repos) != 1 {
		t.Fatalf("config = %#v", cfg)
	}
	if cfg.Repos[0].ID != "笔记" || cfg.Repos[0].Description != "描述" || cfg.Repos[0].Key != "secret" {
		t.Fatalf("entry = %#v", cfg.Repos[0])
	}
	if _, err := cfg.Resolve(""); err == nil || errorCode(err) != CodeRepoRequired || !strings.Contains(err.Error(), "已注册：笔记") {
		t.Fatalf("resolve empty err = %v, code = %q", err, errorCode(err))
	}
	entry, err := cfg.Resolve("笔记")
	if err != nil || entry.Key != "secret" {
		t.Fatalf("resolve explicit = %#v, err = %v", entry, err)
	}
	if _, err := cfg.Resolve("未注册"); err == nil || !strings.Contains(err.Error(), "已注册：笔记") || errorCode(err) != CodeRepoNotRegistered {
		t.Fatalf("resolve unknown err = %v, code = %q", err, errorCode(err))
	}
}

func TestLoadPortableConfigRejectsInvalidPayloads(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"missing endpoint", `{"repos":[{"id":"notes","key":"k"}]}`, "缺少访问地址"},
		{"bad scheme", `{"endpoint":"ftp://127.0.0.1:1","repos":[{"id":"notes","key":"k"}]}`, "只支持 http/https"},
		{"endpoint with path", `{"endpoint":"http://127.0.0.1:1/rpc","repos":[{"id":"notes","key":"k"}]}`, "纯地址"},
		{"empty repos", `{"endpoint":"http://127.0.0.1:1","repos":[]}`, "至少注册一条仓库条目"},
		{"duplicate id", `{"endpoint":"http://127.0.0.1:1","repos":[{"id":"a","key":"k"},{"id":"a","key":"k2"}]}`, "重复的仓库 id"},
		{"missing key", `{"endpoint":"http://127.0.0.1:1","repos":[{"id":"a"}]}`, "缺少访问钥匙"},
		{"legacy defaultRepo rejected", `{"endpoint":"http://127.0.0.1:1","defaultRepo":"a","repos":[{"id":"a","key":"k"}]}`, "格式无效"},
		{"unknown entry field", `{"endpoint":"http://127.0.0.1:1","repos":[{"id":"a","key":"k","oops":1}]}`, "格式无效"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(ConfigPath(dir), []byte(tc.payload), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := loadValidatedConfig(ExecutionInput{DataDir: dir})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestSaveAndLoadPortableConfigRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hyp-data")
	cfg := PortableConfig{
		Endpoint:       "http://127.0.0.1:43210",
		MaxOutputChars: 12000,
		Repos: []RepoEntry{
			{ID: "notes", Description: "主力", Key: "secret-1"},
		},
	}
	if err := SavePortableConfig(dir, cfg); err != nil {
		t.Fatalf("SavePortableConfig failed: %v", err)
	}
	// 第二次保存覆盖同文件必须成功（含 Windows 原子替换路径）。
	cfg.Repos = append(cfg.Repos, RepoEntry{ID: "work", Description: "工作", Key: "secret-2"})
	if err := SavePortableConfig(dir, cfg); err != nil {
		t.Fatalf("second SavePortableConfig failed: %v", err)
	}

	loaded, exists, err := LoadPortableConfigRaw(dir)
	if err != nil || !exists {
		t.Fatalf("LoadPortableConfigRaw = (%#v, %v, %v)", loaded, exists, err)
	}
	if len(loaded.Repos) != 2 || loaded.MaxOutputChars != 12000 {
		t.Fatalf("loaded = %#v", loaded)
	}
}

func TestResolveDataDirPrecedence(t *testing.T) {
	envDir := filepath.Join(t.TempDir(), "from-env")
	t.Setenv(DataDirEnvVar, envDir)

	resolved, err := ResolveDataDir("")
	if err != nil || resolved != envDir {
		t.Fatalf("from env = (%q, %v), want %q", resolved, err, envDir)
	}
	explicit := filepath.Join(t.TempDir(), "from-flag")
	resolved, err = ResolveDataDir(explicit)
	if err != nil || resolved != explicit {
		t.Fatalf("from explicit = (%q, %v), want %q", resolved, err, explicit)
	}
}

func TestCheckCompleteness(t *testing.T) {
	cases := []struct {
		name     string
		cfg      PortableConfig
		complete bool
		missing  []string
	}{
		{"full", PortableConfig{Endpoint: "http://127.0.0.1:1", Repos: []RepoEntry{{ID: "notes", Key: "k"}}}, true, nil},
		{"no endpoint", PortableConfig{Repos: []RepoEntry{{ID: "notes", Key: "k"}}}, false, []string{"endpoint"}},
		{"no repos", PortableConfig{Endpoint: "http://127.0.0.1:1"}, false, []string{"repos"}},
		{"blank endpoint with spaces", PortableConfig{Endpoint: "   ", Repos: []RepoEntry{{ID: "notes", Key: "k"}}}, false, []string{"endpoint"}},
		{"both missing", PortableConfig{}, false, []string{"endpoint", "repos"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.cfg.CheckCompleteness()
			if got.Complete != tc.complete {
				t.Fatalf("complete = %t, want %t", got.Complete, tc.complete)
			}
			if strings.Join(got.Missing, ",") != strings.Join(tc.missing, ",") {
				t.Fatalf("missing = %#v, want %#v", got.Missing, tc.missing)
			}
			if got.EndpointConfigured != (tc.cfg.Endpoint != "" && strings.TrimSpace(tc.cfg.Endpoint) != "") {
				t.Fatalf("endpointConfigured = %t", got.EndpointConfigured)
			}
			if got.RepoConfigured != (len(tc.cfg.Repos) > 0) {
				t.Fatalf("repoConfigured = %t", got.RepoConfigured)
			}
		})
	}
}

func TestEffectiveMaxOutputCharsAppliesConfigAndArgument(t *testing.T) {
	baseCfg := PortableConfig{}
	if limit, err := effectiveMaxOutputChars(ExecutionInput{}, baseCfg); err != nil || limit != DefaultMaxOutputChars {
		t.Fatalf("base limit = %d, err = %v", limit, err)
	}
	lowerCfg := PortableConfig{MaxOutputChars: 1000}
	if limit, err := effectiveMaxOutputChars(ExecutionInput{}, lowerCfg); err != nil || limit != 1000 {
		t.Fatalf("config limit = %d, err = %v", limit, err)
	}
	argLowered := ExecutionInput{Arguments: map[string]any{"maxOutputChars": 500}}
	if limit, err := effectiveMaxOutputChars(argLowered, lowerCfg); err != nil || limit != 500 {
		t.Fatalf("argument limit = %d, err = %v", limit, err)
	}
	exceedingCfg := PortableConfig{MaxOutputChars: 60000}
	if _, err := effectiveMaxOutputChars(ExecutionInput{}, exceedingCfg); err == nil || !strings.Contains(err.Error(), "between 1 and 50000") {
		t.Fatalf("config err = %v", err)
	}
	exceedingArg := ExecutionInput{Arguments: map[string]any{"maxOutputChars": 2000}}
	if _, err := effectiveMaxOutputChars(exceedingArg, lowerCfg); err == nil || !strings.Contains(err.Error(), "between 1 and 1000") {
		t.Fatalf("argument err = %v", err)
	}
	zeroArg := ExecutionInput{Arguments: map[string]any{"maxOutputChars": 0}}
	if _, err := effectiveMaxOutputChars(zeroArg, baseCfg); err == nil || !strings.Contains(err.Error(), "between 1 and 50000") {
		t.Fatalf("zero err = %v", err)
	}
}
