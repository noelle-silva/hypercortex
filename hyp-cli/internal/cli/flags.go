package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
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
		return 0, fmt.Errorf("flag --%s must be an integer: %q", name, raw)
	}
	return val, nil
}

func (p *parsedFlags) floatVal(name string) (float64, error) {
	raw := strings.TrimSpace(p.str(name))
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("flag --%s must be a number: %q", name, raw)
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
// 未声明的标志直接报错，不静默忽略。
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
				return nil, fmt.Errorf("unknown flag: --%s", name)
			}
			if spec.kind == flagBool {
				val := true
				if hasInline {
					parsed, err := strconv.ParseBool(strings.TrimSpace(inlineValue))
					if err != nil {
						return nil, fmt.Errorf("flag --%s must be a boolean: %q", name, inlineValue)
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
					return nil, fmt.Errorf("flag --%s requires a value", name)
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
				return nil, fmt.Errorf("unknown flag: -%s", short)
			}
			if spec.kind == flagBool {
				out.bools[spec.name] = true
				out.provided[spec.name] = true
				continue
			}
			if i+1 >= len(args) {
				return nil, fmt.Errorf("flag -%s requires a value", short)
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

// decodeJSONObject 将 JSON 文本解析为 map[string]any。
func decodeJSONObject(raw string, label string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("invalid JSON object for %s: %w", label, err)
	}
	if out == nil {
		return nil, fmt.Errorf("%s must be a JSON object", label)
	}
	return out, nil
}

// decodeJSONArray 将 JSON 文本解析为 []any。
func decodeJSONArray(raw string, label string) ([]any, error) {
	var out []any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("invalid JSON array for %s: %w", label, err)
	}
	if out == nil {
		return nil, fmt.Errorf("%s must be a JSON array", label)
	}
	return out, nil
}
