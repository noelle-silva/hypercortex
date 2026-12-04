package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	hypcli "hyp-cli"
	"hyp-cli/internal/hypcore"
)

// IO 封装 CLI 的标准输入输出，便于单元测试完整捕获与注入。
type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// Run 是 hyp CLI 的主入口，返回标准进程退出码（0 成功，1 失败）。
func Run(ctx context.Context, args []string, ioStreams IO) int {
	if len(args) == 0 {
		printRootHelp(ioStreams.Stdout)
		return 0
	}

	// 顶层快捷选项：--version / -v / --help / -h
	if len(args) == 1 {
		switch args[0] {
		case "--version", "-v", "version":
			fmt.Fprintf(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
			return 0
		case "--help", "-h", "help":
			printRootHelp(ioStreams.Stdout)
			return 0
		}
	}

	// 提取前置全局标志（如 `hyp --data-dir X --json note search ...`），
	// 并将其与子命令后的参数合并给具体处理器。
	group, subArgs, preFlags, err := extractCommandHead(args)
	if err != nil {
		return writeCLIError(ioStreams, "", "", false, err)
	}
	if group == "" {
		if hasFlag(preFlags, "--help", "-h") {
			printRootHelp(ioStreams.Stdout)
			return 0
		}
		if hasFlag(preFlags, "--version", "-v") {
			fmt.Fprintf(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
			return 0
		}
		printRootHelp(ioStreams.Stdout)
		return 0
	}

	combined := append(append([]string{}, preFlags...), subArgs...)
	switch strings.ToLower(group) {
	case "help":
		return runHelp(subArgs, ioStreams)
	case "version":
		return runVersionGroup(ctx, combined, ioStreams)
	case "config":
		return runConfigGroup(combined, ioStreams)
	case "repo", "repos":
		return runRepoGroup(ctx, combined, ioStreams)
	case "note", "notes":
		return runNoteGroup(ctx, combined, ioStreams)
	case "face", "faces":
		return runFaceGroup(ctx, combined, ioStreams)
	case "asset", "assets":
		return runAssetGroup(ctx, combined, ioStreams)
	case "fav", "favorite", "favorites":
		return runFavoritesGroup(ctx, combined, ioStreams)
	case "trash":
		return runTrashGroup(ctx, combined, ioStreams)
	case "exec":
		return runExecCommand(ctx, combined, ioStreams)
	default:
		jsonMode := hasFlag(combined, "--json", "")
		return writeCLIError(ioStreams, "", "", jsonMode, fmt.Errorf("unknown command %q (run 'hyp --help' for usage)", group))
	}
}

// extractCommandHead 识别第一个非标志位置参数作为顶层命令组，并把其前面的全局标志保留下来。
func extractCommandHead(args []string) (group string, rest []string, preFlags []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1], args[i+2:], preFlags, nil
			}
			return "", nil, preFlags, nil
		}
		if arg == "--version" || arg == "-v" {
			preFlags = append(preFlags, arg)
			continue
		}
		if strings.HasPrefix(arg, "--") && len(arg) > 2 {
			body := arg[2:]
			name := body
			hasInline := false
			if eq := strings.IndexByte(body, '='); eq >= 0 {
				name = body[:eq]
				hasInline = true
			}
			if spec, ok := lookupGlobalSpec(name); ok {
				preFlags = append(preFlags, arg)
				if spec.kind != flagBool && !hasInline {
					if i+1 >= len(args) {
						return "", nil, nil, fmt.Errorf("flag --%s requires a value", name)
					}
					i++
					preFlags = append(preFlags, args[i])
				}
				continue
			}
			return "", nil, nil, fmt.Errorf("unknown global flag: --%s", name)
		}
		if strings.HasPrefix(arg, "-") && len(arg) == 2 && arg != "-" {
			short := arg[1:]
			if spec, ok := lookupGlobalShort(short); ok {
				preFlags = append(preFlags, arg)
				if spec.kind != flagBool {
					if i+1 >= len(args) {
						return "", nil, nil, fmt.Errorf("flag -%s requires a value", short)
					}
					i++
					preFlags = append(preFlags, args[i])
				}
				continue
			}
			return "", nil, nil, fmt.Errorf("unknown global flag: -%s", short)
		}
		return arg, args[i+1:], preFlags, nil
	}
	return "", nil, preFlags, nil
}

func lookupGlobalSpec(name string) (flagSpec, bool) {
	for _, spec := range globalFlagSpecs {
		if spec.name == name {
			return spec, true
		}
	}
	return flagSpec{}, false
}

func lookupGlobalShort(short string) (flagSpec, bool) {
	for _, spec := range globalFlagSpecs {
		if spec.short == short {
			return spec, true
		}
	}
	return flagSpec{}, false
}

func hasFlag(args []string, longName string, shortName string) bool {
	for _, arg := range args {
		if longName != "" && (arg == longName || strings.HasPrefix(arg, longName+"=")) {
			return true
		}
		if shortName != "" && arg == shortName {
			return true
		}
	}
	return false
}

// splitSubcommand 从命令组参数中取出子命令名，同时保留前置全局标志。
func splitSubcommand(args []string) (sub string, rest []string, err error) {
	sub, tail, pre, err := extractCommandHead(args)
	if err != nil {
		return "", nil, err
	}
	return sub, append(pre, tail...), nil
}

// buildCoreInput 从已解析的全局标志与业务参数构造 hypcore.ExecutionInput。
func buildCoreInput(action string, pf *parsedFlags, arguments map[string]any) (hypcore.ExecutionInput, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	arguments["action"] = action
	if pf.has("repo") {
		arguments["repo"] = pf.str("repo")
	}
	if pf.has("max-output-chars") {
		val, err := pf.intVal("max-output-chars")
		if err != nil {
			return hypcore.ExecutionInput{}, err
		}
		arguments["maxOutputChars"] = val
	}
	timeoutMs := 0
	if pf.has("timeout-ms") {
		val, err := pf.intVal("timeout-ms")
		if err != nil {
			return hypcore.ExecutionInput{}, err
		}
		if val < 1 {
			return hypcore.ExecutionInput{}, fmt.Errorf("flag --timeout-ms must be greater than zero")
		}
		timeoutMs = val
		arguments["timeoutMs"] = val
	}
	if pf.has("description") {
		arguments["description"] = pf.str("description")
	}
	return hypcore.ExecutionInput{
		Arguments: arguments,
		DataDir:   pf.str("data-dir"),
		TimeoutMs: timeoutMs,
	}, nil
}

// executeAction 调用统一核心引擎并按文本或 --json 模式写出结果。
func executeAction(ctx context.Context, ioStreams IO, action string, pf *parsedFlags, arguments map[string]any) int {
	input, err := buildCoreInput(action, pf, arguments)
	if err != nil {
		return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), err)
	}
	output := hypcore.Execute(ctx, input)
	return writeCoreOutput(ioStreams, output, pf.flagBool("json"))
}

func writeCoreOutput(ioStreams IO, output hypcore.ExecutionOutput, jsonMode bool) int {
	if jsonMode {
		enc := json.NewEncoder(ioStreams.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(output)
		if output.Status != hypcore.StatusSuccess {
			return 1
		}
		return 0
	}
	target := ioStreams.Stdout
	exitCode := 0
	if output.Status != hypcore.StatusSuccess {
		target = ioStreams.Stderr
		exitCode = 1
	}
	content := strings.TrimRight(output.Content, "\n")
	if content != "" {
		fmt.Fprintln(target, content)
	}
	return exitCode
}

func writeCLIError(ioStreams IO, action string, repo string, jsonMode bool, err error) int {
	msg := err.Error()
	meta := map[string]any{"error": msg}
	if action != "" {
		meta["action"] = action
	}
	if repo != "" {
		meta["repo"] = repo
	}
	parts := []string{"[hyp]"}
	if action != "" {
		parts = append(parts, "action="+action)
	}
	if repo != "" {
		parts = append(parts, "repo="+repo)
	}
	output := hypcore.ExecutionOutput{
		Status:   hypcore.StatusFailed,
		Content:  msg + "\n" + strings.Join(parts, " "),
		Error:    msg,
		Metadata: meta,
	}
	return writeCoreOutput(ioStreams, output, jsonMode)
}

func runHelp(args []string, ioStreams IO) int {
	if len(args) == 0 {
		printRootHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(args[0]) {
	case "config":
		printConfigHelp(ioStreams.Stdout)
	case "repo", "repos":
		printRepoHelp(ioStreams.Stdout)
	case "note", "notes":
		printNoteHelp(ioStreams.Stdout)
	case "face", "faces":
		printFaceHelp(ioStreams.Stdout)
	case "version":
		printVersionHelp(ioStreams.Stdout)
	case "asset", "assets":
		printAssetHelp(ioStreams.Stdout)
	case "fav", "favorite", "favorites":
		printFavoritesHelp(ioStreams.Stdout)
	case "trash":
		printTrashHelp(ioStreams.Stdout)
	case "exec":
		printExecHelp(ioStreams.Stdout)
	default:
		fmt.Fprintf(ioStreams.Stderr, "unknown help topic %q\n\n", args[0])
		printRootHelp(ioStreams.Stderr)
		return 1
	}
	return 0
}

func printRootHelp(w io.Writer) {
	fmt.Fprintf(w, `hyp %s - HyperCortex 知识库统一读写 CLI

用法:
  hyp [全局选项] <命令组> <子命令> [参数...]

命令组:
  config    管理便携配置（访问地址、默认仓库、输出上限、数据目录路径）
  repo      管理本地仓库密钥清单（list / add / remove / default）
  note      笔记读写（search / read / relations / create / write / patch-face / update-meta）
  face      面管理（kinds / order / settings / delete）
  version   CLI 版本与笔记版本快照（无参数查 CLI 版本；list / read / publish 管笔记版本）
  asset     附件管理（search / list / upload / update-meta）
  fav       收藏夹管理（list / create-folder / update-folder / add / remove / move）
  trash     回收站只读查看（list）
  exec      按原始动作名直接以 JSON 入参调用任意 26 项能力

全局选项:
  --data-dir <DIR>          覆盖便携数据目录（默认 <exe所在目录>/hyp-data，也可用 HYP_DATA_DIR）
  -r, --repo <ID>           指定目标仓库 id（省略时使用默认仓库）
  --max-output-chars <N>    下调本次正文输出字符数上限
  --timeout-ms <N>          单次 HTTP 请求超时（毫秒）
  --description <TEXT>      调用原因备注（仅记录于元数据）
  --json                    以结构化 JSON 输出结果（含 status/content/error/metadata）
  -v, --version             输出版本号
  -h, --help                显示帮助信息

查看子命令帮助:
  hyp help <命令组>   或   hyp <命令组> --help
`, hypcli.Version())
}
