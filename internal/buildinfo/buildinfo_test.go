package buildinfo

import (
	"regexp"
	"testing"
	"testing/fstest"
)

func TestNormalizeVersion(t *testing.T) {
	cases := map[string]string{
		"":                  "dev",
		"  ":                "dev",
		"v1.2.3":            "v1.2.3",
		"V1.2.3":            "v1.2.3",
		"1.2.3":             "v1.2.3",
		"1.2":               "v1.2",
		"2026.01.02":        "v2026.01.02",
		"1.2.3-beta.1":      "v1.2.3-beta.1",
		"v1.2.3-1-gabcdef0": "v1.2.3-1-gabcdef0",
		"dev":               "dev",
		"ci":                "ci",
		"local":             "local",
		"f6e5722":           "f6e5722",
	}
	for input, want := range cases {
		if got := NormalizeVersion(input); got != want {
			t.Fatalf("NormalizeVersion(%q)=%q want=%q", input, got, want)
		}
	}
}

func TestResolveBuildIdentity(t *testing.T) {
	baseFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>v1</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('v1')")},
	}
	first := ResolveWithFS("1.2.3", "commit-aaaaaaa", "2027-01-02T00:00:00Z", baseFS)
	if first.Version != "v1.2.3" {
		t.Fatalf("version=%q", first.Version)
	}
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(first.BuildID) {
		t.Fatalf("buildId=%q 不是 16 位十六进制", first.BuildID)
	}
	if first.Commit != "commit-aaaaaaa" || first.BuildTime != "2027-01-02T00:00:00Z" || first.AssetHash == "" {
		t.Fatalf("构建元数据异常: %+v", first)
	}
	// 同一输入应保持稳定，保证未部署时不会误报更新。
	again := ResolveWithFS("v1.2.3", "commit-aaaaaaa", "2027-01-02T00:00:00Z", baseFS)
	if again.BuildID != first.BuildID {
		t.Fatalf("相同构建信息应生成相同 buildId: %q != %q", first.BuildID, again.BuildID)
	}
	// 同一 tag 重新提交/重新构建或前端资产变化都必须改变构建标识。
	otherCommit := ResolveWithFS("v1.2.3", "commit-bbbbbbb", "2027-01-02T00:00:00Z", baseFS)
	if otherCommit.BuildID == first.BuildID {
		t.Fatal("提交变化后 buildId 未变化")
	}
	otherTime := ResolveWithFS("v1.2.3", "commit-aaaaaaa", "2027-01-02T00:01:00Z", baseFS)
	if otherTime.BuildID == first.BuildID {
		t.Fatal("构建时间变化后 buildId 未变化")
	}
	changedFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>v2</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('v2')")},
	}
	otherAssets := ResolveWithFS("v1.2.3", "commit-aaaaaaa", "2027-01-02T00:00:00Z", changedFS)
	if otherAssets.BuildID == first.BuildID {
		t.Fatal("前端资产变化后 buildId 未变化")
	}
	if FallbackBuildID("test") == "" || FallbackBuildID("test") != FallbackBuildID("test") {
		t.Fatal("FallbackBuildID 应返回稳定非空值")
	}
}
