package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestRolesAndUsers(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	for _, r := range []*model.Role{
		{Code: "super_admin", Name: "超管", Permissions: []string{"*"}},
		{Code: "viewer", Name: "只读", Permissions: []string{"link:read"}},
	} {
		if err := st.SeedRole(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SeedRole(ctx, &model.Role{Code: "super_admin", Name: "changed"}); err != nil {
		t.Fatal(err)
	}
	roles, err := st.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 2 {
		t.Fatalf("roles=%d", len(roles))
	}
	super, _ := st.GetRoleByCode(ctx, "super_admin")
	if super.Name != "超管" {
		t.Fatal("seeding must not overwrite existing role")
	}

	u := &model.User{Username: "Admin", PasswordHash: "x", DisplayName: "A", RoleID: super.ID, Status: 1}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetUserByUsername(ctx, "admin"); err != nil {
		t.Fatalf("username lookup must be case-insensitive: %v", err)
	}
	dup := &model.User{Username: "ADMIN", PasswordHash: "x", RoleID: super.ID, Status: 1}
	if err := st.CreateUser(ctx, dup); err == nil {
		t.Fatal("duplicate username must fail")
	}
	if n, _ := st.CountActiveSuperAdmins(ctx); n != 1 {
		t.Fatalf("super count=%d", n)
	}
}

func TestSessions(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Code: "viewer", Name: "只读"}
	_ = st.SeedRole(ctx, role)
	role, _ = st.GetRoleByCode(ctx, "viewer")
	u := &model.User{Username: "u1", PasswordHash: "x", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	s := &model.Session{TokenHash: "h1", UserID: u.ID, CreatedAt: 1, LastSeenAt: 1, ExpiresAt: 100}
	if err := st.CreateSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, got, err := st.GetSessionUser(ctx, "h1", 50); err != nil || got.ID != u.ID {
		t.Fatalf("session lookup err=%v", err)
	}
	if _, _, err := st.GetSessionUser(ctx, "h1", 101); err == nil {
		t.Fatal("expired session must not resolve")
	}
	if n, _ := st.DeleteExpiredSessions(ctx, 101); n != 1 {
		t.Fatalf("deleted=%d", n)
	}
}

func TestDomainsAndLinks(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	d1 := &model.Domain{Host: "s1.test", BaseURL: "https://s1.test", Status: 1}
	d2 := &model.Domain{Host: "s2.test", BaseURL: "https://s2.test", Status: 1}
	if err := st.CreateDomain(ctx, d1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDomain(ctx, d2); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDomain(ctx, &model.Domain{Host: "S1.TEST", BaseURL: "https://s1.test"}); err == nil {
		t.Fatal("host must be unique case-insensitively")
	}
	if err := st.SetDefaultDomain(ctx, d1.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDefaultDomain(ctx, d2.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetDefaultDomain(ctx)
	if got.ID != d2.ID {
		t.Fatal("default should move to d2")
	}

	l1 := &model.Link{DomainID: d1.ID, Code: "abc", Mode: "redirect", TargetURL: "https://a.example", Status: 1, CountryAllow: []string{"CN", "US"}}
	l2 := &model.Link{DomainID: d2.ID, Code: "abc", Mode: "redirect", TargetURL: "https://b.example", Status: 1}
	if err := st.CreateLink(ctx, l1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateLink(ctx, l2); err != nil {
		t.Fatalf("same code on another domain should work: %v", err)
	}
	dup := &model.Link{DomainID: d1.ID, Code: "abc", Mode: "redirect", TargetURL: "https://c.example", Status: 1}
	if err := st.CreateLink(ctx, dup); err == nil {
		t.Fatal("same code on same domain must fail")
	}
	found, err := st.GetLinkByCode(ctx, d1.ID, "abc")
	if err != nil || found.TargetURL != "https://a.example" {
		t.Fatalf("resolve err=%v", err)
	}
	if len(found.CountryAllow) != 2 || found.ShortURL != "https://s1.test/abc" {
		t.Fatalf("link fields: %+v", found)
	}
	if n, _ := st.CountLinksForDomain(ctx, d1.ID); n != 1 {
		t.Fatalf("count=%d", n)
	}
	if err := st.IncrementLinkHit(ctx, l1.ID, 123); err != nil {
		t.Fatal(err)
	}
	found, _ = st.GetLink(ctx, l1.ID)
	if found.HitCount != 1 || found.LastHitAt == nil {
		t.Fatalf("hit not recorded: %+v", found)
	}
}

func TestLinkStatsAndVisits(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	d := &model.Domain{Host: "s.test", BaseURL: "https://s.test", Status: 1}
	_ = st.CreateDomain(ctx, d)
	l := &model.Link{DomainID: d.ID, Code: "x", Mode: "redirect", TargetURL: "https://e.example", Status: 1}
	_ = st.CreateLink(ctx, l)
	visits := []*model.Visit{
		{LinkID: l.ID, DomainID: d.ID, VisitedAt: 10, Result: "hit", StatusCode: 302, Country: "中国", CountryCode: "CN"},
		{LinkID: l.ID, DomainID: d.ID, VisitedAt: 11, Result: "hit", StatusCode: 302, Country: "中国", CountryCode: "CN"},
		{LinkID: l.ID, DomainID: d.ID, VisitedAt: 12, Result: "blocked", StatusCode: 404, Country: "美国", CountryCode: "US"},
	}
	if err := st.InsertVisits(ctx, visits); err != nil {
		t.Fatal(err)
	}
	stats, err := st.LinkStats(ctx, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 3 || stats.Hit != 2 || stats.Blocked != 1 || len(stats.Top) == 0 {
		t.Fatalf("stats=%+v", stats)
	}
	items, total, err := st.ListVisits(ctx, VisitFilter{LinkID: l.ID, Page: 1, PageSize: 10})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("visits=%d total=%d err=%v", len(items), total, err)
	}
	if n, _ := st.DeleteVisitsBefore(ctx, 11); n != 1 {
		t.Fatalf("retention deleted=%d", n)
	}
}

func TestVisitQueueSkipsDeletedLinks(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	d := &model.Domain{Host: "s.test", BaseURL: "https://s.test", Status: 1}
	_ = st.CreateDomain(ctx, d)
	l := &model.Link{DomainID: d.ID, Code: "x", Mode: "redirect", TargetURL: "https://e.example", Status: 1}
	_ = st.CreateLink(ctx, l)
	if err := st.DeleteLink(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	// 删除前已排队的访问记录不得导致整批写入失败。
	if err := st.InsertVisits(ctx, []*model.Visit{
		{LinkID: l.ID, DomainID: d.ID, VisitedAt: 1, Result: "hit", StatusCode: 302},
	}); err != nil {
		t.Fatalf("orphan visit should be skipped: %v", err)
	}
}

func TestMediaUniqueness(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	m := &model.Media{PublicID: "pub", RelPath: "2026/01/01/a.png", Mime: "image/png", Width: 1, Height: 1, SizeBytes: 1, SHA256: "sha"}
	if err := st.CreateMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetMediaBySHA(ctx, "sha"); err != nil {
		t.Fatal(err)
	}
	dup := &model.Media{PublicID: "pub2", RelPath: "2026/01/01/b.png", Mime: "image/png", Width: 1, Height: 1, SizeBytes: 1, SHA256: "sha"}
	if err := st.CreateMedia(ctx, dup); err == nil {
		t.Fatal("sha256 must be unique")
	}
}

// TestVisitOwnerFilter 验证访问日志查询与清空按链接创建人隔离。
func TestVisitOwnerFilter(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Code: "visit_owner", Name: "访问所有者"}
	if err := st.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	a := &model.User{Username: "visit-a", PasswordHash: "x", RoleID: role.ID, Status: 1}
	b := &model.User{Username: "visit-b", PasswordHash: "x", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, b); err != nil {
		t.Fatal(err)
	}
	d := &model.Domain{Host: "visit.test", BaseURL: "https://visit.test", Status: 1}
	if err := st.CreateDomain(ctx, d); err != nil {
		t.Fatal(err)
	}
	linkA := &model.Link{DomainID: d.ID, Code: "a", Mode: "redirect", TargetURL: "https://a.example", Status: 1, CreatedBy: &a.ID}
	linkB := &model.Link{DomainID: d.ID, Code: "b", Mode: "redirect", TargetURL: "https://b.example", Status: 1, CreatedBy: &b.ID}
	if err := st.CreateLink(ctx, linkA); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateLink(ctx, linkB); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertVisits(ctx, []*model.Visit{
		{LinkID: linkA.ID, DomainID: d.ID, VisitedAt: 10, Result: "hit", StatusCode: 302},
		{LinkID: linkB.ID, DomainID: d.ID, VisitedAt: 11, Result: "hit", StatusCode: 302},
	}); err != nil {
		t.Fatal(err)
	}

	items, total, err := st.ListVisits(ctx, VisitFilter{OwnerID: a.ID, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(items) != 1 || items[0].LinkID != linkA.ID {
		t.Fatalf("A 访问日志 total=%d items=%d err=%v", total, len(items), err)
	}
	n, err := st.ClearVisits(ctx, VisitFilter{OwnerID: a.ID})
	if err != nil || n != 1 {
		t.Fatalf("清空 A 访问日志 removed=%d err=%v", n, err)
	}
	_, totalB, err := st.ListVisits(ctx, VisitFilter{OwnerID: b.ID, Page: 1, PageSize: 10})
	if err != nil || totalB != 1 {
		t.Fatalf("B 访问日志应保留 total=%d err=%v", totalB, err)
	}
}

// TestMigrationBackfillsUserMedia 验证升级时会把已有图片的 created_by 回填为关联。
func TestMigrationBackfillsUserMedia(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Code: "media_owner", Name: "媒体所有者"}
	if err := st.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	user := &model.User{Username: "owner", PasswordHash: "x", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	m := &model.Media{
		PublicID: "backfill", RelPath: "2026/01/01/backfill.png", Mime: "image/png",
		Width: 1, Height: 1, SizeBytes: 1, SHA256: "sha-backfill", CreatedBy: &user.ID,
	}
	if err := st.CreateMedia(ctx, m); err != nil {
		t.Fatal(err)
	}
	body, err := migrationFS.ReadFile("migrations/007_user_media.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, string(body)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM user_media WHERE user_id = ? AND media_id = ? AND deleted_at IS NULL`,
		user.ID, m.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("回填关联数量=%d", n)
	}
}

// TestMigrationAddsAdminLinkOperationPermissions 验证升级已有数据库时，
// 内置管理员角色会补齐新增权限，同时保留原有自定义权限。
func TestMigrationAddsAdminLinkOperationPermissions(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, `INSERT INTO roles(code, name, description, permissions, is_system, created_at, updated_at)
		VALUES('admin', '管理员', '', '["link:read"]', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	body, err := migrationFS.ReadFile("migrations/006_link_operations.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, string(body)); err != nil {
		t.Fatal(err)
	}
	role, err := st.GetRoleByCode(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"link:read", "link:audit", "link:restore"} {
		if !slices.Contains(role.Permissions, want) {
			t.Fatalf("管理员缺少权限 %s: %v", want, role.Permissions)
		}
	}
}
