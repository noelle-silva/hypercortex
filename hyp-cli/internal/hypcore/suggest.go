package hypcore

import "strings"

// SuggestName 返回与输入编辑距离最近的候选名（距离阈值 3）：
// 供未知子命令、未知 JSON 参数键与未知标志统一复用同一套提示规则。
// 输入为空白、候选为空或距离过大时返回空串，绝不硬凑候选。
func SuggestName(input string, candidates []string) string {
	normalized := strings.ToLower(strings.TrimSpace(input))
	if normalized == "" {
		return ""
	}
	best := ""
	bestDistance := 4
	for _, candidate := range candidates {
		distance := LevenshteinDistance(normalized, strings.ToLower(candidate))
		if distance < bestDistance {
			best = candidate
			bestDistance = distance
		}
	}
	return best
}

// LevenshteinDistance 计算两个字符串的编辑距离（插入 / 删除 / 替换，按字符计）。
func LevenshteinDistance(a string, b string) int {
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
