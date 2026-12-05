// Package defaults 内嵌空配置卷首次启动时复制的配置模板。
// 该模板会在首次启动时写入 config/ 卷。
package defaults

import _ "embed"

//go:embed config.json
var configJSON []byte

// ConfigJSON 返回模板字节的副本。
func ConfigJSON() []byte {
	out := make([]byte, len(configJSON))
	copy(out, configJSON)
	return out
}
