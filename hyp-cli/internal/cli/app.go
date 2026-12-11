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

// 分层退出码：调用方脚本可只凭退出码区分错误大类，细分类别见 metadata.code。
const (
	ExitOK       = 0 // 成功
	ExitGeneral  = 1 // 其他通用错误（EXECUTION_FAILED / INTERNAL_ERROR / 未知后端错误）
	ExitUsage    = 2 // 参数 / 用法 / 校验错误
	ExitConfig   = 3 // 配置 / 仓库错误
	ExitNetwork  = 4 // 网络 / 超时错误
	ExitNotFound = 5 // 资源不存在
	ExitConflict = 6 // 并发冲突 / 状态冲突
)

// ExitCodeForError 把机器可读错误码映射为进程退出码；空码与未知码归入通用错误（1）。
func ExitCodeForError(code string) int {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "":
		return ExitGeneral
	case hypcore.CodeInvalidArgument, hypcore.CodeUnknownFlag, hypcore.CodeUnknownCommand,
		hypcore.CodeMissingRequiredArgument, hypcore.CodeInvalidJSON, hypcore.CodeConfirmationRequired,
		hypcore.CodeOutputBudgetTooSmall, hypcore.CodeUnknownFaceKind, hypcore.CodeUnknownFaceSetting,
		hypcore.CodeInvalidFaceSetting, hypcore.CodeDuplicateFaceKind, hypcore.CodeUnknownSearchField,
		hypcore.CodePatchNotUnique, hypcore.CodePatchNotFound:
		return ExitUsage
	case hypcore.CodeConfigNotFound, hypcore.CodeConfigInvalid, hypcore.CodeConfigIncomplete,
		hypcore.CodeRepoRequired, hypcore.CodeRepoNotRegistered:
		return ExitConfig
	case hypcore.CodeTimeout, hypcore.CodeConnectionFailed, hypcore.CodeDNSFailed,
		hypcore.CodeNetworkError, hypcore.CodeInvalidResponse:
		return ExitNetwork
	case hypcore.CodeNoteNotFound, hypcore.CodeFaceNotFound, hypcore.CodeVersionNotFound,
		hypcore.CodeFolderNotFound, hypcore.CodeAssetNotFound, hypcore.CodeFileNotFound,
		hypcore.CodeGuideNotFound:
		return ExitNotFound
	case hypcore.CodeVersionConflict, hypcore.CodeDuplicateFavorite:
		return ExitConflict
	default:
		return ExitGeneral
	}
}

// Run 是 hyp CLI 的主入口，返回分层进程退出码（0 成功，2 用法，3 配置/仓库，4 网络，
// 5 资源不存在，6 冲突，1 其他失败）。
func Run(ctx context.Context, args []string, ioStreams IO) int {
	if len(args) == 0 {
		printRootHelp(ioStreams.Stdout)
		return ExitOK
	}

	// 顶层快捷选项：--version / -v / --help / -h
	if len(args) == 1 {
		switch args[0] {
		case "--version", "-v", "version":
			writeFormat(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
			return ExitOK
		case "--help", "-h", "help":
			printRootHelp(ioStreams.Stdout)
			return ExitOK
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
			return ExitOK
		}
		if hasFlag(preFlags, "--version", "-v") {
			writeFormat(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
			return ExitOK
		}
		printRootHelp(ioStreams.Stdout)
		return ExitOK
	}

	combined := append(append([]string{}, preFlags...), subArgs...)
	switch strings.ToLower(group) {
	case "help":
		return runHelp(ctx, subArgs, ioStreams)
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
	case "ref", "refs":
		return runRefGroup(ctx, combined, ioStreams)
	case "guide", "guides":
		return runGuideGroup(ctx, combined, ioStreams)
	case "exec":
		return runExecCommand(ctx, combined, ioStreams)
	default:
		jsonMode := hasFlag(combined, "--json", "")
		return writeCLIError(ioStreams, "", "", jsonMode, hypcore.Errorf(hypcore.CodeUnknownCommand, "unknown command %q (run 'hyp --help' for usage)", group))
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
		var handled bool
		i, preFlags, handled, err = consumeLongGlobalFlag(args, i, preFlags)
		if err != nil {
			return "", nil, nil, err
		}
		if handled {
			continue
		}
		i, preFlags, handled, err = consumeShortGlobalFlag(args, i, preFlags)
		if err != nil {
			return "", nil, nil, err
		}
		if handled {
			continue
		}
		return arg, args[i+1:], preFlags, nil
	}
	return "", nil, preFlags, nil
}

// consumeLongGlobalFlag 识别并消费形如 --name 或 --name=value 的全局标志。
// handled 为 false 表示当前参数不是全局长标志；返回值 index 指向该标志消耗的最后一个参数。
func consumeLongGlobalFlag(args []string, index int, preFlags []string) (int, []string, bool, error) {
	arg := args[index]
	if !strings.HasPrefix(arg, "--") || len(arg) <= 2 {
		return index, preFlags, false, nil
	}
	body := arg[2:]
	name := body
	hasInline := false
	if eq := strings.IndexByte(body, '='); eq >= 0 {
		name = body[:eq]
		hasInline = true
	}
	spec, ok := lookupGlobalSpec(name)
	if !ok {
		message := fmt.Sprintf("unknown global flag: --%s", name)
		// 顶层位置额外接受 --version（它不走 parseFlags，由本函数直接识别），故纳入候选。
		if suggestion := suggestFlagName(name, append(globalFlagNames(), "version")); suggestion != "" {
			message += "; did you mean: --" + suggestion + "?"
		}
		return index, preFlags, true, hypcore.Errorf(hypcore.CodeUnknownFlag, "%s", message)
	}
	preFlags = append(preFlags, arg)
	if spec.kind != flagBool && !hasInline {
		if index+1 >= len(args) {
			return index, preFlags, true, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag --%s requires a value", name)
		}
		index++
		preFlags = append(preFlags, args[index])
	}
	return index, preFlags, true, nil
}

// consumeShortGlobalFlag 识别并消费形如 -x 的全局短标志。
func consumeShortGlobalFlag(args []string, index int, preFlags []string) (int, []string, bool, error) {
	arg := args[index]
	if !strings.HasPrefix(arg, "-") || len(arg) != 2 || arg == "-" {
		return index, preFlags, false, nil
	}
	short := arg[1:]
	spec, ok := lookupGlobalShort(short)
	if !ok {
		return index, preFlags, true, hypcore.Errorf(hypcore.CodeUnknownFlag, "unknown global flag: -%s", short)
	}
	preFlags = append(preFlags, arg)
	if spec.kind != flagBool {
		if index+1 >= len(args) {
			return index, preFlags, true, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag -%s requires a value", short)
		}
		index++
		preFlags = append(preFlags, args[index])
	}
	return index, preFlags, true, nil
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

// globalFlagNames 返回全部全局长标志名，供未知全局标志做编辑距离提示。
func globalFlagNames() []string {
	names := make([]string, 0, len(globalFlagSpecs))
	for _, spec := range globalFlagSpecs {
		names = append(names, spec.name)
	}
	return names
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
			return hypcore.ExecutionInput{}, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --timeout-ms must be greater than zero")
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

// writeCoreOutput 写出一次动作结果：
//   - 文本模式：正文（含 [hyp] 信息条）原样输出；失败走 stderr，退出码按错误码分层。
//   - --json 模式：剥离正文末尾的 [hyp] 状态尾巴并移入 metadata.statusLine，保证 content
//     只含业务正文；metadata["data"] 自动提升为干净的顶层 data 字段；失败响应必带 code。
func writeCoreOutput(ioStreams IO, output hypcore.ExecutionOutput, jsonMode bool) int {
	if output.Metadata == nil {
		output.Metadata = map[string]any{}
	}
	failed := output.Status != hypcore.StatusSuccess
	if failed {
		code := metadataCode(output.Metadata)
		if code == "" {
			code = classifyFailureCode(firstNonEmptyLine(output.Error, output.Content))
			output.Metadata["code"] = code
		}
		// 信息条同样必带 code=...：已有则保持原样，缺失则补齐，绝不出现无码的失败信息条。
		output.Content = hypcore.AppendFactToEnvelope(output.Content, "code", code)
		if strings.TrimSpace(output.Error) == "" {
			metadataError, _ := output.Metadata["error"].(string)
			output.Error = firstNonEmptyLine(metadataError, output.Content)
		}
	}

	if jsonMode {
		normalizeJSONEnvelope(&output, failed)
		enc := json.NewEncoder(ioStreams.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(output)
		if failed {
			return ExitCodeForError(metadataCode(output.Metadata))
		}
		return ExitOK
	}

	target := ioStreams.Stdout
	exitCode := ExitOK
	if failed {
		target = ioStreams.Stderr
		exitCode = ExitCodeForError(metadataCode(output.Metadata))
	}
	content := strings.TrimRight(output.Content, "\n")
	if content != "" {
		writeLine(target, content)
	}
	return exitCode
}

// normalizeJSONEnvelope 把正文状态尾巴与 metadata.data 收敛到 JSON 输出的固定结构。
func normalizeJSONEnvelope(output *hypcore.ExecutionOutput, failed bool) {
	body, statusLine := hypcore.SplitEnvelope(output.Content)
	output.Content = body
	if statusLine != "" {
		output.Metadata["statusLine"] = statusLine
	}
	if data, ok := output.Metadata["data"]; ok {
		if output.Data == nil {
			output.Data = data
		}
		delete(output.Metadata, "data")
	}
	// 顶层 error 已承载完整错误文案：metadata 只保留 code / statusLine 等机器字段，
	// 不再重复一份等长的 error 字符串。
	if failed && strings.TrimSpace(output.Error) != "" {
		delete(output.Metadata, "error")
	}
	if len(output.Metadata) == 0 {
		output.Metadata = nil
	}
}

// metadataCode 读取元数据中的机器可读错误码。
func metadataCode(metadata map[string]any) string {
	if metadata == nil {
		return ""
	}
	code, _ := metadata["code"].(string)
	return strings.TrimSpace(code)
}

// writeCLIError 写出 CLI 层错误：所有失败响应都带非空 code，退出码按错误码分层。
func writeCLIError(ioStreams IO, action string, repo string, jsonMode bool, err error) int {
	msg := err.Error()
	code := classifyErrorCode(err)
	meta := map[string]any{"error": msg, "code": code}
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
	content := hypcore.AppendFactToEnvelope(msg+"\n"+strings.Join(parts, " "), "code", code)
	output := hypcore.ExecutionOutput{
		Status:   hypcore.StatusFailed,
		Content:  content,
		Error:    msg,
		Metadata: meta,
	}
	return writeCoreOutput(ioStreams, output, jsonMode)
}

// classifyErrorCode 给出错误的机器可读码：优先取错误自带的码，缺失时按文案特征兜底归类。
// CLI 层自行构造的参数 / 用法错误（fmt.Errorf 无码）一律归入 INVALID_ARGUMENT，
// 确保「本地校验失败」永远不会以 EXECUTION_FAILED 的通用退出码漏出。
func classifyErrorCode(err error) string {
	if code := hypcore.ErrorCode(err); code != "" {
		return code
	}
	if err == nil {
		return hypcore.CodeExecutionFailed
	}
	switch code := classifyFailureCode(err.Error()); code {
	case hypcore.CodeExecutionFailed:
		return hypcore.CodeInvalidArgument
	default:
		return code
	}
}

// classifyFailureCode 按错误消息特征把无码失败归类到标准错误码，保证失败响应永不带空 code。
func classifyFailureCode(message string) string {
	lower := strings.ToLower(message)
	switch {
	// 后端可读文案兜底：后端未携带结构化错误码时，按稳定中文话术识别校验类失败。
	case containsAny(message, "旧文本在面内容中不唯一", "不唯一（出现"):
		return hypcore.CodePatchNotUnique
	case containsAny(message, "未找到要替换的旧文本", "找不到要替换的旧文本"):
		return hypcore.CodePatchNotFound
	case containsAny(message, "未知笔记面类型", "未知面类型", "不支持的面类型"):
		return hypcore.CodeUnknownFaceKind
	case strings.Contains(lower, "invalid json"):
		return hypcore.CodeInvalidJSON
	case strings.Contains(lower, "unknown flag"):
		return hypcore.CodeUnknownFlag
	case strings.Contains(lower, "unsupported action"):
		return hypcore.CodeInvalidArgument
	case strings.Contains(lower, "unknown command"), strings.Contains(lower, "subcommand"):
		return hypcore.CodeUnknownCommand
	case strings.Contains(message, "配置文件尚未初始化"):
		return hypcore.CodeConfigNotFound
	case containsAny(message, "未找到配置文件", "仓库配置无效", "配置文件格式无效", "缺少访问地址",
		"缺少访问钥匙", "至少注册一条仓库条目", "访问地址（endpoint）"):
		return hypcore.CodeConfigInvalid
	case strings.Contains(message, "未找到仓库"):
		return hypcore.CodeRepoNotRegistered
	case strings.Contains(message, "不存在"):
		return notFoundCodeByObject(message)
	case containsAny(lower, "unknown argument", "is required", "must be", "unexpected positional argument",
		"cannot specify both", "cannot mix", "requires section", "has unknown field"):
		return hypcore.CodeInvalidArgument
	default:
		return hypcore.CodeExecutionFailed
	}
}

// notFoundCodeByObject 按错误文案中的对象名归类资源不存在错误码。
func notFoundCodeByObject(message string) string {
	switch {
	case strings.Contains(message, "版本"):
		return hypcore.CodeVersionNotFound
	case strings.Contains(message, "附件"):
		return hypcore.CodeAssetNotFound
	case strings.Contains(message, "收藏夹"):
		return hypcore.CodeFolderNotFound
	case strings.Contains(message, "面"):
		return hypcore.CodeFaceNotFound
	case strings.Contains(message, "笔记"):
		return hypcore.CodeNoteNotFound
	case strings.Contains(message, "文件"):
		return hypcore.CodeFileNotFound
	default:
		return hypcore.CodeExecutionFailed
	}
}

// containsAny 判断文本是否包含任一子串。
func containsAny(text string, fragments ...string) bool {
	for _, fragment := range fragments {
		if strings.Contains(text, fragment) {
			return true
		}
	}
	return false
}

// firstNonEmptyLine 返回文本中第一个非空行；全空时返回空串。
func firstNonEmptyLine(values ...string) string {
	for _, value := range values {
		for _, line := range strings.Split(value, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// runHelp 是 `hyp help` 的统一路由：支持 `hyp help <命令组>` 与
// `hyp help <命令组> <子命令>`；二级帮助直接转发为 `<命令组> <子命令> --help`，
// 与 `hyp note read --help` 走完全相同的渲染路径，杜绝两套帮助文案漂移。
func runHelp(ctx context.Context, args []string, ioStreams IO) int {
	if len(args) == 0 {
		printRootHelp(ioStreams.Stdout)
		return ExitOK
	}
	if len(args) >= 2 {
		return Run(ctx, []string{args[0], args[1], "--help"}, ioStreams)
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
	case "ref", "refs":
		printRefHelp(ioStreams.Stdout)
	case "guide", "guides":
		printGuideHelp(ioStreams.Stdout)
	case "exec":
		printExecHelp(ioStreams.Stdout)
	default:
		return writeCLIError(ioStreams, "", "", false, hypcore.Errorf(hypcore.CodeUnknownCommand, "unknown help topic %q (run 'hyp help' for usage)", args[0]))
	}
	return ExitOK
}

func printRootHelp(w io.Writer) {
	writeFormat(w, `hyp %s - HyperCortex 知识库统一读写 CLI

用法:
  hyp [全局选项] <命令组> <子命令> [参数...]

命令组:
  config    管理便携配置（访问地址、输出上限、数据目录路径）
  repo      管理本地仓库密钥清单（list / add / remove）
  note      笔记读写（search / read / relations / create / write / append / patch-face / update-meta）
  face      面管理（kinds / list / order / settings / delete）
  version   CLI 版本与笔记版本快照（无参数查 CLI 版本；list / read / publish / diff 管笔记版本）
  asset     附件管理（search / list / upload / update-meta）
  fav       收藏夹管理（list / create-folder / update-folder / add / remove / move）
  trash     回收站只读查看（list）
  ref       外部文档引用检查与锚定（check / pin）
  guide     从 HyperCortex 应用实时获取平台指南（无参数列目录 / <主题名> 读全文）
  exec      按原始动作名直接以 JSON 入参调用任意 %d 项能力（--list-actions 查看动作清单）

全局选项:
  --data-dir <DIR>          覆盖便携数据目录（默认 <exe所在目录>/hyp-data，也可用 HYP_DATA_DIR）
  -r, --repo <ID>           指定目标仓库 id（所有远端读写命令必填）
  --max-output-chars <N>    下调本次正文输出字符数上限
  --timeout-ms <N>          单次 HTTP 请求超时（毫秒）
  --description <TEXT>      调用原因备注（仅记录于元数据）
  --json                    以结构化 JSON 输出结果（失败必带 metadata.code；statusLine 收纳 [hyp] 信息条）
  -v, --version             输出版本号
  -h, --help                显示帮助信息

退出码:
  0  成功
  1  其他通用错误（EXECUTION_FAILED / INTERNAL_ERROR）
  2  参数 / 用法 / 校验错误（INVALID_ARGUMENT / UNKNOWN_FLAG / INVALID_JSON ...）
  3  配置 / 仓库错误（CONFIG_INVALID / REPO_REQUIRED / REPO_NOT_REGISTERED ...）
  4  网络 / 超时错误（TIMEOUT / CONNECTION_FAILED / DNS_FAILED ...）
  5  资源不存在（NOTE_NOT_FOUND / FACE_NOT_FOUND / VERSION_NOT_FOUND ...）
  6  并发 / 状态冲突（VERSION_CONFLICT / DUPLICATE_FAVORITE ...）

查看帮助:
  hyp help <命令组>                或  hyp <命令组> --help
  hyp help <命令组> <子命令>       例如  hyp help note read
  hyp exec <action> --help         查看单个动作的参数说明与 JSON 调用示例
  hyp exec --list-actions          查看全部动作的结构化参数清单
`, hypcli.Version(), len(hypcore.AllActions()))
}
