// Package web 内嵌构建后的管理端 SPA。
// dist 目录由 `npm run build` 生成，并嵌入服务端二进制。
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS 返回以 dist 为根的内嵌 SPA 文件系统。
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return dist
	}
	return sub
}
