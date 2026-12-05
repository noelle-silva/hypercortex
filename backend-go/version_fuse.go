package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 写入侧版本保险丝：所有可变入口共用同一语义。
// 期望版本以指针表达「是否显式提供」：nil 表示调用方未提供（保险丝关闭）；
// 显式提供的期望版本（包括 0 与负数）一律参与比对，绝不静默当作未提供放行。

// checkVersionConflict 校验期望版本与当前版本是否一致：
// 未提供期望版本时直接通过；显式提供且不一致时拒绝写入并回报期望版本与当前版本。
// 当前版本恒为正数，因此显式传入 0 或负数必然不一致，同样被拒绝。
func checkVersionConflict(subject string, expected *float64, current float64) error {
	if expected == nil {
		return nil
	}
	if *expected != current {
		return coded(codeVersionConflict, "%s版本不匹配：期望版本 %.0f，当前版本 %.0f；%s已被其他修改更新，请重新读取后再写入", subject, *expected, current, subject)
	}
	return nil
}

// optionalVersionField 解析可选的期望版本参数：
// 键缺失或值为 null 时返回 nil（未提供）；显式提供时必须是数值，否则快速失败。
func optionalVersionField(raw json.RawMessage, key string) (*float64, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	payload := map[string]any{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	value, ok := payload[key]
	if !ok || value == nil {
		return nil, nil
	}
	number, ok := value.(float64)
	if !ok {
		return nil, fmt.Errorf("参数 %s 必须是数值", key)
	}
	return &number, nil
}
