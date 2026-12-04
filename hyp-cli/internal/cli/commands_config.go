package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runConfigGroup(args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "config", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printConfigHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "path":
		return runConfigPath(rest, ioStreams)
	case "show":
		return runConfigShow(rest, ioStreams)
	case "set":
		return runConfigSet(rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "config", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown config subcommand %q", sub))
	}
}

func runConfigPath(args []string, ioStreams IO) int {
	pf, err := parseFlags(args, nil)
	if err != nil {
		return writeCLIError(ioStreams, "config_path", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printConfigHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "config_path", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "config_path", "", pf.flagBool("json"), err)
	}
	cfgPath := hypcore.ConfigPath(dataDir)
	_, exists, _ := hypcore.LoadPortableConfigRaw(dataDir)
	content := fmt.Sprintf("数据目录：%s\n配置文件：%s\n已初始化：%t\n[hyp] action=config_path repo=local", dataDir, cfgPath, exists)
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: content,
		Metadata: map[string]any{
			"action":     "config_path",
			"dataDir":    dataDir,
			"configPath": cfgPath,
			"exists":     exists,
		},
	}, pf.flagBool("json"))
}

func runConfigShow(args []string, ioStreams IO) int {
	pf, err := parseFlags(args, nil)
	if err != nil {
		return writeCLIError(ioStreams, "config_show", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printConfigHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "config_show", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "config_show", "", pf.flagBool("json"), err)
	}
	cfg, exists, err := hypcore.LoadPortableConfigRaw(dataDir)
	if err != nil {
		return writeCLIError(ioStreams, "config_show", "", pf.flagBool("json"), err)
	}
	effectiveLimit := hypcore.DefaultMaxOutputChars
	if cfg.MaxOutputChars > 0 {
		effectiveLimit = cfg.MaxOutputChars
	}

	var b strings.Builder
	b.WriteString("## 便携配置\n\n")
	fmt.Fprintf(&b, "- 数据目录：%s\n", dataDir)
	fmt.Fprintf(&b, "- 配置文件：%s\n", hypcore.ConfigPath(dataDir))
	if !exists {
		b.WriteString("- 状态：尚未初始化\n")
	} else {
		fmt.Fprintf(&b, "- 访问地址：%s\n", displayOrEmpty(cfg.Endpoint))
		fmt.Fprintf(&b, "- 默认仓库：%s\n", displayOrEmpty(cfg.DefaultRepo))
		fmt.Fprintf(&b, "- 最大输出字符数：%d\n", effectiveLimit)
		fmt.Fprintf(&b, "- 已注册仓库数：%d\n", len(cfg.Repos))
		for _, r := range cfg.Repos {
			line := fmt.Sprintf("  - %s", r.ID)
			if r.ID == cfg.DefaultRepo {
				line += "（默认）"
			}
			if r.Description != "" {
				line += "：" + r.Description
			}
			if r.Key != "" {
				line += " [已配置钥匙]"
			} else {
				line += " [缺少钥匙]"
			}
			b.WriteString(line + "\n")
		}
	}
	b.WriteString(fmt.Sprintf("[hyp] action=config_show repo=local exists=%t repos=%d", exists, len(cfg.Repos)))

	// 元数据严禁泄露原始访问钥匙。
	safeRepos := make([]map[string]any, 0, len(cfg.Repos))
	for _, r := range cfg.Repos {
		safeRepos = append(safeRepos, map[string]any{
			"id":          r.ID,
			"description": r.Description,
			"hasKey":      strings.TrimSpace(r.Key) != "",
		})
	}
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: b.String(),
		Metadata: map[string]any{
			"action":         "config_show",
			"dataDir":        dataDir,
			"configPath":     hypcore.ConfigPath(dataDir),
			"exists":         exists,
			"endpoint":       cfg.Endpoint,
			"defaultRepo":    cfg.DefaultRepo,
			"maxOutputChars": effectiveLimit,
			"repos":          safeRepos,
		},
	}, pf.flagBool("json"))
}

func runConfigSet(args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "endpoint", kind: flagString},
		{name: "default-repo", kind: flagString},
		{name: "max-output-chars", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "config_set", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printConfigHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if !pf.has("endpoint") && !pf.has("default-repo") && !pf.has("max-output-chars") {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("at least one of --endpoint, --default-repo, --max-output-chars is required"))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), err)
	}
	cfg, _, err := hypcore.LoadPortableConfigRaw(dataDir)
	if err != nil {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), err)
	}
	if pf.has("endpoint") {
		endpoint, err := hypcore.NormalizeAccessEndpoint(pf.str("endpoint"))
		if err != nil {
			return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), err)
		}
		cfg.Endpoint = endpoint
	}
	if pf.has("default-repo") {
		def := strings.TrimSpace(pf.str("default-repo"))
		if def == "" {
			return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("--default-repo must not be empty"))
		}
		if len(cfg.Repos) > 0 && !containsRepo(cfg.Repos, def) {
			return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("默认仓库 %q 尚未在仓库条目中注册", def))
		}
		cfg.DefaultRepo = def
	}
	if pf.has("max-output-chars") {
		limit, err := pf.intVal("max-output-chars")
		if err != nil {
			return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), err)
		}
		if limit < 1 || limit > hypcore.DefaultMaxOutputChars {
			return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("--max-output-chars must be between 1 and %d", hypcore.DefaultMaxOutputChars))
		}
		cfg.MaxOutputChars = limit
	}
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), err)
	}
	content := fmt.Sprintf("已更新配置：%s\n[hyp] action=config_set repo=local", hypcore.ConfigPath(dataDir))
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: content,
		Metadata: map[string]any{
			"action":         "config_set",
			"configPath":     hypcore.ConfigPath(dataDir),
			"endpoint":       cfg.Endpoint,
			"defaultRepo":    cfg.DefaultRepo,
			"maxOutputChars": cfg.MaxOutputChars,
		},
	}, pf.flagBool("json"))
}

func runRepoGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "repo", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printRepoHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		pf, err := parseFlags(rest, nil)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListRepos, "", hasFlag(rest, "--json", ""), err)
		}
		if pf.flagBool("help") {
			printRepoHelp(ioStreams.Stdout)
			return 0
		}
		if len(pf.position) > 0 {
			return writeCLIError(ioStreams, hypcore.ActionListRepos, "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListRepos, pf, map[string]any{})
	case "add":
		return runRepoAdd(rest, ioStreams)
	case "remove", "rm":
		return runRepoRemove(rest, ioStreams)
	case "default":
		return runRepoDefault(rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "repo", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown repo subcommand %q", sub))
	}
}

func runRepoAdd(args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "id", kind: flagString},
		{name: "key", kind: flagString},
		{name: "desc", kind: flagString},
		{name: "default", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "repo_add", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRepoHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	id := strings.TrimSpace(pf.str("id"))
	key := strings.TrimSpace(pf.str("key"))
	desc := strings.TrimSpace(pf.str("desc"))
	if id == "" {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), fmt.Errorf("flag --id is required"))
	}
	if key == "" {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), fmt.Errorf("flag --key is required"))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), err)
	}
	cfg, _, err := hypcore.LoadPortableConfigRaw(dataDir)
	if err != nil {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), err)
	}

	updated := false
	for i := range cfg.Repos {
		if strings.TrimSpace(cfg.Repos[i].ID) == id {
			cfg.Repos[i].ID = id
			cfg.Repos[i].Key = key
			if pf.has("desc") {
				cfg.Repos[i].Description = desc
			}
			updated = true
			break
		}
	}
	if !updated {
		cfg.Repos = append(cfg.Repos, hypcore.RepoEntry{
			ID:          id,
			Description: desc,
			Key:         key,
		})
	}
	if pf.flagBool("default") || strings.TrimSpace(cfg.DefaultRepo) == "" {
		cfg.DefaultRepo = id
	}
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), err)
	}
	verb := "已注册仓库"
	if updated {
		verb = "已更新仓库"
	}
	content := fmt.Sprintf("%s：%s（默认仓库：%s）\n[hyp] action=repo_add repo=local id=%s default=%s", verb, id, cfg.DefaultRepo, id, cfg.DefaultRepo)
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: content,
		Metadata: map[string]any{
			"action":      "repo_add",
			"id":          id,
			"updated":     updated,
			"defaultRepo": cfg.DefaultRepo,
			"count":       len(cfg.Repos),
		},
	}, pf.flagBool("json"))
}

func runRepoRemove(args []string, ioStreams IO) int {
	specs := []flagSpec{{name: "id", kind: flagString}}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRepoHelp(ioStreams.Stdout)
		return 0
	}
	id := strings.TrimSpace(pf.str("id"))
	if id == "" && len(pf.position) == 1 {
		id = strings.TrimSpace(pf.position[0])
	} else if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if id == "" {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), fmt.Errorf("flag --id is required"))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), err)
	}
	cfg, exists, err := hypcore.LoadPortableConfigRaw(dataDir)
	if err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), err)
	}
	if !exists {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), fmt.Errorf("配置文件尚未初始化"))
	}
	next := make([]hypcore.RepoEntry, 0, len(cfg.Repos))
	removed := false
	for _, entry := range cfg.Repos {
		if strings.TrimSpace(entry.ID) == id {
			removed = true
			continue
		}
		next = append(next, entry)
	}
	if !removed {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), fmt.Errorf("未找到仓库：%s", id))
	}
	cfg.Repos = next
	if cfg.DefaultRepo == id {
		if len(cfg.Repos) > 0 {
			cfg.DefaultRepo = cfg.Repos[0].ID
		} else {
			cfg.DefaultRepo = ""
		}
	}
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), err)
	}
	content := fmt.Sprintf("已移除仓库：%s（当前默认仓库：%s）\n[hyp] action=repo_remove repo=local id=%s count=%d", id, displayOrEmpty(cfg.DefaultRepo), id, len(cfg.Repos))
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: content,
		Metadata: map[string]any{
			"action":      "repo_remove",
			"id":          id,
			"defaultRepo": cfg.DefaultRepo,
			"count":       len(cfg.Repos),
		},
	}, pf.flagBool("json"))
}

func runRepoDefault(args []string, ioStreams IO) int {
	specs := []flagSpec{{name: "id", kind: flagString}}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "repo_default", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRepoHelp(ioStreams.Stdout)
		return 0
	}
	id := strings.TrimSpace(pf.str("id"))
	if id == "" && len(pf.position) == 1 {
		id = strings.TrimSpace(pf.position[0])
	} else if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if id == "" {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), fmt.Errorf("flag --id is required"))
	}
	dataDir, err := hypcore.ResolveDataDir(pf.str("data-dir"))
	if err != nil {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), err)
	}
	cfg, exists, err := hypcore.LoadPortableConfigRaw(dataDir)
	if err != nil {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), err)
	}
	if !exists || !containsRepo(cfg.Repos, id) {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), fmt.Errorf("未注册的仓库：%s", id))
	}
	cfg.DefaultRepo = id
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "repo_default", "", pf.flagBool("json"), err)
	}
	content := fmt.Sprintf("默认仓库已切换为：%s\n[hyp] action=repo_default repo=local default=%s", id, id)
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: content,
		Metadata: map[string]any{
			"action":      "repo_default",
			"defaultRepo": id,
		},
	}, pf.flagBool("json"))
}

func containsRepo(repos []hypcore.RepoEntry, id string) bool {
	for _, entry := range repos {
		if strings.TrimSpace(entry.ID) == id {
			return true
		}
	}
	return false
}

func displayOrEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "（未设置）"
	}
	return value
}

func printConfigHelp(w io.Writer) {
	fmt.Fprint(w, `hyp config - 管理便携数据目录与配置

用法:
  hyp config path
  hyp config show
  hyp config set [--endpoint URL] [--default-repo ID] [--max-output-chars N]

说明:
  配置默认存储在可执行文件同级目录的 hyp-data/config.json，不写入系统全局目录。
  可通过全局选项 --data-dir 或环境变量 HYP_DATA_DIR 覆盖数据目录位置。
`)
}

func printRepoHelp(w io.Writer) {
	fmt.Fprint(w, `hyp repo - 管理已注册仓库条目（本地配置，不泄露访问钥匙）

用法:
  hyp repo list
  hyp repo add --id <ID> --key <KEY> [--desc <DESC>] [--default]
  hyp repo remove --id <ID>
  hyp repo default --id <ID>
`)
}
