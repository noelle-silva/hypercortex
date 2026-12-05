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
		return runUnknownSubcommand(ioStreams, "config", sub, rest)
	}
}

func runConfigPath(args []string, ioStreams IO) int {
	pf, err := parseFlags(args, nil)
	if err != nil {
		return writeCLIError(ioStreams, "config_path", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printConfigPathHelp(ioStreams.Stdout)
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
		printConfigShowHelp(ioStreams.Stdout)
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
	completeness := cfg.CheckCompleteness()

	var b strings.Builder
	b.WriteString("## 便携配置\n\n")
	fmt.Fprintf(&b, "- 数据目录：%s\n", dataDir)
	fmt.Fprintf(&b, "- 配置文件：%s\n", hypcore.ConfigPath(dataDir))
	if !exists {
		b.WriteString("- 状态：尚未初始化\n")
	} else {
		fmt.Fprintf(&b, "- 访问地址：%s\n", displayOrEmpty(cfg.Endpoint))
		fmt.Fprintf(&b, "- 最大输出字符数：%d\n", effectiveLimit)
		fmt.Fprintf(&b, "- 已注册仓库数：%d\n", len(cfg.Repos))
		for _, r := range cfg.Repos {
			line := fmt.Sprintf("  - %s", r.ID)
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
		if !completeness.Complete {
			b.WriteString(configIncompleteNotice(completeness) + "\n")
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
			"action":           "config_show",
			"dataDir":          dataDir,
			"configPath":       hypcore.ConfigPath(dataDir),
			"exists":           exists,
			"endpoint":         cfg.Endpoint,
			"maxOutputChars":   effectiveLimit,
			"repos":            safeRepos,
			"configComplete":   completeness.Complete,
			"configMissing":    completeness.Missing,
			"endpointComplete": completeness.EndpointConfigured,
			"repoComplete":     completeness.RepoConfigured,
		},
	}, pf.flagBool("json"))
}

// configIncompleteNotice 生成配置不完整的可行动提示：缺失项逐个给出修复命令。
func configIncompleteNotice(state hypcore.ConfigCompleteness) string {
	if state.Complete {
		return ""
	}
	if !state.EndpointConfigured {
		return "⚠ 尚未配置访问地址（endpoint），请运行 hyp config set --endpoint <地址> 后再使用远端命令"
	}
	return "⚠ 尚未注册任何仓库，请运行 hyp repo add --id <仓库id> --key <访问钥匙> 后再使用远端命令"
}

func runConfigSet(args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "endpoint", kind: flagString},
		{name: "max-output-chars", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "config_set", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printConfigSetHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if !pf.has("endpoint") && !pf.has("max-output-chars") {
		return writeCLIError(ioStreams, "config_set", "", pf.flagBool("json"), fmt.Errorf("at least one of --endpoint, --max-output-chars is required"))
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
	completeness := cfg.CheckCompleteness()
	var b strings.Builder
	fmt.Fprintf(&b, "已更新配置：%s\n", hypcore.ConfigPath(dataDir))
	if !completeness.Complete {
		b.WriteString(configIncompleteNotice(completeness) + "\n")
	}
	b.WriteString("[hyp] action=config_set repo=local")
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: b.String(),
		Metadata: map[string]any{
			"action":         "config_set",
			"configPath":     hypcore.ConfigPath(dataDir),
			"endpoint":       cfg.Endpoint,
			"maxOutputChars": cfg.MaxOutputChars,
			"configComplete": completeness.Complete,
			"configMissing":  completeness.Missing,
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
			printRepoListHelp(ioStreams.Stdout)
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
	default:
		return runUnknownSubcommand(ioStreams, "repo", sub, rest)
	}
}

func runRepoAdd(args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "id", kind: flagString},
		{name: "key", kind: flagString},
		{name: "desc", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "repo_add", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRepoAddHelp(ioStreams.Stdout)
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
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "repo_add", "", pf.flagBool("json"), err)
	}
	verb := "已注册仓库"
	if updated {
		verb = "已更新仓库"
	}
	completeness := cfg.CheckCompleteness()
	warnings := completenessWarnings(completeness)
	var b strings.Builder
	fmt.Fprintf(&b, "%s：%s（已注册仓库数：%d）\n", verb, id, len(cfg.Repos))
	if containsString(warnings, "ENDPOINT_MISSING") {
		b.WriteString("⚠ 尚未配置访问地址（endpoint），请运行 hyp config set --endpoint <地址> 后再使用远端命令\n")
	}
	b.WriteString(fmt.Sprintf("[hyp] action=repo_add repo=local id=%s count=%d", id, len(cfg.Repos)))
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: b.String(),
		Metadata: map[string]any{
			"action":         "repo_add",
			"id":             id,
			"updated":        updated,
			"count":          len(cfg.Repos),
			"configComplete": completeness.Complete,
			"configMissing":  completeness.Missing,
			"endpointSet":    completeness.EndpointConfigured,
			"warnings":       warnings,
			"data":           repoMutationData(id, updated, len(cfg.Repos), completeness, warnings),
		},
	}, pf.flagBool("json"))
}

// completenessWarnings 把配置缺失项转成机器可读告警码：
// 保存成功（退出码 0）与配置完整性互不影响，调用方据告警码决定是否需要补配置。
func completenessWarnings(state hypcore.ConfigCompleteness) []string {
	warnings := make([]string, 0, 2)
	if !state.EndpointConfigured {
		warnings = append(warnings, "ENDPOINT_MISSING")
	}
	if !state.RepoConfigured {
		warnings = append(warnings, "NO_REPOS_REGISTERED")
	}
	return warnings
}

// repoMutationData 生成仓库条目变更的结构化 data 视图（--json 顶层 data 与 metadata.data 同源）。
func repoMutationData(id string, updated bool, count int, state hypcore.ConfigCompleteness, warnings []string) map[string]any {
	data := map[string]any{
		"id":             id,
		"count":          count,
		"configComplete": state.Complete,
		"configMissing":  state.Missing,
		"warnings":       warnings,
	}
	if updated {
		data["updated"] = true
	}
	return data
}

func runRepoRemove(args []string, ioStreams IO) int {
	specs := []flagSpec{{name: "id", kind: flagString}}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRepoRemoveHelp(ioStreams.Stdout)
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
	if err := hypcore.SavePortableConfig(dataDir, cfg); err != nil {
		return writeCLIError(ioStreams, "repo_remove", "", pf.flagBool("json"), err)
	}
	completeness := cfg.CheckCompleteness()
	warnings := completenessWarnings(completeness)
	var b strings.Builder
	fmt.Fprintf(&b, "已移除仓库：%s（剩余仓库数：%d）\n", id, len(cfg.Repos))
	if len(warnings) > 0 {
		b.WriteString(configIncompleteNotice(completeness) + "\n")
	}
	b.WriteString(fmt.Sprintf("[hyp] action=repo_remove repo=local id=%s count=%d", id, len(cfg.Repos)))
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:  hypcore.StatusSuccess,
		Content: b.String(),
		Metadata: map[string]any{
			"action":         "repo_remove",
			"id":             id,
			"count":          len(cfg.Repos),
			"configComplete": completeness.Complete,
			"configMissing":  completeness.Missing,
			"warnings":       warnings,
			"data":           repoMutationData(id, false, len(cfg.Repos), completeness, warnings),
		},
	}, pf.flagBool("json"))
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
  hyp config set [--endpoint URL] [--max-output-chars N]

说明:
  配置默认存储在可执行文件同级目录的 hyp-data/config.json，不写入系统全局目录。
  可通过全局选项 --data-dir 或环境变量 HYP_DATA_DIR 覆盖数据目录位置。

子命令帮助:
  hyp config path --help   数据目录与配置文件路径解析顺序
  hyp config show --help   配置展示字段与完整度标记
  hyp config set --help    endpoint / 输出上限的修改规则
`)
}

func printConfigPathHelp(w io.Writer) {
	fmt.Fprint(w, `hyp config path - 输出数据目录与配置文件路径

用法:
  hyp config path [--data-dir <DIR>]

选项:
  --data-dir <DIR>  临时覆盖数据目录（全局选项）

说明:
  数据目录解析优先级：--data-dir 显式参数 > HYP_DATA_DIR 环境变量 > 可执行文件同级的 hyp-data/。

输出:
  正文列出数据目录、配置文件路径与是否已初始化；
  --json 的 metadata 包含 dataDir / configPath / exists。

示例:
  hyp config path
  hyp config path --data-dir D:\hyp-data
`)
}

func printConfigShowHelp(w io.Writer) {
	fmt.Fprint(w, `hyp config show - 查看当前便携配置（永不输出访问钥匙原文）

用法:
  hyp config show [--data-dir <DIR>]

选项:
  --data-dir <DIR>  临时覆盖数据目录（全局选项）

输出:
  正文列出访问地址、最大输出字符数、已注册仓库（标注钥匙是否已配置）；
  配置不完整时附带可行动的修复提示。
  --json 的 metadata 包含：
    endpoint、maxOutputChars、repos（每项含 id / description / hasKey）、
    configComplete（是否同时具备 endpoint 且至少 1 条仓库）、configMissing（缺失项清单）

示例:
  hyp config show
  hyp config show --json
`)
}

func printConfigSetHelp(w io.Writer) {
	fmt.Fprint(w, `hyp config set - 修改访问地址与单次输出字符上限

用法:
  hyp config set [--endpoint <URL>] [--max-output-chars <N>] [--data-dir <DIR>]

选项:
  --endpoint <URL>          HyperCortex 外部访问地址；必须是纯 http/https 绝对地址
                            （如 http://127.0.0.1:43210），不能携带路径、参数或片段
  --max-output-chars <N>    单次正文输出字符上限；取值 1..50000
  --data-dir <DIR>          临时覆盖数据目录（全局选项）

说明:
  --endpoint 与 --max-output-chars 至少要传一个。
  保存后若配置仍不完整（缺少 endpoint 或没有任何仓库），正文会附带修复提示；
  --json 的 metadata.configComplete 标明是否完整，metadata.configMissing 列出缺失项。

示例:
  hyp config set --endpoint http://127.0.0.1:43210
  hyp config set --max-output-chars 20000
`)
}

func printRepoHelp(w io.Writer) {
	fmt.Fprint(w, `hyp repo - 管理已注册仓库条目（本地配置，不泄露访问钥匙）

用法:
  hyp repo list
  hyp repo add --id <ID> --key <KEY> [--desc <DESC>]
  hyp repo remove --id <ID>

说明:
  本工具不设默认仓库；所有访问 HyperCortex 的读写命令均需显式传入 -r/--repo <ID>。

子命令帮助:
  hyp repo list --help     仓库清单字段
  hyp repo add --help      注册 / 更新仓库条目
  hyp repo remove --help   移除仓库条目
`)
}

func printRepoListHelp(w io.Writer) {
	fmt.Fprint(w, `hyp repo list - 查看已注册仓库条目（纯本地，不访问 HyperCortex）

用法:
  hyp repo list [--data-dir <DIR>]

选项:
  --data-dir <DIR>  临时覆盖数据目录（全局选项）

输出:
  正文按注册顺序列出「仓库 id：描述」；钥匙永不进入输出。
  --json 的 metadata.data 包含 {items, total}，每项含 id / description / hasKey。

示例:
  hyp repo list
  hyp repo list --json
`)
}

func printRepoAddHelp(w io.Writer) {
	fmt.Fprint(w, `hyp repo add - 注册或更新一个仓库条目

用法:
  hyp repo add --id <ID> --key <KEY> [--desc <DESC>] [--data-dir <DIR>]

选项:
  --id <ID>      必填，仓库 id（可含中文）；已存在同 id 时更新该条目
  --key <KEY>    必填，该仓库的访问钥匙
  --desc <DESC>  可选，仓库描述；更新已有条目时仅在显式传入时覆盖
  --data-dir <DIR>  临时覆盖数据目录（全局选项）

输出:
  正文说明注册 / 更新结果与仓库总数；
  若尚未配置 endpoint，会附带醒目警告，--json 的 metadata.configComplete 为 false。

示例:
  hyp repo add --id notes --key <访问钥匙> --desc 主力知识库
`)
}

func printRepoRemoveHelp(w io.Writer) {
	fmt.Fprint(w, `hyp repo remove - 移除一个仓库条目（别名：rm，只改本地配置）

用法:
  hyp repo remove --id <ID> [--data-dir <DIR>]
  hyp repo remove <ID> [--data-dir <DIR>]

选项:
  --id <ID>         要移除的仓库 id；也可作为唯一位置参数传入
  --data-dir <DIR>  临时覆盖数据目录（全局选项）

说明:
  移除后若配置不再完整（如已无任何仓库），正文附带修复提示，
  --json 的 metadata.configComplete 标明完整度。

示例:
  hyp repo remove --id work
`)
}
