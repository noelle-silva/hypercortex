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
			body := arg[2:]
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
				return nil, unknownFlagError("--"+name, known)
			}
			if spec.kind == flagBool {
				val := true
				if hasInline {
					parsed, err := strconv.ParseBool(strings.TrimSpace(inlineValue))
					if err != nil {
						return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --%s must be a boolean: %q", name, inlineValue)
					}
					val = parsed
				}
				out.bools[spec.name] = val
				out.provided[spec.name] = true
				continue
			}
			var val string
			if hasInline {
				val = inlineValue
			} else {
				if i+1 >= len(args) {
					return nil, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag --%s requires a value", name)
				}
				i++
				val = args[i]
			}
			out.values[spec.name] = append(out.values[spec.name], val)
			out.provided[spec.name] = true
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) == 2 && arg != "-" {
			short := arg[1:]
			spec, ok := byShort[short]
			if !ok {
				return nil, hypcore.Errorf(hypcore.CodeUnknownFlag, "unknown flag: -%s", short)
			}
			if spec.kind == flagBool {
				out.bools[spec.name] = true
				out.provided[spec.name] = true
				continue
			}
			if i+1 >= len(args) {
				return nil, hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "flag -%s requires a value", short)
			}
			i++
			out.values[spec.name] = append(out.values[spec.name], args[i])
			out.provided[spec.name] = true
			continue
		}
		out.position = append(out.position, arg)
	}
	return out, nil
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
	best := ""
	bestDistance := 4
	for _, candidate := range candidates {
		for _, alias := range flagAliases(candidate) {
			if input == alias {
				return candidate
			}
		}
		distance := levenshteinDistance(input, candidate)
		if distance < bestDistance {
			best = candidate
			bestDistance = distance
		}
	}
	return best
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

// levenshteinDistance 计算两个字符串的编辑距离（插入 / 删除 / 替换，按字符计）。
func levenshteinDistance(a string, b string) int {
	left := []rune(a)
	right := []rune(b)
	if len(left) == 0 {
		return len(right)
	}
	if len(right) == 0 {
		return len(left)
	}
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for j := 0; j <= len(right); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(left); i++ {
		current[0] = i
		for j := 1; j <= len(right); j++ {
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			current[j] = min(current[j-1]+1, previous[j]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

// splitRepeatableList 把可重复标志（且每个值支持逗号分隔）展开为字符串切片。
func splitRepeatableList(rawValues []string) []string {
	out := make([]string, 0, len(rawValues))
	for _, raw := range rawValues {
		for _, part := range strings.Split(raw, ",") {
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
