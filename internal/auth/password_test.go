package auth

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name     string
		username string
		password string
		wantErr  bool
	}{
		{"ok", "admin", "devpassword123", false},
		{"too short", "admin", "short", true},
		{"same as username", "administrator", "administrator", true},
		{"72 bytes ok", "admin", strings.Repeat("a", 72), false},
		{"over 72 bytes", "admin", strings.Repeat("a", 73), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidatePassword(c.username, c.password)
			if (err != nil) != c.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, c.wantErr)
			}
		})
	}
}

func TestHashAndCheckPassword(t *testing.T) {
	h1, err := HashPassword("devpassword123")
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := HashPassword("devpassword123")
	if h1 == h2 {
		t.Fatal("bcrypt should salt each hash")
	}
	if !CheckPassword(h1, "devpassword123") {
		t.Fatal("correct password should verify")
	}
	if CheckPassword(h1, "wrongpassword") {
		t.Fatal("wrong password should fail")
	}
}

// TestBcryptCostConfiguration 验证生产成本保持 12、测试可临时降成本并恢复，
// 且不同成本的哈希都能通过 CheckPassword 正常校验。
func TestBcryptCostConfiguration(t *testing.T) {
	if BcryptCost != 12 {
		t.Fatalf("生产 BcryptCost 应保持 12，实际 %d", BcryptCost)
	}
	h, err := HashPassword("devpassword123")
	if err != nil {
		t.Fatal(err)
	}
	cost, err := bcrypt.Cost([]byte(h))
	if err != nil || cost != bcrypt.MinCost {
		t.Fatalf("测试哈希成本应为 %d，实际 cost=%d err=%v", bcrypt.MinCost, cost, err)
	}
	if !CheckPassword(h, "devpassword123") || CheckPassword(h, "wrongpassword") {
		t.Fatal("低成本哈希应能正常校验正确与错误密码")
	}
	restore := SetBcryptCostForTest(bcrypt.MinCost + 1)
	h2, err := HashPassword("devpassword123")
	if err != nil {
		t.Fatal(err)
	}
	if cost2, err := bcrypt.Cost([]byte(h2)); err != nil || cost2 != bcrypt.MinCost+1 {
		t.Fatalf("临时调整后成本应为 %d，实际 cost=%d err=%v", bcrypt.MinCost+1, cost2, err)
	}
	restore()
	h3, err := HashPassword("devpassword123")
	if err != nil {
		t.Fatal(err)
	}
	if cost3, err := bcrypt.Cost([]byte(h3)); err != nil || cost3 != bcrypt.MinCost {
		t.Fatalf("恢复后成本应为 %d，实际 cost=%d err=%v", bcrypt.MinCost, cost3, err)
	}
}

func TestGenerateTempPassword(t *testing.T) {
	p, err := GenerateTempPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 16 {
		t.Fatalf("length=%d", len(p))
	}
	for _, r := range p {
		if !strings.ContainsRune(tempPasswordCharset, r) {
			t.Fatalf("unexpected char %q", r)
		}
	}
	if err := ValidatePassword("someone", p); err != nil {
		t.Fatalf("temp password should satisfy policy: %v", err)
	}
}

func TestNormalizePermissions(t *testing.T) {
	if _, err := NormalizePermissions([]string{"link:read", "link:read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizePermissions([]string{"unknown:perm"}); err == nil {
		t.Fatal("unknown permission must be rejected")
	}
	if _, err := NormalizePermissions([]string{"*"}); err == nil {
		t.Fatal("wildcard must not be assignable")
	}
}

func TestBuiltinRoleMatrix(t *testing.T) {
	for _, r := range BuiltinRoles() {
		switch r.Code {
		case RoleSuperAdmin:
			if len(r.Permissions) != 1 || r.Permissions[0] != "*" {
				t.Fatalf("super_admin perms = %v", r.Permissions)
			}
		case "admin":
			for _, p := range []string{
				PermFormTemplateRead, PermFormTemplateWrite, PermFormRead, PermFormWrite,
				PermFormSubmissionRead, PermFormSubmissionDelete,
			} {
				if !r.Has(p) {
					t.Fatalf("admin 缺少权限 %s: %v", p, r.Permissions)
				}
			}
		case "operator":
			if r.Has(PermLinkDelete) || r.Has(PermMediaDelete) {
				t.Fatal("operator must not delete links or media")
			}
			if !r.Has(PermLinkWrite) {
				t.Fatal("operator must write links")
			}
			for _, p := range []string{PermFormTemplateRead, PermFormRead, PermFormWrite, PermFormSubmissionRead} {
				if !r.Has(p) {
					t.Fatalf("operator 缺少权限 %s: %v", p, r.Permissions)
				}
			}
			for _, p := range []string{PermFormTemplateWrite, PermFormSubmissionDelete} {
				if r.Has(p) {
					t.Fatalf("operator 不应有权限 %s: %v", p, r.Permissions)
				}
			}
		case "viewer":
			for _, p := range r.Permissions {
				if strings.HasSuffix(p, ":write") || strings.HasSuffix(p, ":delete") || p == PermVisitExport {
					t.Fatalf("viewer has write permission %s", p)
				}
			}
			for _, p := range []string{PermFormTemplateRead, PermFormRead} {
				if !r.Has(p) {
					t.Fatalf("viewer 缺少权限 %s: %v", p, r.Permissions)
				}
			}
			for _, p := range []string{PermFormTemplateWrite, PermFormWrite, PermFormSubmissionRead, PermFormSubmissionDelete} {
				if r.Has(p) {
					t.Fatalf("viewer 不应有权限 %s: %v", p, r.Permissions)
				}
			}
		}
	}
	for _, p := range []string{
		PermFormTemplateRead, PermFormTemplateWrite, PermFormRead, PermFormWrite,
		PermFormSubmissionRead, PermFormSubmissionDelete,
	} {
		if !ValidPermission(p) {
			t.Fatalf("权限注册表缺少 %s", p)
		}
	}
	found := false
	for _, p := range Permissions() {
		if p.Code == PermFormTemplateRead && p.Group == "表单" {
			found = true
		}
	}
	if !found {
		t.Fatal("权限注册表缺少表单分组")
	}
}
