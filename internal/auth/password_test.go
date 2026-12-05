package auth

import (
	"strings"
	"testing"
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
		case "operator":
			if r.Has(PermLinkDelete) || r.Has(PermMediaDelete) {
				t.Fatal("operator must not delete links or media")
			}
			if !r.Has(PermLinkWrite) {
				t.Fatal("operator must write links")
			}
		case "viewer":
			for _, p := range r.Permissions {
				if strings.HasSuffix(p, ":write") || strings.HasSuffix(p, ":delete") || p == PermVisitExport {
					t.Fatalf("viewer has write permission %s", p)
				}
			}
		}
	}
}
