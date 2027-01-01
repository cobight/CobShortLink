// Package buildinfo 汇总服务端构建版本、提交、构建时间与内嵌前端资产摘要，
// 供版本接口、SPA 入口注入和前端自动更新检测使用。
package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"runtime/debug"
	"strings"

	webassets "github.com/cobight/CobShortLink/web"
)

// Info 是服务端当前构建的只读标识。
type Info struct {
	// Version 是规范化后的展示版本，例如 v1.2.3、dev、ci 或短提交 SHA。
	Version string `json:"version"`
	// BuildID 是综合版本、提交、构建时间与内嵌前端资产摘要生成的短构建标识。
	BuildID string `json:"buildId"`
	// Commit 是完整提交 SHA，未注入时尝试读取 Go VCS 构建信息。
	Commit string `json:"-"`
	// BuildTime 是 RFC3339 构建时间，未注入时尝试读取 Go VCS 构建信息。
	BuildTime string `json:"-"`
	// AssetHash 是内嵌 web/dist 的内容摘要。
	AssetHash string `json:"-"`
}

var semverRe = regexp.MustCompile(`^[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// NormalizeVersion 规范化展示版本：空值回落为 dev，缺少 v 前缀的语义化版本自动补 v。
func NormalizeVersion(raw string) string {
	version := strings.TrimSpace(raw)
	if version == "" {
		return "dev"
	}
	if strings.HasPrefix(version, "V") {
		return "v" + version[1:]
	}
	if strings.HasPrefix(version, "v") {
		return version
	}
	if semverRe.MatchString(version) {
		return "v" + version
	}
	return version
}

// ComputeBuildID 根据版本、提交、构建时间和前端资产摘要计算 16 位构建标识。
func ComputeBuildID(version, commit, buildTime, assetHash string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\n%s\n%s\n%s", NormalizeVersion(version), strings.TrimSpace(commit), strings.TrimSpace(buildTime), strings.TrimSpace(assetHash))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// FallbackBuildID 在未提供完整构建信息时，仅根据展示版本生成稳定构建标识。
func FallbackBuildID(version string) string {
	return ComputeBuildID(version, "", "", "")
}

// Resolve 使用内嵌的 web/dist 计算当前构建信息。
func Resolve(version, commit, buildTime string) Info {
	return ResolveWithFS(version, commit, buildTime, webassets.FS())
}

// ResolveWithFS 使用指定文件系统计算构建信息，便于测试不同资产摘要。
func ResolveWithFS(version, commit, buildTime string, fsys fs.FS) Info {
	normalized := NormalizeVersion(version)
	resolvedCommit := strings.TrimSpace(commit)
	resolvedTime := strings.TrimSpace(buildTime)
	if resolvedCommit == "" || resolvedTime == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range bi.Settings {
				switch setting.Key {
				case "vcs.revision":
					if resolvedCommit == "" {
						resolvedCommit = strings.TrimSpace(setting.Value)
					}
				case "vcs.time":
					if resolvedTime == "" {
						resolvedTime = strings.TrimSpace(setting.Value)
					}
				}
			}
		}
	}
	assetHash := hashAssets(fsys)
	return Info{
		Version:   normalized,
		BuildID:   ComputeBuildID(normalized, resolvedCommit, resolvedTime, assetHash),
		Commit:    resolvedCommit,
		BuildTime: resolvedTime,
		AssetHash: assetHash,
	}
}

// hashAssets 对前端目录按路径、大小与内容计算稳定摘要。
func hashAssets(fsys fs.FS) string {
	if fsys == nil {
		return ""
	}
	h := sha256.New()
	walkErr := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(h, "%s\x00%d\x00", path, info.Size()); err != nil {
			return err
		}
		f, err := fsys.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
