package shortlink

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

func newTestService(t *testing.T) (*Service, *model.Domain, *model.User) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	role := &model.Role{Code: "tester", Name: "测试", Permissions: []string{"link:read"}}
	if err := st.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	user := &model.User{Username: "tester", PasswordHash: "x", DisplayName: "测试员", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	domain := &model.Domain{Host: "s.test", BaseURL: "https://s.test", Name: "测试域名", Status: 1, IsDefault: true}
	if err := st.CreateDomain(ctx, domain); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.DataDir = filepath.Dir(filepath.Join(t.TempDir(), "unused"))
	return New(st, cfg), domain, user
}

func TestCreateBatchLinks(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)

	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/path",
		Title: "批量", Count: 3, CodeLength: 12,
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Links) != 3 || res.BatchID == "" {
		t.Fatalf("batch result=%+v", res)
	}
	seen := map[string]bool{}
	for _, l := range res.Links {
		if len(l.Code) != 12 {
			t.Fatalf("code length=%d code=%s", len(l.Code), l.Code)
		}
		if seen[l.Code] {
			t.Fatalf("duplicate code %s", l.Code)
		}
		seen[l.Code] = true
		if l.ShortURL != "https://s.test/"+l.Code {
			t.Fatalf("short url=%s", l.ShortURL)
		}
	}

	ops, total, err := svc.ListOperations(ctx, store.LinkOperationFilter{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(ops) != 1 {
		t.Fatalf("operations=%d total=%d", len(ops), total)
	}
	op := ops[0]
	if op.Action != model.LinkOpCreate || op.ItemCount != 3 || len(op.Items) != 3 || op.BatchID != res.BatchID {
		t.Fatalf("operation=%+v", op)
	}
	if op.ActorName != "测试员" || op.DomainHost != "s.test" {
		t.Fatalf("operation actor/domain=%+v", op)
	}
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	cases := []struct {
		name string
		in   Input
	}{
		{"数量超限", Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example", Count: MaxBatchCreate + 1}},
		{"长度过短", Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example", CodeLength: 3}},
		{"长度过长", Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example", CodeLength: 33}},
		{"批量指定短码", Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example", Count: 2, Code: "abc"}},
		{"域名不存在", Input{DomainID: 9999, Mode: model.LinkModeRedirect, TargetURL: "https://e.example"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(ctx, tc.in, actor); err == nil {
				t.Fatalf("%s 应该被拒绝", tc.name)
			}
		})
	}
}

func TestDefaultCodeLength(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Links) != 1 || len(res.Links[0].Code) != svc.Cfg.CodeLength {
		t.Fatalf("默认长度不符: %+v", res.Links)
	}
}

func TestDeleteAndRestore(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a",
		Title: "待恢复", Status: intPtr(0),
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	link := res.Links[0]
	if err := svc.Delete(ctx, link.ID, actor); err != nil {
		t.Fatal(err)
	}
	ops, total, err := svc.ListOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpDelete, Page: 1, PageSize: 10})
	if err != nil || total != 1 {
		t.Fatalf("delete ops=%d total=%d err=%v", len(ops), total, err)
	}
	op := ops[0]
	if !op.CanRestore || op.Before == nil {
		t.Fatalf("delete operation 应可恢复: %+v", op)
	}
	restored, err := svc.Restore(ctx, op.ID, actor)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID == link.ID {
		t.Fatal("恢复应生成新的链接 ID")
	}
	if restored.Code != link.Code || restored.TargetURL != link.TargetURL || restored.Status != 0 {
		t.Fatalf("恢复内容不一致: %+v", restored)
	}
	after, _ := svc.GetOperation(ctx, op.ID)
	if after.RestoredAt == nil || after.CanRestore {
		t.Fatalf("删除记录应标记已恢复: %+v", after)
	}
	if _, err := svc.Restore(ctx, op.ID, actor); err == nil {
		t.Fatal("重复恢复必须失败")
	}
}

func TestRestoreCodeConflict(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a", Code: "keepme",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, res.Links[0].ID, actor); err != nil {
		t.Fatal(err)
	}
	ops, _, _ := svc.ListOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpDelete, Page: 1, PageSize: 10})
	if _, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/b", Code: "keepme",
	}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, ops[0].ID, actor); err == nil {
		t.Fatal("短码被占用时恢复必须失败")
	}
}

func TestRestoreMissingDomain(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, res.Links[0].ID, actor); err != nil {
		t.Fatal(err)
	}
	ops, _, _ := svc.ListOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpDelete, Page: 1, PageSize: 10})
	if err := svc.Store.DeleteDomain(ctx, domain.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(ctx, ops[0].ID, actor); err == nil {
		t.Fatal("域名不存在时恢复必须失败")
	}
}

func TestUpdateOperationLog(t *testing.T) {
	ctx := context.Background()
	svc, domain, actor := newTestService(t)
	res, err := svc.Create(ctx, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a", Title: "旧标题",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	link := res.Links[0]
	// 无变化不应产生多余记录。
	if _, err := svc.Update(ctx, link.ID, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a", Title: "旧标题",
	}, actor); err != nil {
		t.Fatal(err)
	}
	ops, total, _ := svc.ListOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpUpdate, Page: 1, PageSize: 10})
	if total != 0 {
		t.Fatalf("无变化更新不应记录: %d", total)
	}
	if _, err := svc.Update(ctx, link.ID, Input{
		DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://e.example/a", Title: "新标题",
	}, actor); err != nil {
		t.Fatal(err)
	}
	ops, total, _ = svc.ListOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpUpdate, Page: 1, PageSize: 10})
	if total != 1 || ops[0].Before == nil || ops[0].After == nil {
		t.Fatalf("更新记录缺失: total=%d ops=%+v", total, ops)
	}
	if ops[0].Before.Title != "旧标题" || ops[0].After.Title != "新标题" {
		t.Fatalf("更新前后快照不符: %+v", ops[0])
	}
}

func intPtr(v int) *int { return &v }

// TestLinkOwnershipIsolation 验证链接查询与变更都按创建人隔离。
func TestLinkOwnershipIsolation(t *testing.T) {
	ctx := context.Background()
	svc, domain, actorA := newTestService(t)
	role, err := svc.Store.GetRoleByCode(ctx, "tester")
	if err != nil {
		t.Fatal(err)
	}
	actorB := &model.User{Username: "owner-b", PasswordHash: "x", DisplayName: "B", RoleID: role.ID, Status: 1}
	if err := svc.Store.CreateUser(ctx, actorB); err != nil {
		t.Fatal(err)
	}

	resA, err := svc.Create(ctx, Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://a.example"}, actorA)
	if err != nil {
		t.Fatal(err)
	}
	resB, err := svc.Create(ctx, Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://b.example"}, actorB)
	if err != nil {
		t.Fatal(err)
	}
	linkA, linkB := resA.Links[0], resB.Links[0]

	items, total, err := svc.List(ctx, actorA.ID, domain.ID, "", "", "", 1, 10)
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != linkA.ID {
		t.Fatalf("A 列表 total=%d items=%d err=%v", total, len(items), err)
	}
	if _, err := svc.GetForUser(ctx, linkB.ID, actorA.ID); err == nil {
		t.Fatal("A 不应读取 B 的链接")
	}
	if _, err := svc.Update(ctx, linkB.ID, Input{DomainID: domain.ID, Mode: model.LinkModeRedirect, TargetURL: "https://x.example"}, actorA); err == nil {
		t.Fatal("A 不应修改 B 的链接")
	}
	if _, err := svc.SetStatus(ctx, linkB.ID, 0, actorA); err == nil {
		t.Fatal("A 不应启停 B 的链接")
	}
	if err := svc.Delete(ctx, linkB.ID, actorA); err == nil {
		t.Fatal("A 不应删除 B 的链接")
	}
	if _, err := svc.Stats(ctx, linkB.ID, actorA.ID); err == nil {
		t.Fatal("A 不应查看 B 的链接统计")
	}
	if _, err := svc.GetForUser(ctx, linkB.ID, actorB.ID); err != nil {
		t.Fatalf("B 应能读取自己的链接: %v", err)
	}
}

// TestImageMediaOwnership 验证图片链接只能引用当前账号关联的媒体。
func TestImageMediaOwnership(t *testing.T) {
	ctx := context.Background()
	svc, domain, actorA := newTestService(t)
	role, err := svc.Store.GetRoleByCode(ctx, "tester")
	if err != nil {
		t.Fatal(err)
	}
	actorB := &model.User{Username: "other", PasswordHash: "x", DisplayName: "B", RoleID: role.ID, Status: 1}
	if err := svc.Store.CreateUser(ctx, actorB); err != nil {
		t.Fatal(err)
	}
	m := &model.Media{
		PublicID: "media-own-test", RelPath: "2026/01/01/test.png", Mime: "image/png",
		Width: 1, Height: 1, SizeBytes: 1, SHA256: "sha-own-test",
	}
	if err := svc.Store.CreateMediaForUser(ctx, m, actorA.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Create(ctx, Input{DomainID: domain.ID, Mode: model.LinkModeImage, MediaID: &m.ID}, actorA); err != nil {
		t.Fatalf("所有者创建图片链接应成功: %v", err)
	}
	if _, err := svc.Create(ctx, Input{DomainID: domain.ID, Mode: model.LinkModeImage, MediaID: &m.ID}, actorB); err == nil {
		t.Fatal("非所有者引用媒体必须被拒绝")
	}
}
