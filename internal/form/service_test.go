package form

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

func newFormServiceForTest(t *testing.T) (*Service, *store.Store, *model.User) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "form.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	role := &model.Role{Code: "form_admin", Name: "表单管理员"}
	if err := st.SeedRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	role, err = st.GetRoleByCode(ctx, "form_admin")
	if err != nil {
		t.Fatal(err)
	}
	user := &model.User{Username: "tester", PasswordHash: "x", DisplayName: "测试", RoleID: role.ID, Status: 1}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	return New(st), st, user
}

func simpleSchemaForTest(extraRules ...map[string]any) model.FormSchema {
	rules := []map[string]any{
		{
			"type": "input", "field": "name", "title": "姓名",
			"validate": []any{map[string]any{"required": true}},
		},
		{
			"type": "input", "field": "phone", "title": "手机号",
		},
	}
	rules = append(rules, extraRules...)
	return model.FormSchema{Version: 1, Rules: rules, Settings: map[string]any{}}
}

func int64Ptr(v int64) *int64 { return &v }
func intPtr(v int) *int       { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestServiceTemplateSnapshotAndDeleteConstraint(t *testing.T) {
	ctx := context.Background()
	svc, _, actor := newFormServiceForTest(t)
	schema1 := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
		},
		Settings: map[string]any{"submitText": "提交", "theme": "sakura"},
	}
	tpl, err := svc.CreateTemplate(ctx, TemplateInput{Name: " 报名模板 ", Description: " 描述 ", Schema: schema1}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Name != "报名模板" || tpl.Description != "描述" || tpl.Status != 1 || tpl.CreatedBy == nil || *tpl.CreatedBy != actor.ID {
		t.Fatalf("模板创建字段异常: %+v", tpl)
	}
	schema2 := schema1
	schema2.Rules = append(append([]map[string]any{}, schema1.Rules...),
		map[string]any{"type": "input", "field": "phone", "title": "手机号"})
	tpl, err = svc.UpdateTemplate(ctx, tpl.ID, TemplateInput{Name: "报名模板", Description: "新描述", Schema: schema2, BaseVersion: 1}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(tpl.Schema.Rules) != 2 || tpl.Description != "新描述" {
		t.Fatalf("模板更新异常: %+v", tpl)
	}

	form, err := svc.CreateForm(ctx, CreateFormInput{
		TemplateID: &tpl.ID, Description: "实例描述", Status: intPtr(1),
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if form.TemplateID == nil || *form.TemplateID != tpl.ID || form.TemplateName != "报名模板" || form.Name != "报名模板" {
		t.Fatalf("模板快照元数据异常: %+v", form)
	}
	if len(form.Schema.Rules) != 2 || form.Version != 1 || form.Status != 1 || form.PublicID == "" {
		t.Fatalf("表单快照异常: %+v", form)
	}
	if form.Schema.Settings["theme"] != "sakura" || form.Schema.Settings["submitText"] != "提交" {
		t.Fatalf("模板 settings（含主题）未复制到表单快照: %+v", form.Schema.Settings)
	}
	if err := ValidatePublicID(form.PublicID); err != nil {
		t.Fatalf("自动生成的 publicId 非法: %v", err)
	}

	// 模板后续增加字段，不应反向修改已有表单快照。
	schema3 := schema2
	schema3.Rules = append(append([]map[string]any{}, schema2.Rules...),
		map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	if _, err := svc.UpdateTemplate(ctx, tpl.ID, TemplateInput{Name: "报名模板", Description: "再次更新", Schema: schema3, BaseVersion: 2}, actor); err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc.GetForm(ctx, form.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Schema.Rules) != 2 {
		t.Fatalf("已有表单快照被模板更新影响: %+v", reloaded.Schema.Rules)
	}

	if _, err := svc.CreateForm(ctx, CreateFormInput{TemplateID: &tpl.ID, Schema: &schema1}, actor); err == nil {
		t.Fatal("模板与自定义规则同时传入应拒绝")
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{}, actor); err == nil {
		t.Fatal("缺少模板与规则应拒绝")
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{TemplateID: int64Ptr(9999)}, actor); err == nil || model.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("不存在的模板应拒绝: %v", err)
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{Name: "x", Schema: &schema1, Status: intPtr(2)}, actor); err == nil {
		t.Fatal("非法状态应拒绝")
	}

	if err := svc.DeleteTemplate(ctx, tpl.ID, 3); err == nil || model.ErrorCode(err) != "in_use" {
		t.Fatalf("被引用模板删除应拒绝: %v", err)
	}
	if err := svc.DeleteForm(ctx, form.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTemplate(ctx, tpl.ID, 3); err != nil {
		t.Fatalf("删除无引用模板失败: %v", err)
	}
	if err := svc.DeleteTemplate(ctx, tpl.ID, 3); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("重复删除模板应返回 ErrNotFound: %v", err)
	}
	// 创建/更新模板的基础校验。
	if _, err := svc.CreateTemplate(ctx, TemplateInput{Name: " ", Schema: schema1}, actor); err == nil {
		t.Fatal("空模板名应拒绝")
	}
	if _, err := svc.CreateTemplate(ctx, TemplateInput{Name: "坏规则", Schema: model.FormSchema{Version: 99}}, actor); err == nil {
		t.Fatal("非法规则版本应拒绝")
	}
}

func TestServiceFormPasswordAndPublicID(t *testing.T) {
	ctx := context.Background()
	svc, st, actor := newFormServiceForTest(t)
	schema := simpleSchemaForTest()
	form, err := svc.CreateForm(ctx, CreateFormInput{
		Name: "密码表单", Schema: &schema, Password: "secret123", Status: intPtr(1), PublicID: "customid1234",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if form.PublicID != "customid1234" || !form.HasPassword || form.PasswordHash == "" || form.PasswordHash == "secret123" {
		t.Fatalf("密码表单创建异常: %+v", form)
	}
	if !VerifyFormPassword(form, "secret123") || VerifyFormPassword(form, "wrong") {
		t.Fatal("表单密码校验异常")
	}
	if _, err := svc.GetFormByPublicID(ctx, "customid1234"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{Name: "重复", Schema: &schema, PublicID: "customid1234"}, actor); err == nil || model.ErrorCode(err) != "conflict" {
		t.Fatalf("重复 publicId 应冲突: %v", err)
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{Name: "非法 ID", Schema: &schema, PublicID: "bad-id"}, actor); err == nil {
		t.Fatal("非法 publicId 应拒绝")
	}
	if _, err := svc.CreateForm(ctx, CreateFormInput{Name: "弱密码", Schema: &schema, Password: "123"}, actor); err == nil {
		t.Fatal("过短表单密码应拒绝")
	}

	updated, err := svc.SetFormPassword(ctx, form.ID, "newpass123", actor)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HasPassword || updated.PasswordVersion != form.PasswordVersion+1 || !VerifyFormPassword(updated, "newpass123") || VerifyFormPassword(updated, "secret123") {
		t.Fatalf("修改密码后状态异常: %+v", updated)
	}
	if _, err := svc.SetFormPassword(ctx, form.ID, "123", actor); err == nil {
		t.Fatal("设置过短密码应拒绝")
	}
	cleared, err := svc.ClearFormPassword(ctx, form.ID, actor)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.HasPassword || cleared.PasswordHash != "" || cleared.PasswordVersion != updated.PasswordVersion+1 {
		t.Fatalf("清除密码后状态异常: %+v", cleared)
	}
	if !VerifyFormPassword(cleared, "anything") {
		t.Fatal("未设置密码的表单应直接校验通过")
	}
	if _, err := svc.ClearFormPassword(ctx, 9999, actor); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在表单清密应返回 ErrNotFound: %v", err)
	}

	// 自动生成 publicId 与更新版本/字段。
	autoForm, err := svc.CreateForm(ctx, CreateFormInput{Name: "自动ID表单", Schema: &schema}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(autoForm.PublicID) != 16 || !publicIDRe.MatchString(autoForm.PublicID) {
		t.Fatalf("自动 publicId 异常: %q", autoForm.PublicID)
	}
	name := "改名表单"
	updatedForm, err := svc.UpdateForm(ctx, autoForm.ID, UpdateFormInput{
		Name: &name, Status: intPtr(1), AllowEdit: boolPtr(false),
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if updatedForm.Name != "改名表单" || updatedForm.Status != 1 || updatedForm.AllowEdit || updatedForm.Version != autoForm.Version {
		t.Fatalf("元数据更新异常: %+v", updatedForm)
	}
	newSchema := simpleSchemaForTest(map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	updatedForm, err = svc.UpdateForm(ctx, autoForm.ID, UpdateFormInput{Schema: &newSchema}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if updatedForm.Version != autoForm.Version+1 || len(updatedForm.Schema.Rules) != 3 {
		t.Fatalf("规则变更应递增 version: %+v", updatedForm)
	}
	sameVersion := updatedForm.Version
	sameSchema := updSchemaCopy(updatedForm.Schema)
	updatedForm, err = svc.UpdateForm(ctx, autoForm.ID, UpdateFormInput{Schema: &sameSchema}, actor)
	if err != nil {
		t.Fatalf("相同规则更新失败: %v", err)
	}
	if updatedForm.Version != sameVersion {
		t.Fatalf("相同规则不应递增 version: %d -> %d", sameVersion, updatedForm.Version)
	}
	domain := &model.Domain{Host: "form.test", BaseURL: "https://form.test", Status: 1}
	if err := st.CreateDomain(ctx, domain); err != nil {
		t.Fatal(err)
	}
	updatedForm, err = svc.UpdateForm(ctx, autoForm.ID, UpdateFormInput{DomainID: int64Ptr(domain.ID)}, actor)
	if err != nil || updatedForm.DomainID == nil || *updatedForm.DomainID != domain.ID {
		t.Fatalf("设置域名失败: %+v err=%v", updatedForm, err)
	}
	updatedForm, err = svc.UpdateForm(ctx, autoForm.ID, UpdateFormInput{DomainID: int64Ptr(0)}, actor)
	if err != nil || updatedForm.DomainID != nil {
		t.Fatalf("清除域名失败: %+v err=%v", updatedForm, err)
	}
	list, total, err := svc.ListForms(ctx, store.FormFilter{Keyword: "改名", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("表单列表查询异常: total=%d len=%d err=%v", total, len(list), err)
	}
	if _, err := svc.UpdateForm(ctx, 9999, UpdateFormInput{Name: &name}, actor); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("更新不存在表单应返回 ErrNotFound: %v", err)
	}
}

func updSchemaCopy(s model.FormSchema) model.FormSchema {
	return cloneSchema(s)
}

func TestServiceSubmissionLifecycleAndSnapshot(t *testing.T) {
	ctx := context.Background()
	svc, _, actor := newFormServiceForTest(t)
	schema := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
			{
				"type": "radio", "field": "gender", "title": "性别",
				"options": []any{map[string]any{"label": "男", "value": "M"}, map[string]any{"label": "女", "value": "F"}},
			},
			{"type": "hidden_location", "field": "location", "title": "定位"},
		},
		Settings: map[string]any{"fieldPresets": map[string]any{}},
	}
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "提交表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID,
		Data: map[string]any{
			"name": "张三", "gender": "M",
			"location": map[string]any{"lat": 31.2304164, "lng": 121.4737014, "accuracy": 10, "source": "browser"},
		},
		IP: "127.0.0.1", UA: "test-ua",
	})
	if err != nil {
		t.Fatal(err)
	}
	sub := created.Submission
	if created.EditToken == "" || len(created.EditToken) != 64 || sub.EditTokenHash != HashEditToken(created.EditToken) || sub.EditTokenHash == created.EditToken {
		t.Fatalf("编辑凭证生成异常: token=%q hash=%q", created.EditToken, sub.EditTokenHash)
	}
	if sub.Revision != 1 || sub.FormVersion != 1 || len(sub.Schema.Rules) != 3 || sub.Data["name"] != "张三" {
		t.Fatalf("提交记录字段异常: %+v", sub)
	}
	list, total, err := svc.ListSubmissions(ctx, store.FormSubmissionFilter{FormID: form.ID, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != sub.ID {
		t.Fatalf("提交列表异常: total=%d len=%d err=%v", total, len(list), err)
	}
	if _, err := svc.GetSubmission(ctx, form.ID, sub.ID, "wrong-token"); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("错误编辑凭证应返回 ErrNotFound: %v", err)
	}
	got, err := svc.GetSubmission(ctx, form.ID, sub.ID, created.EditToken)
	if err != nil || got.ID != sub.ID {
		t.Fatalf("正确编辑凭证读取失败: %+v err=%v", got, err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sub.ID, "wrong-token", map[string]any{"name": "李四"}); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("错误凭证更新应返回 ErrNotFound: %v", err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sub.ID, created.EditToken, map[string]any{"name": ""}); err == nil {
		t.Fatal("更新为非法必填值应失败")
	}
	updated, err := svc.UpdateSubmission(ctx, form.ID, sub.ID, created.EditToken, map[string]any{"name": "李四", "gender": "F"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || updated.Data["name"] != "李四" || updated.Data["gender"] != "F" {
		t.Fatalf("更新提交结果异常: %+v", updated)
	}

	// 表单字段快照：表单后续升级新增必填字段，不影响旧提交按旧快照修改。
	newSchema := cloneSchema(form.Schema)
	newSchema.Rules = append(newSchema.Rules, map[string]any{
		"type": "input", "field": "email", "title": "邮箱",
		"validate": []any{map[string]any{"required": true}},
	})
	form, err = svc.UpdateForm(ctx, form.ID, UpdateFormInput{Schema: &newSchema}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if form.Version != 2 {
		t.Fatalf("表单版本应升级为 2: %d", form.Version)
	}
	updated, err = svc.UpdateSubmission(ctx, form.ID, sub.ID, created.EditToken, map[string]any{"name": "王五"})
	if err != nil || updated.Revision != 3 {
		t.Fatalf("旧提交应按自身 schema 快照更新成功: %+v err=%v", updated, err)
	}
	if _, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "赵六"}}); err == nil {
		t.Fatal("新提交必须满足新增的必填字段")
	}
	newSub, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID, Data: map[string]any{"name": "赵六", "email": "z@example.com"},
	})
	if err != nil || newSub.Submission.FormVersion != 2 {
		t.Fatalf("新提交应记录新版本: %+v err=%v", newSub, err)
	}

	// 关闭 allowEdit 后禁止修改。
	if _, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{AllowEdit: boolPtr(false)}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sub.ID, created.EditToken, map[string]any{"name": "赵六"}); err == nil || model.ErrorCode(err) != "forbidden" {
		t.Fatalf("关闭 allowEdit 后更新应返回 forbidden: %v", err)
	}
	if _, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{AllowEdit: boolPtr(true)}, actor); err != nil {
		t.Fatal(err)
	}

	// 停用表单后禁止新建与修改提交。
	if _, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{Status: intPtr(0)}, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "甲", "email": "a@b.com"}}); err == nil || model.ErrorCode(err) != "form_unavailable" {
		t.Fatalf("停用表单创建提交应返回 form_unavailable: %v", err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sub.ID, created.EditToken, map[string]any{"name": "乙"}); err == nil || model.ErrorCode(err) != "form_unavailable" {
		t.Fatalf("停用表单更新提交应返回 form_unavailable: %v", err)
	}

	if err := svc.DeleteSubmission(ctx, form.ID, sub.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetSubmission(ctx, form.ID, sub.ID, created.EditToken); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除提交后应返回 ErrNotFound: %v", err)
	}
	if err := svc.DeleteSubmission(ctx, form.ID, sub.ID); err == nil || model.ErrorCode(err) != "conflict" {
		t.Fatalf("重复删除提交应返回 conflict: %v", err)
	}

	// 超长提交数据通过字段长度或总大小限制拒绝。
	longSchema := model.FormSchema{
		Version:  1,
		Rules:    []map[string]any{{"type": "input", "field": "blob", "title": "长文本"}},
		Settings: map[string]any{},
	}
	longForm, err := svc.CreateForm(ctx, CreateFormInput{Name: "长度表单", Schema: &longSchema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: longForm.ID, Data: map[string]any{"blob": strings.Repeat("a", MaxTextFieldLength+1)}}); err == nil {
		t.Fatal("超过单字段长度上限应失败")
	}
}

func TestServiceTemplateVersionHistoryAndRestore(t *testing.T) {
	ctx := context.Background()
	svc, st, actor := newFormServiceForTest(t)
	schema1 := simpleSchemaForTest()
	tpl, err := svc.CreateTemplate(ctx, TemplateInput{
		Name: "版本模板", Description: "初始描述", Schema: schema1, ChangeNote: " 初始创建 ",
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Version != 1 {
		t.Fatalf("新模板 version=%d 期望 1", tpl.Version)
	}
	versions, err := svc.ListTemplateVersions(ctx, tpl.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("初始版本列表异常: len=%d err=%v", len(versions), err)
	}
	if versions[0].Version != 1 || versions[0].ChangeNote != "初始创建" || !versions[0].Current ||
		versions[0].CreatedBy == nil || *versions[0].CreatedBy != actor.ID ||
		versions[0].CreatedByName != actor.DisplayName || versions[0].FieldCount != 2 {
		t.Fatalf("v1 版本摘要异常: %+v", versions[0])
	}
	v1, err := svc.GetTemplateVersion(ctx, tpl.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Name != "版本模板" || v1.Description != "初始描述" || len(v1.Schema.Rules) != 2 {
		t.Fatalf("v1 快照内容异常: %+v", v1)
	}

	// 内容未变化（仅传不同版本说明）时不创建新版本，也不覆盖已有版本说明。
	unchanged, err := svc.UpdateTemplate(ctx, tpl.ID, TemplateInput{
		Name: "版本模板", Description: "初始描述", Schema: schema1, ChangeNote: "不应生效", BaseVersion: 1,
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Version != 1 {
		t.Fatalf("无变化更新不应递增版本: %+v", unchanged)
	}
	versions, _ = svc.ListTemplateVersions(ctx, tpl.ID)
	if len(versions) != 1 || versions[0].ChangeNote != "初始创建" {
		t.Fatalf("无变化时不应生成新版本: %+v", versions)
	}

	// 内容变化生成 v2 并记录版本说明与保存人。
	schema2 := schema1
	schema2.Rules = append(append([]map[string]any{}, schema1.Rules...),
		map[string]any{"type": "input", "field": "email", "title": "邮箱"})
	tpl, err = svc.UpdateTemplate(ctx, tpl.ID, TemplateInput{
		Name: "版本模板", Description: "修改字段", Schema: schema2, ChangeNote: "增加邮箱字段", BaseVersion: 1,
	}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Version != 2 || len(tpl.Schema.Rules) != 3 {
		t.Fatalf("内容变化后模板异常: %+v", tpl)
	}
	versions, _ = svc.ListTemplateVersions(ctx, tpl.ID)
	if len(versions) != 2 || versions[0].Version != 2 || !versions[0].Current || versions[1].Current {
		t.Fatalf("版本列表倒序/当前标记异常: %+v", versions)
	}
	if versions[0].ChangeNote != "增加邮箱字段" || versions[0].FieldCount != 3 {
		t.Fatalf("v2 摘要异常: %+v", versions[0])
	}
	v2, err := svc.GetTemplateVersion(ctx, tpl.ID, 2)
	if err != nil || len(v2.Schema.Rules) != 3 || v2.Description != "修改字段" || v2.ChangeNote != "增加邮箱字段" {
		t.Fatalf("v2 快照异常: %+v err=%v", v2, err)
	}

	// 基于 v2 创建表单，随后恢复 v1 不应影响该表单快照。
	form, err := svc.CreateForm(ctx, CreateFormInput{TemplateID: &tpl.ID, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(form.Schema.Rules) != 3 {
		t.Fatalf("表单创建快照异常: %+v", form.Schema)
	}

	restored, err := svc.RestoreTemplateVersion(ctx, tpl.ID, 1, 2, "", actor)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Version != 3 || restored.Description != "初始描述" || len(restored.Schema.Rules) != 2 {
		t.Fatalf("恢复 v1 后模板异常: %+v", restored)
	}
	versions, _ = svc.ListTemplateVersions(ctx, tpl.ID)
	if len(versions) != 3 || versions[0].Version != 3 || !versions[0].Current || versions[0].ChangeNote != "恢复自 v1" {
		t.Fatalf("恢复后版本历史异常: %+v", versions)
	}
	v3, err := svc.GetTemplateVersion(ctx, tpl.ID, 3)
	if err != nil || len(v3.Schema.Rules) != 2 || v3.Description != "初始描述" || v3.ChangeNote != "恢复自 v1" {
		t.Fatalf("v3 恢复快照异常: %+v err=%v", v3, err)
	}
	if _, err := svc.GetTemplateVersion(ctx, tpl.ID, 2); err != nil {
		t.Fatal("恢复后旧版本 v2 应保留")
	}
	reloaded, err := svc.GetForm(ctx, form.ID)
	if err != nil || len(reloaded.Schema.Rules) != 3 || reloaded.TemplateName != "版本模板" {
		t.Fatalf("恢复模板不应影响已创建表单快照: %+v err=%v", reloaded, err)
	}

	// 恢复内容与当前一致时仍生成新版本，并允许自定义说明。
	restoredAgain, err := svc.RestoreTemplateVersion(ctx, tpl.ID, 1, 3, "重复恢复校验", actor)
	if err != nil {
		t.Fatal(err)
	}
	if restoredAgain.Version != 4 {
		t.Fatalf("重复恢复应生成新版本: %+v", restoredAgain)
	}
	v4, err := svc.GetTemplateVersion(ctx, tpl.ID, 4)
	if err != nil || v4.ChangeNote != "重复恢复校验" {
		t.Fatalf("自定义恢复说明异常: %+v err=%v", v4, err)
	}

	// 不存在版本、非法版本说明与删除模板清理历史。
	if _, err := svc.RestoreTemplateVersion(ctx, tpl.ID, 99, 4, "", actor); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("恢复不存在版本应返回 ErrNotFound: %v", err)
	}
	if _, err := svc.GetTemplateVersion(ctx, tpl.ID, 99); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("读取不存在版本应返回 ErrNotFound: %v", err)
	}
	longNote := strings.Repeat("长", 201)
	if _, err := svc.UpdateTemplate(ctx, tpl.ID, TemplateInput{
		Name: "版本模板", Description: "另一描述", Schema: schema1, ChangeNote: longNote, BaseVersion: 4,
	}, actor); err == nil || model.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("超长版本说明应被拒绝: %v", err)
	}
	if err := svc.DeleteForm(ctx, form.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTemplate(ctx, tpl.ID, 4); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := st.DB().QueryRow(`SELECT COUNT(1) FROM form_template_versions WHERE template_id = ?`, tpl.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("删除模板后历史未清理: remaining=%d err=%v", remaining, err)
	}
}
