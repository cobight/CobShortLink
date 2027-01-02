package settings

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

func newSettingsServiceForTest(t *testing.T) (*Service, *model.User) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	role := &model.Role{Code: "admin", Name: "管理员"}
	if err := st.SeedRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	role, _ = st.GetRoleByCode(ctx, "admin")
	u := &model.User{Username: "admin", PasswordHash: "x", DisplayName: "管理员", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	return New(st), u
}

func strp(s string) *string { return &s }

func TestAppSettingsDefaultsAndMasking(t *testing.T) {
	svc, _ := newSettingsServiceForTest(t)
	cur, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	view := View(cur)
	if view.Amap.HasJSAPIKey || view.Amap.HasSecurityJSCode || view.Amap.Configured || view.S3.Configured {
		t.Fatalf("默认配置应为空: %+v", view)
	}
	if MaskSecret("") != "" || MaskSecret("short") != "****" || MaskSecret("12345678901") != "****" {
		t.Fatal("短密钥应完全隐藏")
	}
	masked := MaskSecret("abcd12345678wxyz")
	if masked != "abcd****wxyz" || strings.Contains(masked, "12345678") {
		t.Fatalf("长密钥掩码异常: %q", masked)
	}
	if MaskSecret("test-amap-key-1234567890") == "test-amap-key-1234567890" {
		t.Fatal("掩码不应等于明文")
	}
}

func TestAppSettingsUpdateSecretsEmptyKeepAndClear(t *testing.T) {
	ctx := context.Background()
	svc, actor := newSettingsServiceForTest(t)
	amapKey := "amap-key-1234567890abcdef"
	amapCode := "security-code-abcdef123456"
	access := "AKIAIOSFODNN7EXAMPLE"
	secret := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	updated, err := svc.Update(ctx, UpdateInput{
		AmapJSAPIKey: amapKey, AmapSecurityJSCode: amapCode,
		S3Endpoint:    strp("https://s3.ap-southeast-1.amazonaws.com"),
		S3Region:      strp("ap-southeast-1"),
		S3Bucket:      strp("cob-short-link-uploads"),
		S3AccessKeyID: access, S3SecretAccessKey: secret,
		S3PathPrefix: strp("uploads/forms"), S3PublicBaseURL: strp("https://cdn.example.com"),
	}, actor)
	if err != nil {
		t.Fatalf("保存全局配置失败: %v", err)
	}
	view := View(updated)
	if !view.Amap.Configured || !view.Amap.HasJSAPIKey || !view.Amap.HasSecurityJSCode ||
		!view.S3.Configured || !view.S3.HasAccessKeyID || !view.S3.HasSecretAccessKey {
		t.Fatalf("保存后视图状态异常: %+v", view)
	}
	if updated.AmapJSAPIKey != amapKey || updated.S3SecretAccessKey != secret || updated.UpdatedBy == nil || *updated.UpdatedBy != actor.ID {
		t.Fatalf("明文保存或更新人异常: %+v", updated)
	}
	if view.S3.Endpoint != "https://s3.ap-southeast-1.amazonaws.com" || view.S3.PathPrefix != "uploads/forms" {
		t.Fatalf("非敏感字段回显异常: %+v", view.S3)
	}
	// 视图 JSON 序列化后不得包含任何敏感明文。
	if b, _ := json.Marshal(view); strings.Contains(string(b), amapKey) || strings.Contains(string(b), amapCode) ||
		strings.Contains(string(b), access) || strings.Contains(string(b), secret) {
		t.Fatalf("掩码视图泄露明文: %s", b)
	}

	// 空 secret 不覆盖已保存明文；省略的非敏感字段保持原值。
	updated, err = svc.Update(ctx, UpdateInput{AmapJSAPIKey: "", AmapSecurityJSCode: "   ", S3AccessKeyID: "", S3SecretAccessKey: ""}, actor)
	if err != nil {
		t.Fatalf("空敏感字段更新失败: %v", err)
	}
	if updated.AmapJSAPIKey != amapKey || updated.AmapSecurityJSCode != amapCode ||
		updated.S3AccessKeyID != access || updated.S3SecretAccessKey != secret ||
		updated.S3Endpoint != "https://s3.ap-southeast-1.amazonaws.com" || updated.S3PathPrefix != "uploads/forms" {
		t.Fatalf("空值覆盖了已保存配置: %+v", updated)
	}

	// 显式覆盖 secret。
	newSecret := "new-secret-key-0987654321"
	updated, err = svc.Update(ctx, UpdateInput{S3SecretAccessKey: newSecret}, actor)
	if err != nil || updated.S3SecretAccessKey != newSecret {
		t.Fatalf("覆盖 S3 Secret 失败: err=%v", err)
	}
	// 显式清除高德 Key，安全密钥仍保留。
	updated, err = svc.Update(ctx, UpdateInput{ClearAmapJSAPIKey: true}, actor)
	if err != nil {
		t.Fatalf("清除高德 Key 失败: %v", err)
	}
	if updated.AmapJSAPIKey != "" || updated.AmapSecurityJSCode != amapCode {
		t.Fatalf("清除高德 Key 结果异常: %+v", updated)
	}
	// 显式清空 S3 非敏感字段但 secret 仍在 -> 不完整报错。
	if _, err := svc.Update(ctx, UpdateInput{S3Endpoint: strp(""), S3Region: strp(""), S3Bucket: strp("")}, actor); err == nil {
		t.Fatal("S3 核心字段不完整时应拒绝")
	}
	// 清空全部 S3 字段（显式清空非敏感 + 清除密钥）-> 合法。
	updated, err = svc.Update(ctx, UpdateInput{
		S3Endpoint: strp(""), S3Region: strp(""), S3Bucket: strp(""), S3PathPrefix: strp(""), S3PublicBaseURL: strp(""),
		ClearS3AccessKeyID: true, ClearS3SecretAccessKey: true, ClearAmapSecurityJSCode: true,
	}, actor)
	if err != nil {
		t.Fatalf("清空全部 S3/高德配置失败: %v", err)
	}
	view = View(updated)
	if view.Amap.HasJSAPIKey || view.Amap.HasSecurityJSCode || view.S3.Configured || view.S3.HasAccessKeyID || view.S3.HasSecretAccessKey {
		t.Fatalf("清除后仍有残留配置: %+v", view)
	}
}

func TestAppSettingsValidation(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	cases := []struct {
		name string
		in   UpdateInput
	}{
		{"amap Key 含空白", UpdateInput{AmapJSAPIKey: "abc def"}},
		{"amap Key 过长", UpdateInput{AmapJSAPIKey: long(MaxAmapKeyLength + 1)}},
		{"安全密钥含控制字符", UpdateInput{AmapSecurityJSCode: "abc\x01def"}},
		{"endpoint 非 http", UpdateInput{S3Endpoint: strp("ftp://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"endpoint 无主机", UpdateInput{S3Endpoint: strp("https://"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"endpoint 带查询", UpdateInput{S3Endpoint: strp("https://example.com?a=1"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"S3 仅填 bucket", UpdateInput{S3Bucket: strp("bucket-name")}},
		{"S3 仅填路径前缀", UpdateInput{S3PathPrefix: strp("uploads")}},
		{"S3 缺少 secret", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890"}},
		{"S3 缺少 endpoint", UpdateInput{S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"bucket 大写", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("BadBucket"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"bucket 过短", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("ab"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"region 非法", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("bad region"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890"}},
		{"publicBaseUrl 非 http", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890", S3PublicBaseURL: strp("s3://bucket")}},
		{"publicBaseUrl 带路径", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890", S3PublicBaseURL: strp("https://cdn.example.com/path")}},
		{"publicBaseUrl 带用户信息", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890", S3PublicBaseURL: strp("https://u:p@cdn.example.com")}},
		{"secret 过长", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: long(MaxSecretAccessLength + 1)}},
		{"路径前缀含控制字符", UpdateInput{S3Endpoint: strp("https://example.com"), S3Region: strp("us-east-1"), S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890", S3PathPrefix: strp("a\nb")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, actor := newSettingsServiceForTest(t)
			if _, err := svc.Update(context.Background(), tc.in, actor); err == nil {
				t.Fatal("期望校验失败")
			} else if model.ErrorCode(err) != "invalid_argument" {
				t.Fatalf("错误码应为 invalid_argument: %v", err)
			}
		})
	}
	// 整组留空合法；http endpoint 且带路径（如 MinIO）合法。
	svc, actor := newSettingsServiceForTest(t)
	if _, err := svc.Update(context.Background(), UpdateInput{AmapJSAPIKey: "valid-key-123456", AmapSecurityJSCode: "valid-code-123456"}, actor); err != nil {
		t.Fatalf("仅配置高德应合法: %v", err)
	}
	if _, err := svc.Update(context.Background(), UpdateInput{
		S3Endpoint: strp("http://minio.local:9000/s3"), S3Region: strp("us-east-1"),
		S3Bucket: strp("bucket-name"), S3AccessKeyID: "ak-1234567890", S3SecretAccessKey: "sk-1234567890",
		S3PublicBaseURL: strp("https://cdn.example.com/"), S3PathPrefix: strp("forms/2027"),
	}, actor); err != nil {
		t.Fatalf("合法 S3 配置应通过: %v", err)
	}
}
