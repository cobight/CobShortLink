package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/cobight/CobShortLink/internal/store"
)

const seedTestMasterKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func newSeedTestStore(t *testing.T) *store.Store {
	t.Helper()
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", seedTestMasterKey)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "")
	st, err := store.Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// TestSeedRequiresInitAdminEnv 验证缺失/非法初始超管环境变量即使已有用户也必须拒绝启动。
func TestSeedRequiresInitAdminEnv(t *testing.T) {
	ctx := context.Background()
	st := newSeedTestStore(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if _, err := Seed(ctx, st); !errors.Is(err, ErrInitUsernameMissing) {
		t.Fatalf("缺少用户名应返回 ErrInitUsernameMissing: %v", err)
	}
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "")
	if _, err := Seed(ctx, st); !errors.Is(err, ErrInitPasswordMissing) {
		t.Fatalf("缺少密码应返回 ErrInitPasswordMissing: %v", err)
	}
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "short")
	if _, err := Seed(ctx, st); err == nil {
		t.Fatal("弱密码应拒绝")
	}
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "bad user")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if _, err := Seed(ctx, st); err == nil {
		t.Fatal("非法用户名应拒绝")
	}
}

// TestSeedCreatesAdminOnceAndDoesNotResetExistingPassword 验证首次创建超管、
// 重复启动不重置已有密码，但环境变量仍必须存在且合法。
func TestSeedCreatesAdminOnceAndDoesNotResetExistingPassword(t *testing.T) {
	ctx := context.Background()
	st := newSeedTestStore(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "Admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "firstpassword123")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE", "0")
	created, err := Seed(ctx, st)
	if err != nil || !created {
		t.Fatalf("首次应创建超管: created=%v err=%v", created, err)
	}
	user, err := st.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	firstHash := user.PasswordHash
	if !CheckPassword(firstHash, "firstpassword123") {
		t.Fatal("初始密码哈希异常")
	}

	// 已有管理员且传入另一组合法密码：不覆盖旧密码、不报错。
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "secondpassword123")
	created, err = Seed(ctx, st)
	if err != nil || created {
		t.Fatalf("已有管理员时不应重复创建且不应报错: created=%v err=%v", created, err)
	}
	again, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || again.PasswordHash != firstHash {
		t.Fatalf("已有管理员密码不应被重置: err=%v", err)
	}
	if !CheckPassword(again.PasswordHash, "firstpassword123") || CheckPassword(again.PasswordHash, "secondpassword123") {
		t.Fatal("已有管理员仍应使用首次创建时的密码")
	}

	// 已有管理员但环境变量缺失：启动仍应失败。
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "")
	if _, err := Seed(ctx, st); !errors.Is(err, ErrInitPasswordMissing) {
		t.Fatalf("已有管理员时缺少密码环境变量仍应拒绝: %v", err)
	}
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "secondpassword123")
	if _, err := Seed(ctx, st); !errors.Is(err, ErrInitUsernameMissing) {
		t.Fatalf("已有管理员时缺少用户名环境变量仍应拒绝: %v", err)
	}
}
