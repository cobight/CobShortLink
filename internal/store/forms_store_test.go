package store

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func testFormSchema() model.FormSchema {
	return model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{
				"type": "input", "field": "name", "title": "姓名",
				"validate": []any{map[string]any{"required": true}},
			},
		},
		Settings: map[string]any{"submitText": "提交"},
	}
}

func TestFormTemplateStoreCRUDAndDeleteConstraint(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	tpl := &model.FormTemplate{Name: "报名表", Description: "初始", Schema: testFormSchema(), Status: 1}
	if err := st.CreateFormTemplate(ctx, tpl); err != nil {
		t.Fatal(err)
	}
	if tpl.ID == 0 || tpl.CreatedAt == 0 || tpl.UpdatedAt == 0 {
		t.Fatalf("模板创建后字段缺失: %+v", tpl)
	}
	got, err := st.GetFormTemplate(ctx, tpl.ID)
	if err != nil || got.Name != "报名表" || got.Schema.Version != 1 || len(got.Schema.Rules) != 1 {
		t.Fatalf("读取模板异常: %+v err=%v", got, err)
	}
	if _, err := st.GetFormTemplate(ctx, 9999); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在的模板应返回 ErrNotFound: %v", err)
	}

	list, total, err := st.ListFormTemplates(ctx, FormTemplateFilter{Keyword: "报名", Status: "1", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("模板列表异常: total=%d len=%d err=%v", total, len(list), err)
	}
	empty, total, err := st.ListFormTemplates(ctx, FormTemplateFilter{Keyword: "不存在", Page: 1, PageSize: 10})
	if err != nil || total != 0 || len(empty) != 0 {
		t.Fatalf("模板筛选异常: total=%d len=%d err=%v", total, len(empty), err)
	}

	got.Name = "报名表-更新"
	got.Description = "更新说明"
	got.Schema = testFormSchema()
	got.Schema.Settings["submitText"] = "提交报名"
	if err := st.UpdateFormTemplate(ctx, got, 1); err != nil {
		t.Fatal(err)
	}
	updated, _ := st.GetFormTemplate(ctx, tpl.ID)
	if updated.Name != "报名表-更新" || updated.Schema.Settings["submitText"] != "提交报名" {
		t.Fatalf("模板更新未生效: %+v", updated)
	}

	form := &model.Form{
		TemplateID: &tpl.ID, Name: "报名表实例", PublicID: "form-template-ref", Schema: testFormSchema(),
		Version: 1, Status: 1, AllowEdit: true,
	}
	if err := st.CreateForm(ctx, form); err != nil {
		t.Fatal(err)
	}
	err = st.DeleteFormTemplate(ctx, tpl.ID, 2)
	if err == nil || model.ErrorCode(err) != "in_use" {
		t.Fatalf("被引用模板删除应被拒绝: %v", err)
	}

	tpl2 := &model.FormTemplate{Name: "未使用模板", Schema: testFormSchema(), Status: 1}
	if err := st.CreateFormTemplate(ctx, tpl2); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteFormTemplate(ctx, tpl2.ID, 1); err != nil {
		t.Fatalf("删除未使用模板失败: %v", err)
	}
	if _, err := st.GetFormTemplate(ctx, tpl2.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除后应不存在: %v", err)
	}
	if err := st.DeleteFormTemplate(ctx, 9999, 1); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除不存在模板应返回 ErrNotFound: %v", err)
	}
}

func TestFormTemplateStoreOptimisticLockConcurrent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	tpl := &model.FormTemplate{Name: "并发模板", Schema: testFormSchema(), Status: 1, ChangeNote: "初始版本"}
	if err := st.CreateFormTemplate(ctx, tpl); err != nil {
		t.Fatal(err)
	}

	makeUpdate := func(name, note string) *model.FormTemplate {
		schema := testFormSchema()
		schema.Rules = append(schema.Rules, map[string]any{"type": "input", "field": "phone", "title": name})
		return &model.FormTemplate{ID: tpl.ID, Name: name, Description: name, Schema: schema, Status: 1, ChangeNote: note}
	}
	updates := []*model.FormTemplate{makeUpdate("并发A", "A 保存"), makeUpdate("并发B", "B 保存")}
	errs := make(chan error, len(updates))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, item := range updates {
		wg.Add(1)
		go func(tplUpdate *model.FormTemplate) {
			defer wg.Done()
			<-start
			errs <- st.UpdateFormTemplate(ctx, tplUpdate, 1)
		}(item)
	}
	close(start)
	wg.Wait()
	close(errs)

	successes, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		var conflict *model.FormTemplateVersionConflictError
		if errors.As(err, &conflict) {
			conflicts++
			if conflict.Current == nil || conflict.Current.CurrentVersion != 2 || conflict.Current.TemplateID != tpl.ID {
				t.Fatalf("冲突错误携带的最新版本信息异常: %+v", conflict.Current)
			}
			continue
		}
		t.Fatalf("并发更新返回非预期错误: %v", err)
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("并发同 baseVersion 应只有一个成功: success=%d conflict=%d", successes, conflicts)
	}
	got, err := st.GetFormTemplate(ctx, tpl.ID)
	if err != nil || got.Version != 2 {
		t.Fatalf("并发后模板版本异常: %+v err=%v", got, err)
	}
	versions, err := st.ListFormTemplateVersions(ctx, tpl.ID)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("并发后版本历史异常: %+v err=%v", versions, err)
	}
}

func TestFormStoreCRUDPasswordAndList(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	tpl := &model.FormTemplate{Name: "模板", Schema: testFormSchema(), Status: 1}
	if err := st.CreateFormTemplate(ctx, tpl); err != nil {
		t.Fatal(err)
	}
	form := &model.Form{
		TemplateID: &tpl.ID, Name: "密码表单", Description: "测试", PublicID: "public-id-0001",
		Schema: testFormSchema(), Version: 1, Status: 0, PasswordHash: "hash-v1", PasswordVersion: 1, AllowEdit: true,
	}
	if err := st.CreateForm(ctx, form); err != nil {
		t.Fatal(err)
	}
	if !form.HasPassword || form.CreatedAt == 0 {
		t.Fatalf("表单创建字段异常: %+v", form)
	}
	dup := &model.Form{Name: "重复", PublicID: "public-id-0001", Schema: testFormSchema(), AllowEdit: true}
	if err := st.CreateForm(ctx, dup); err == nil || model.ErrorCode(err) != "conflict" {
		t.Fatalf("重复 public_id 应冲突: %v", err)
	}

	got, err := st.GetForm(ctx, form.ID)
	if err != nil || got.TemplateName != "模板" || !got.HasPassword || got.PasswordHash != "hash-v1" || !got.AllowEdit {
		t.Fatalf("读取表单异常: %+v err=%v", got, err)
	}
	byPublic, err := st.GetFormByPublicID(ctx, "public-id-0001")
	if err != nil || byPublic.ID != form.ID {
		t.Fatalf("按 publicId 查询异常: %+v err=%v", byPublic, err)
	}

	got.Name = "表单更新"
	got.Status = 1
	got.Schema = model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
			{"type": "input", "field": "phone", "title": "电话"},
		},
		Settings: map[string]any{},
	}
	got.Version = 2
	if err := st.UpdateForm(ctx, got); err != nil {
		t.Fatal(err)
	}
	afterUpdate, _ := st.GetForm(ctx, form.ID)
	if afterUpdate.Name != "表单更新" || afterUpdate.Status != 1 || afterUpdate.Version != 2 {
		t.Fatalf("表单更新未生效: %+v", afterUpdate)
	}
	if afterUpdate.PasswordHash != "hash-v1" || afterUpdate.PasswordVersion != 1 {
		t.Fatalf("UpdateForm 不应修改密码字段: hash=%q version=%d", afterUpdate.PasswordHash, afterUpdate.PasswordVersion)
	}
	if len(afterUpdate.Schema.Rules) != 2 {
		t.Fatalf("表单规则未更新: %+v", afterUpdate.Schema)
	}

	if err := st.SetFormPassword(ctx, form.ID, "hash-v2", nil); err != nil {
		t.Fatal(err)
	}
	pwUpdated, _ := st.GetForm(ctx, form.ID)
	if pwUpdated.PasswordHash != "hash-v2" || pwUpdated.PasswordVersion != 2 || !pwUpdated.HasPassword {
		t.Fatalf("改密后密码状态异常: %+v", pwUpdated)
	}
	if err := st.ClearFormPassword(ctx, form.ID, nil); err != nil {
		t.Fatal(err)
	}
	pwCleared, _ := st.GetForm(ctx, form.ID)
	if pwCleared.PasswordHash != "" || pwCleared.PasswordVersion != 3 || pwCleared.HasPassword {
		t.Fatalf("清密后密码状态异常: %+v", pwCleared)
	}
	if err := st.SetFormPassword(ctx, 9999, "x", nil); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在表单改密应返回 ErrNotFound: %v", err)
	}

	form2 := &model.Form{Name: "第二个表单", PublicID: "public-id-0002", Schema: testFormSchema(), AllowEdit: false}
	if err := st.CreateForm(ctx, form2); err != nil {
		t.Fatal(err)
	}
	list, total, err := st.ListForms(ctx, FormFilter{Keyword: "表单", Status: "1", TemplateID: tpl.ID, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != form.ID {
		t.Fatalf("表单筛选异常: total=%d len=%d err=%v", total, len(list), err)
	}
	all, total, err := st.ListForms(ctx, FormFilter{Page: 1, PageSize: 1})
	if err != nil || total != 2 || len(all) != 1 {
		t.Fatalf("表单分页异常: total=%d len=%d err=%v", total, len(all), err)
	}
	if err := st.DeleteForm(ctx, form2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetForm(ctx, form2.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除后表单应不存在: %v", err)
	}
	if err := st.DeleteForm(ctx, 9999); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除不存在表单应返回 ErrNotFound: %v", err)
	}
}

func TestFormSubmissionStoreCRUDAndCascade(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	form := &model.Form{Name: "提交表单", PublicID: "submission-form-01", Schema: testFormSchema(), Version: 1, Status: 1, AllowEdit: true}
	if err := st.CreateForm(ctx, form); err != nil {
		t.Fatal(err)
	}
	other := &model.Form{Name: "其他表单", PublicID: "submission-form-02", Schema: testFormSchema(), Version: 1, Status: 1, AllowEdit: true}
	if err := st.CreateForm(ctx, other); err != nil {
		t.Fatal(err)
	}
	sub1 := &model.FormSubmission{
		FormID: form.ID, FormVersion: 1, Schema: testFormSchema(),
		Data: map[string]any{"name": "张三"}, EditTokenHash: "hash1", IP: "127.0.0.1", UA: "ua1",
	}
	if err := st.CreateFormSubmission(ctx, sub1); err != nil {
		t.Fatal(err)
	}
	sub2 := &model.FormSubmission{
		FormID: form.ID, FormVersion: 1, Schema: testFormSchema(),
		Data: map[string]any{"name": "李四"}, EditTokenHash: "hash2", IP: "127.0.0.2", UA: "ua2",
	}
	if err := st.CreateFormSubmission(ctx, sub2); err != nil {
		t.Fatal(err)
	}
	if sub1.ID == 0 || sub1.Revision != 1 || sub1.CreatedAt == 0 {
		t.Fatalf("提交记录创建字段异常: %+v", sub1)
	}
	got, err := st.GetFormSubmission(ctx, form.ID, sub1.ID)
	if err != nil || got.Data["name"] != "张三" || got.EditTokenHash != "hash1" || got.Revision != 1 {
		t.Fatalf("读取提交异常: %+v err=%v", got, err)
	}
	if _, err := st.GetFormSubmission(ctx, other.ID, sub1.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("跨表单读取提交应返回 ErrNotFound: %v", err)
	}

	got.Data = map[string]any{"name": "张三更新"}
	got.Revision = 2
	if err := st.UpdateFormSubmission(ctx, got); err != nil {
		t.Fatal(err)
	}
	updated, _ := st.GetFormSubmission(ctx, form.ID, sub1.ID)
	if updated.Data["name"] != "张三更新" || updated.Revision != 2 {
		t.Fatalf("更新提交未生效: %+v", updated)
	}

	list, total, err := st.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: form.ID, Page: 1, PageSize: 10})
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("提交列表异常: total=%d len=%d err=%v", total, len(list), err)
	}
	filtered, total, err := st.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: form.ID, Keyword: "张三更新", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(filtered) != 1 || filtered[0].ID != sub1.ID {
		t.Fatalf("提交关键词筛选异常: total=%d len=%d err=%v", total, len(filtered), err)
	}
	if err := st.DeleteFormSubmission(ctx, form.ID, sub2.ID); err != nil {
		t.Fatal(err)
	}
	softDeleted, err := st.GetFormSubmission(ctx, form.ID, sub2.ID)
	if err != nil || softDeleted.DeletedAt <= 0 {
		t.Fatalf("逻辑删除后记录应保留且 deleted_at>0: %+v err=%v", softDeleted, err)
	}
	// 删除表单应级联删除剩余提交记录。
	if err := st.DeleteForm(ctx, form.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFormSubmission(ctx, form.ID, sub1.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单后提交应级联删除: %v", err)
	}
}
