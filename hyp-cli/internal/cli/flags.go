package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"hyp-cli/internal/hypcore"
)

// flagKind 定义一个命令行标志的类型。
type flagKind int

const (
	flagString flagKind = iota
	flagBool
	flagRepeatable
)

type flagSpec struct {
	name  string
	short string
	kind  flagKind
}

type parsedFlags struct {
	values   map[string][]string
	bools    map[string]bool
	provided map[string]bool
	position []string
	// singleFaceKindInferrer 是可选的单面类型兜底推断器：仅在显式 --face-kind 与会
	// --face-kinds 都无法确定类型时调用（如 note write 依据已有笔记的面清单推断）。
	singleFaceKindInferrer func(faceID string) (string, error)
}

func newParsedFlags() *parsedFlags {
	return &parsedFlags{
		values:   map[string][]string{},
		bools:    map[string]bool{},
		provided: map[string]bool{},
	}
}

func (p *parsedFlags) has(name string) bool {
	return p.provided[name]
}

func (p *parsedFlags) str(name string) string {
	list := p.values[name]
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}

func (p *parsedFlags) list(name string) []string {
	return p.values[name]
}

func (p *parsedFlags) flagBool(name string) bool {
	return p.bools[name]
}

func (p *parsedFlags) intVal(name string) (int, error) {
	raw := strings.TrimSpace(p.str(name))
	val, err := strconv.Atoi(raw)
	if err != nil {
		return 0, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --%s must be an integer: %q", name, raw)
	}
	return val, nil
}

func (p *parsedFlags) floatVal(name string) (float64, error) {
	raw := strings.TrimSpace(p.str(name))
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --%s must be a number: %q", name, raw)
	}
	return val, nil
}

// globalFlagSpecs 是全局通用标志：可出现在命令行的任意位置。
var globalFlagSpecs = []flagSpec{
	{name: "data-dir", kind: flagString},
	{name: "repo", short: "r", kind: flagString},
	{name: "max-output-chars", kind: flagString},
	{name: "timeout-ms", kind: flagString},
	{name: "description", kind: flagString},
	{name: "json", kind: flagBool},
	{name: "help", short: "h", kind: flagBool},
}

// parseFlags 解析命令行参数，支持标志与位置参数混排、--flag=value、可重复标志及 -- 结束符。
// 未声明的标志直接报错（附编辑距离最近的候选），不静默忽略；解析错误均带机器可读码。
func parseFlags(args []string, specs []flagSpec) (*parsedFlags, error) {
	byName := map[string]flagSpec{}
	byShort := map[string]flagSpec{}
	for _, spec := range globalFlagSpecs {
		byName[spec.name] = spec
		if spec.short != "" {
			byShort[spec.short] = spec
		}
	}
	for _, spec := range specs {
		byName[spec.name] = spec
		if spec.short != "" {
			byShort[spec.short] = spec
		}
	}
	known := make([]string, 0, len(byName))
	for name := range byName {
		known = append(known, name)
	}

	out := newParsedFlags()
	literalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if literalOnly {
			out.position = append(out.position, arg)
			continue
		}
		if arg == "--" {
			literalOnly = true
			continue
		}
		if strings.HasPrefix(arg, "--") && len(arg) > 2 {
			next, err := out.parseLongFlag(args, i, byName, known)
			if err != nil {
				return nil, err
			}
			i = next
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) == 2 && arg != "-" {
			next, err := out.parseShortFlag(args, i, byShort)
			if err != nil {
				return nil, err
			}
			i = next
			continue
		}
		out.position = append(out.position, arg)
	}
	return out, nil
}

// parseLongFlag 解析单个 --name / --name=value 标志；返回该标志消耗的最后一个参数下标。
func (out *parsedFlags) parseLongFlag(args []string, index int, byName map[string]flagSpec, known []string) (int, error) {
	body := args[index][2:]
	name := body
	inlineValue := ""
	hasInline := false
	if eq := strings.IndexByte(body, '='); eq >= 0 {
		name = body[:eq]
		inlineValue = body[eq+1:]
		hasInline = true
	}
	spec, ok := byName[name]
	if !ok {
		// 只在本命令真正接受的标志里找候选，绝不推荐当前位置不可用的标志。
		return index, unknownFlagError("--"+name, known)
	}
	if spec.kind == flagBool {
		val := true
		if hasInline {
			parsed, err := strconv.ParseBool(strings.TrimSpace(inlineValue))
			if err != nil {
				return index, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --%s must be a boolean: %q", name, inlineValue)
			}
			val = parsed
		}
		out.bools[spec.name] = val
		out.provided[spec.name] = true
		return index, nil
	}
	val := inlineValue
	if !hasInline {
		if index+1 >= len(args) {
			return index, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag --%s requires a value", name)
		}
		index++
		val = args[index]
	}
	out.values[spec.name] = append(out.values[spec.name], val)
	out.provided[spec.name] = true
	return index, nil
}

// parseShortFlag 解析单个 -x 标志；返回该标志消耗的最后一个参数下标。
func (out *parsedFlags) parseShortFlag(args []string, index int, byShort map[string]flagSpec) (int, error) {
	short := args[index][1:]
	spec, ok := byShort[short]
	if !ok {
		return index, hypcore.Errorf(hypcore.CodeUnknownFlag, "unknown flag: -%s", short)
	}
	if spec.kind == flagBool {
		out.bools[spec.name] = true
		out.provided[spec.name] = true
		return index, nil
	}
	if index+1 >= len(args) {
		return index, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag -%s requires a value", short)
	}
	index++
	out.values[spec.name] = append(out.values[spec.name], args[index])
	out.provided[spec.name] = true
	return index, nil
}

// unknownFlagError 构造未知标志错误：在候选名中找编辑距离最近者（阈值 3）或首字母缩写别名，
// 附 did you mean 提示。
func unknownFlagError(flag string, candidates []string) error {
	message := "unknown flag: " + flag
	if suggestion := suggestFlagName(strings.TrimLeft(flag, "-"), candidates); suggestion != "" {
		prefix := "--"
		if !strings.HasPrefix(flag, "--") {
			prefix = "-"
		}
		message += "; did you mean: " + prefix + suggestion + "?"
	}
	return hypcore.Errorf(hypcore.CodeUnknownFlag, "%s", message)
}

// suggestFlagName 返回匹配度最高的候选名：精确命中首字母缩写别名优先，
// 其次是编辑距离不超过 3 的候选；都不匹配时返回空串。
func suggestFlagName(input string, candidates []string) string {
	for _, candidate := range candidates {
		for _, alias := range flagAliases(candidate) {
			if input == alias {
				return candidate
			}
		}
	}
	return hypcore.SuggestName(input, candidates)
}

// flagAliases 生成候选标志的常用缩写：去掉全部连字符的完整形态，
// 以及「首段首字母 + 其余段」的缩写形态（如 version-id → vid）。
func flagAliases(name string) []string {
	parts := strings.Split(name, "-")
	if len(parts) < 2 {
		return nil
	}
	aliases := []string{strings.Join(parts, "")}
	if first := []rune(parts[0]); len(first) > 0 {
		aliases = append(aliases, string(first[0])+strings.Join(parts[1:], ""))
	}
	return aliases
}

// isListValueSeparator 判定列表标志值的分隔符：半角逗号，以及中文输入法直接输入的
// 全角顿号 、 (U+3001) 与全角逗号 ， (U+FF0C)，让 --face-order 'html、text' 这类
// 中文输入与 ASCII 写法行为完全一致。
func isListValueSeparator(r rune) bool {
	return r == ',' || r == '、' || r == '，'
}

// splitRepeatableList 把可重复标志（且每个值支持半角 / 全角分隔符）展开为字符串切片。
func splitRepeatableList(rawValues []string) []string {
	out := make([]string, 0, len(rawValues))
	for _, raw := range rawValues {
		for _, part := range strings.FieldsFunc(raw, isListValueSeparator) {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

// readTextFromFileOrStdin 读取文件内容（路径为 "-" 时从 stdin 读取），保留原文空白。
func readTextFromFileOrStdin(path string, stdin io.Reader) (string, error) {
	if path == "-" {
		if stdin == nil {
			return "", fmt.Errorf("stdin is not available")
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read file %q: %w", path, err)
	}
	return string(data), nil
}

// decodeJSONObject 将 JSON 文本解析为 map[string]any；解析失败时给出引号排查建议并标注 INVALID_JSON。
func decodeJSONObject(raw string, label string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, jsonSyntaxError(label, err)
	}
	if out == nil {
		return nil, hypcore.Errorf(hypcore.CodeInvalidJSON, "%s must be a JSON object", label)
	}
	return out, nil
}

// decodeJSONArray 将 JSON 文本解析为 []any；解析失败时给出引号排查建议并标注 INVALID_JSON。
func decodeJSONArray(raw string, label string) ([]any, error) {
	var out []any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, jsonSyntaxError(label, err)
	}
	if out == nil {
		return nil, hypcore.Errorf(hypcore.CodeInvalidJSON, "%s must be a JSON array", label)
	}
	return out, nil
}

// jsonSyntaxError 构造 JSON 语法错误：附上具体语法位置与引号排查建议
// （命令行最常见的失败是把 JSON 写进了单引号，PowerShell 会把双引号吞成空参数）。
func jsonSyntaxError(label string, err error) error {
	hint := "请检查 JSON 语法"
	if strings.Contains(err.Error(), "invalid character") {
		hint = "请改用双引号包裹键名与字符串，并在 PowerShell 中用单引号包裹整段 JSON（例如 --input '{\"key\":\"val\"}'）"
	}
	return hypcore.Errorf(hypcore.CodeInvalidJSON, "%s 不是合法 JSON：%v；%s", label, err, hint)
}
