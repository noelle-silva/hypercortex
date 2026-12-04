package hypcli

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed version.json
var versionJSON []byte

// Version 返回由 version.json 嵌入的唯一真源版本号。
func Version() string {
	var meta struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(versionJSON, &meta); err == nil && strings.TrimSpace(meta.Version) != "" {
		return strings.TrimSpace(meta.Version)
	}
	return "0.0.0"
}
