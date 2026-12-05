package main

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"fast-window-hypercortex-backend/faceplugin"
)

// 面设置补丁的协议校验：补丁里的每个键都必须被面协议声明接受，
// 且值的类型、枚举取值与数值范围必须符合声明。
// 四类失败各自给出准确原因与机器可读错误码，绝不以「设置项不支持」一概而论，
// 也不把被协议静默丢弃的键当作写入成功。

// validateFaceSettingsPatch 按面协议的设置声明校验补丁：
// null 表示删除字段，只需键存在；其余值按声明逐项校验。键排序后处理，报错稳定可复现。
func validateFaceSettingsPatch(adapter faceplugin.Plugin, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	fields := make(map[string]faceplugin.SettingField, len(adapter.Settings))
	available := make([]string, 0, len(adapter.Settings))
	for _, field := range adapter.Settings {
		fields[field.Key] = field
		available = append(available, field.Key)
	}
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field, ok := fields[key]
		if !ok {
			availableText := "该面类型未声明任何设置项"
			if len(available) > 0 {
				availableText = "可用设置项：" + strings.Join(available, "、")
			}
			return coded(codeUnknownFaceSetting, "面设置项 %s 不被 %s 面支持（%s）", key, adapter.Kind, availableText)
		}
		value := patch[key]
		if value == nil {
			continue
		}
		if err := validateFaceSettingValue(field, value); err != nil {
			return err
		}
	}
	return nil
}

// validateFaceSettingValue 校验单个设置项的提交值：类型不符、枚举非法、数值越界分别报错。
func validateFaceSettingValue(field faceplugin.SettingField, raw any) error {
	switch field.Kind {
	case faceplugin.SettingKindEnum:
		text, ok := raw.(string)
		if !ok {
			return coded(codeInvalidFaceSetting, "面设置项 %s 需要字符串，收到 %s", field.Key, jsonValueTypeLabel(raw))
		}
		optionValues := make([]string, 0, len(field.Options))
		for _, option := range field.Options {
			if option.Value == text {
				return nil
			}
			optionValues = append(optionValues, option.Value)
		}
		return coded(codeInvalidFaceSetting, "面设置项 %s 取值 %s 不合法，可选值：%s", field.Key, formatSettingValue(raw), strings.Join(optionValues, "、"))
	case faceplugin.SettingKindNumber:
		number, ok := faceSettingNumber(raw)
		if !ok {
			return coded(codeInvalidFaceSetting, "面设置项 %s 需要数值，收到 %s", field.Key, jsonValueTypeLabel(raw))
		}
		if number < field.Min || number > field.Max {
			return coded(codeInvalidFaceSetting, "面设置项 %s 取值 %s 超出允许范围 %s~%s", field.Key, formatSettingValue(raw), formatSettingNumber(field.Min), formatSettingNumber(field.Max))
		}
		return nil
	default:
		return coded(codeInvalidFaceSetting, "面设置项 %s 的声明形态 %s 无法校验", field.Key, field.Kind)
	}
}

// faceSettingNumber 解析设置提交值的数值形态；字符串等非数值一律视为类型不符。
func faceSettingNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

// jsonValueTypeLabel 给出对外使用的 JSON 值类型名（中文），用于类型不符的错误说明。
func jsonValueTypeLabel(value any) string {
	switch value.(type) {
	case string:
		return "字符串"
	case float64, int, int64, json.Number:
		return "数值"
	case bool:
		return "布尔值"
	case map[string]any:
		return "对象"
	case []any:
		return "数组"
	case nil:
		return "空值"
	default:
		return "未知类型"
	}
}

// formatSettingValue 把提交值渲染为稳定的对外文本：字符串原样，数值去掉多余的尾零。
func formatSettingValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if number, ok := faceSettingNumber(value); ok {
		return formatSettingNumber(number)
	}
	return jsonValueTypeLabel(value)
}

// formatSettingNumber 以最短可读形式输出数值（0.25、2、0.95），避免 %v 的浮点尾数噪声。
func formatSettingNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
