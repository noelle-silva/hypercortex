package hypcore

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// stringArg 读取字符串参数并修剪两端空白；required 为真时空值快速失败。
func stringArg(input ExecutionInput, key string, required bool) (string, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		if required {
			return "", fmt.Errorf("argument %q is required", key)
		}
		return "", nil
	}
	text, err := stringValue(value, key)
	if err != nil {
		return "", err
	}
	if required && text == "" {
		return "", fmt.Errorf("argument %q is required", key)
	}
	return text, nil
}

// rawStringArg 读取字符串参数且保持原文（不修剪空白）：替换类文本必须逐字一致。
func rawStringArg(input ExecutionInput, key string, required bool) (string, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		if required {
			return "", fmt.Errorf("argument %q is required", key)
		}
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("argument %q must be a string", key)
	}
	if required && text == "" {
		return "", fmt.Errorf("argument %q is required", key)
	}
	return text, nil
}

// boolArg 读取布尔参数；缺省为 false。
func boolArg(input ExecutionInput, key string) (bool, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return false, nil
	}
	typed, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("argument %q must be a boolean", key)
	}
	return typed, nil
}

// intArg 读取整数参数；缺省为 0。
func intArg(input ExecutionInput, key string) (int, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return 0, nil
	}
	return intValue(value, key)
}

// numberArg 读取数值参数（毫秒时间戳等）；缺省为 0。
func numberArg(input ExecutionInput, key string) (float64, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return 0, nil
	}
	return floatValue(value, key)
}

// expectedVersionArg 读取写动作的乐观锁版本：显式传入时必须是正整数，否则快速失败，
// 绝不静默跳过防覆盖保险丝。
func expectedVersionArg(input ExecutionInput) (float64, error) {
	value, provided := argumentValue(input, "expectedVersion")
	if !provided {
		return 0, nil
	}
	version, err := floatValue(value, "expectedVersion")
	if err != nil {
		return 0, err
	}
	if version <= 0 || version != math.Trunc(version) {
		return 0, coded(codeInvalidArgument, "argument \"expectedVersion\" must be a positive integer")
	}
	return version, nil
}

// stringListArg 读取字符串数组参数；接受字符串数组或逗号分隔字符串；缺省为空。
func stringListArg(input ExecutionInput, key string) ([]string, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return nil, nil
	}
	return stringListValue(value, key)
}

// objectListArg 读取对象数组参数（每个条目为对象）；缺省为空。
func objectListArg(input ExecutionInput, key string) ([]map[string]any, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return nil, nil
	}
	switch list := value.(type) {
	case []map[string]any:
		return list, nil
	case []any:
		out := make([]map[string]any, 0, len(list))
		for index, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("argument %q item %d must be an object", key, index+1)
			}
			out = append(out, record)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("argument %q must be an object array", key)
	}
}

// mapArg 读取对象参数；缺省为空对象。
func mapArg(input ExecutionInput, key string) (map[string]any, error) {
	value, ok := argumentValue(input, key)
	if !ok {
		return nil, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("argument %q must be an object", key)
	}
	return record, nil
}

func argumentValue(input ExecutionInput, key string) (any, bool) {
	value, ok := input.Arguments[key]
	return value, ok && value != nil
}

func stringValue(value any, key string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("argument %q must be a string", key)
	}
	return strings.TrimSpace(text), nil
}

func intValue(value any, key string) (int, error) {
	switch typed := value.(type) {
	case int:
		return typed, nil
	case int64:
		return int(typed), nil
	case float64:
		if math.Trunc(typed) != typed {
			return 0, fmt.Errorf("argument %q must be an integer", key)
		}
		return int(typed), nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, fmt.Errorf("argument %q must be an integer", key)
		}
		parsed, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, fmt.Errorf("argument %q must be an integer", key)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("argument %q must be an integer", key)
	}
}

func floatValue(value any, key string) (float64, error) {
	switch typed := value.(type) {
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case float64:
		return typed, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, fmt.Errorf("argument %q must be a number", key)
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, fmt.Errorf("argument %q must be a number", key)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("argument %q must be a number", key)
	}
}

func stringListValue(value any, key string) ([]string, error) {
	switch typed := value.(type) {
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("argument %q must contain only strings", key)
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items, nil
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, nil
		}
		parts := strings.Split(trimmed, ",")
		items := make([]string, 0, len(parts))
		for _, part := range parts {
			if item := strings.TrimSpace(part); item != "" {
				items = append(items, item)
			}
		}
		return items, nil
	default:
		return nil, fmt.Errorf("argument %q must be a string array or comma-separated string", key)
	}
}

// ParseSettingsKV 把 key=value 文本列表解析为设置对象：值 null 表示删除该设置项，
// true / false 自动转为布尔，整数与小数自动转为数字，其余按原样字符串提交。
// 每个条目支持逗号分隔的多组键值；空条目跳过，缺少等号的条目快速失败
// （值本身含逗号时请改用 --settings / --settings-file 的 JSON 入口）。
func ParseSettingsKV(entries []string) (map[string]any, error) {
	out := map[string]any{}
	for _, entry := range entries {
		for _, part := range strings.Split(entry, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				return nil, coded(codeInvalidArgument, "argument \"settingsKv\" entry %q must be key=value", part)
			}
			key := strings.TrimSpace(part[:eq])
			if key == "" {
				return nil, coded(codeInvalidArgument, "argument \"settingsKv\" entry %q has an empty key", part)
			}
			out[key] = parseSettingsKVValue(strings.TrimSpace(part[eq+1:]))
		}
	}
	return out, nil
}

// parseSettingsKVValue 按 JSON 标量口径解析键值文本：null / 布尔 / 数字自动转换，其余保持字符串。
func parseSettingsKVValue(raw string) any {
	switch raw {
	case "null":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if number, err := strconv.ParseFloat(raw, 64); err == nil {
		return number
	}
	return raw
}

// setString / setInt / setNumber / setStringList 按「有值才带」的原则装配请求参数，
// 缺省值语义全部交给 HyperCortex 接口自身处理，工具不私自兜底。
func setString(params map[string]any, key string, value string) {
	if strings.TrimSpace(value) != "" {
		params[key] = value
	}
}

func setInt(params map[string]any, key string, value int) {
	if value != 0 {
		params[key] = value
	}
}

func setNumber(params map[string]any, key string, value float64) {
	if value != 0 {
		params[key] = value
	}
}

func setStringList(params map[string]any, key string, value []string) {
	if len(value) > 0 {
		params[key] = value
	}
}
