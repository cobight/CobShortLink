package store

import (
	"context"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func TestFormNotificationStoreCRUDUniqueDeliveryAndCascade(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	form := &model.Form{Name: "通知存储表单", PublicID: "notification-store-01", Schema: testFormSchema(), Version: 1, Status: 1, AllowEdit: true}
	if err := st.CreateForm(ctx, form); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFormNotification(ctx, form.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("未配置通知应返回 ErrNotFound: %v", err)
	}
	cfg := &model.FormNotificationConfig{
		FormID: form.ID, Enabled: true, WebhookURL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456",
		WecomSecret: "secret-value", NotifyOnCreate: true, MaskSensitive: true, HideLocation: true,
	}
	if err := st.SaveFormNotification(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.CreatedAt == 0 || cfg.UpdatedAt == 0 {
		t.Fatalf("保存通知配置未回填时间: %+v", cfg)
	}
	got, err := st.GetFormNotification(ctx, form.ID)
	if err != nil || got.WebhookURL != cfg.WebhookURL || got.WecomSecret != "secret-value" || !got.Enabled || !got.HideLocation || !got.MaskSensitive {
		t.Fatalf("读取通知配置异常: %+v err=%v", got, err)
	}
	createdAt := got.CreatedAt
	got.Enabled = false
	got.MaskSensitive = false
	got.HideLocation = false
	if err := st.SaveFormNotification(ctx, got); err != nil {
		t.Fatal(err)
	}
	updated, _ := st.GetFormNotification(ctx, form.ID)
	if updated.CreatedAt != createdAt || updated.Enabled || updated.MaskSensitive || updated.HideLocation || !updated.NotifyOnCreate {
		t.Fatalf("更新通知配置异常: %+v", updated)
	}

	sub1 := &model.FormSubmission{FormID: form.ID, FormVersion: 1, Schema: testFormSchema(), Data: map[string]any{"name": "一"}, EditTokenHash: "h1"}
	sub2 := &model.FormSubmission{FormID: form.ID, FormVersion: 1, Schema: testFormSchema(), Data: map[string]any{"name": "二"}, EditTokenHash: "h2"}
	if err := st.CreateFormSubmission(ctx, sub1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateFormSubmission(ctx, sub2); err != nil {
		t.Fatal(err)
	}
	d1, created, err := st.EnsureFormNotificationDelivery(ctx, form.ID, sub1.ID)
	if err != nil || !created || d1.Status != model.FormNotificationStatusPending || d1.Attempts != 0 {
		t.Fatalf("创建发送记录异常: %+v created=%v err=%v", d1, created, err)
	}
	d1Again, createdAgain, err := st.EnsureFormNotificationDelivery(ctx, form.ID, sub1.ID)
	if err != nil || createdAgain || d1Again.ID != d1.ID {
		t.Fatalf("重复 Ensure 应复用同一记录: %+v created=%v err=%v", d1Again, createdAgain, err)
	}
	d2, created2, err := st.EnsureFormNotificationDelivery(ctx, form.ID, sub2.ID)
	if err != nil || !created2 || d2.ID == d1.ID {
		t.Fatalf("不同提交应创建独立记录: %+v err=%v", d2, err)
	}
	d1.Status = model.FormNotificationStatusFailed
	d1.Attempts = 3
	d1.LastError = "失败原因"
	d1.ResponseCode = 500
	if err := st.UpdateFormNotificationDelivery(ctx, d1); err != nil {
		t.Fatal(err)
	}
	gotD1, err := st.GetFormNotificationDelivery(ctx, d1.ID)
	if err != nil || gotD1.Status != model.FormNotificationStatusFailed || gotD1.Attempts != 3 || gotD1.LastError != "失败原因" || gotD1.ResponseCode != 500 {
		t.Fatalf("更新发送记录异常: %+v err=%v", gotD1, err)
	}
	if _, err := st.GetFormNotificationDeliveryBySubmission(ctx, form.ID, 99999); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在发送记录应返回 ErrNotFound: %v", err)
	}

	// 删除提交级联删除发送记录；删除表单级联删除通知配置与剩余记录。
	if err := st.DeleteFormSubmission(ctx, form.ID, sub1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFormNotificationDelivery(ctx, d1.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除提交后发送记录应级联删除: %v", err)
	}
	if err := st.DeleteForm(ctx, form.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFormNotification(ctx, form.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单后通知配置应级联删除: %v", err)
	}
	if _, err := st.GetFormNotificationDelivery(ctx, d2.ID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单后发送记录应级联删除: %v", err)
	}
}

func TestListAllFormSubmissionsAscending(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	form := &model.Form{Name: "全量提交表单", PublicID: "all-submissions-01", Schema: testFormSchema(), Version: 1, Status: 1, AllowEdit: true}
	if err := st.CreateForm(ctx, form); err != nil {
		t.Fatal(err)
	}
	first := &model.FormSubmission{FormID: form.ID, FormVersion: 1, Schema: testFormSchema(), Data: map[string]any{"name": "先"}, EditTokenHash: "a"}
	second := &model.FormSubmission{FormID: form.ID, FormVersion: 1, Schema: testFormSchema(), Data: map[string]any{"name": "后"}, EditTokenHash: "b"}
	if err := st.CreateFormSubmission(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateFormSubmission(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE form_submissions SET created_at = ? WHERE id = ?`, 200, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE form_submissions SET created_at = ? WHERE id = ?`, 100, first.ID); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListAllFormSubmissions(ctx, form.ID)
	if err != nil || len(items) != 2 || items[0].ID != first.ID || items[1].ID != second.ID {
		t.Fatalf("全量提交应按创建时间升序返回: %+v err=%v", items, err)
	}
}
