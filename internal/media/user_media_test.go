package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

func pngBytesColor(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for x := 0; x < 8; x++ {
		for y := 0; y < 6; y++ {
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newUserMediaEnv(t *testing.T) (*Service, *store.Store, int64, int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	role := &model.Role{Code: "media_user", Name: "媒体用户", Permissions: []string{"media:read", "media:write", "media:delete"}}
	if err := st.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	a := &model.User{Username: "user-a", PasswordHash: "x", DisplayName: "A", RoleID: role.ID, Status: 1}
	b := &model.User{Username: "user-b", PasswordHash: "x", DisplayName: "B", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, b); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.MediaDir = "pic"
	return New(st, cfg), st, a.ID, b.ID
}

// TestUserMediaIsolationAndSoftDelete 验证相同图片全局复用、用户之间互相隔离，
// 删除只解除当前用户关联，清理任务只删除无主图片。
func TestUserMediaIsolationAndSoftDelete(t *testing.T) {
	ctx := context.Background()
	svc, st, userA, userB := newUserMediaEnv(t)
	first := pngBytesColor(t, 10, 20, 30)

	ma, reusedA, err := svc.Import(ctx, bytes.NewReader(first), userA)
	if err != nil {
		t.Fatal(err)
	}
	if reusedA {
		t.Fatal("首次上传不应复用")
	}
	mb, reusedB, err := svc.Import(ctx, bytes.NewReader(first), userB)
	if err != nil {
		t.Fatal(err)
	}
	if !reusedB || mb.ID != ma.ID {
		t.Fatalf("相同图片应复用同一资源: a=%d b=%d reused=%v", ma.ID, mb.ID, reusedB)
	}

	var mediaCount, assocCount int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(1) FROM media`).Scan(&mediaCount)
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(1) FROM user_media WHERE deleted_at IS NULL`).Scan(&assocCount)
	if mediaCount != 1 || assocCount != 2 {
		t.Fatalf("media=%d associations=%d", mediaCount, assocCount)
	}

	listA, totalA, err := svc.List(ctx, userA, 1, 10)
	if err != nil || totalA != 1 || len(listA) != 1 {
		t.Fatalf("A 列表 total=%d items=%d err=%v", totalA, len(listA), err)
	}
	listB, totalB, err := svc.List(ctx, userB, 1, 10)
	if err != nil || totalB != 1 || len(listB) != 1 {
		t.Fatalf("B 列表 total=%d items=%d err=%v", totalB, len(listB), err)
	}

	second := pngBytesColor(t, 40, 50, 60)
	m2, _, err := svc.Import(ctx, bytes.NewReader(second), userA)
	if err != nil {
		t.Fatal(err)
	}
	_, totalA, _ = svc.List(ctx, userA, 1, 10)
	_, totalB, _ = svc.List(ctx, userB, 1, 10)
	if totalA != 2 || totalB != 1 {
		t.Fatalf("新增后 A=%d B=%d", totalA, totalB)
	}

	// B 不能删除 A 独有的图片关联。
	if err := svc.Delete(ctx, m2.ID, userB); err == nil {
		t.Fatal("非所有者删除关联应失败")
	}
	// A 删除关联后，media 行仍存在。
	if err := svc.Delete(ctx, m2.ID, userA); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetMedia(ctx, m2.ID); err != nil {
		t.Fatalf("逻辑删除后 media 行应保留: %v", err)
	}
	if _, totalA, _ = svc.List(ctx, userA, 1, 10); totalA != 1 {
		t.Fatalf("A 逻辑删除后 total=%d", totalA)
	}

	// 重新上传同一图片会恢复关联。
	if _, reused, err := svc.Import(ctx, bytes.NewReader(second), userA); err != nil || !reused {
		t.Fatalf("重新上传应恢复关联: reused=%v err=%v", reused, err)
	}
	if _, totalA, _ = svc.List(ctx, userA, 1, 10); totalA != 2 {
		t.Fatalf("恢复关联后 A total=%d", totalA)
	}

	// 双方都移除第一张图后，清理任务删除无主资源与文件。
	if err := svc.Delete(ctx, ma.ID, userA); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, ma.ID, userB); err != nil {
		t.Fatal(err)
	}
	removed, err := svc.CleanupOrphan(ctx)
	if err != nil || removed != 1 {
		t.Fatalf("清理数量=%d err=%v", removed, err)
	}
	if _, err := st.GetMedia(ctx, ma.ID); err == nil {
		t.Fatal("无主 media 应被清理")
	}
	if _, err := os.Stat(filepath.Join(svc.Root, filepath.FromSlash(ma.RelPath))); !os.IsNotExist(err) {
		t.Fatalf("无主图片文件应被删除: %v", err)
	}

	// 第二张图仍有 A 的关联，清理不应删除。
	if removed, err := svc.CleanupOrphan(ctx); err != nil || removed != 0 {
		t.Fatalf("有主图片不应被清理: removed=%d err=%v", removed, err)
	}
	if _, totalA, _ = svc.List(ctx, userA, 1, 10); totalA != 1 {
		t.Fatalf("A 剩余图片 total=%d", totalA)
	}
}
