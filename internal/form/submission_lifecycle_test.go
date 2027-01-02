package form

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
)

func lifecycleSchema() model.FormSchema {
	schema := simpleSchemaForTest()
	schema.Rules = append(schema.Rules, map[string]any{
		"type": "hidden_location", "field": "location", "title": "定位",
		"props": map[string]any{"precision": 6},
	})
	schema.Settings = map[string]any{"fieldPresets": map[string]any{"phone": "phone"}}
	return schema
}

func TestManualSubmissionLifecycleLogsAndRestore(t *testing.T) {
	ctx := context.Background()
	svc, st, creator := newFormServiceForTest(t)
	schema := lifecycleSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "生命周期表单", Schema: &schema, Status: intPtr(1)}, creator)
	if err != nil {
		t.Fatal(err)
	}
	other := &model.User{Username: "other", PasswordHash: "x", DisplayName: "其他人", RoleID: creator.RoleID, Status: 1}
	if err := st.CreateUser(ctx, other); err != nil {
		t.Fatal(err)
	}

	// 手动录入使用表单当前规则完整校验。
	for _, bad := range []map[string]any{
		{"phone": "13800138000"},
		{"name": "张三", "phone": "12345"},
		{"name": "张三", "unknown": "x"},
		{"name": "张三", "location": map[string]any{"lat": 91, "lng": 120}},
		{"name": "张三", "location": map[string]any{"lat": 30, "source": "manual"}},
	} {
		if _, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{FormID: form.ID, Data: bad, Actor: creator}); err == nil {
			t.Fatalf("非法手动录入应被拒绝: %v", bad)
		}
	}
	// 非创建者（包括其他用户）与创建人为空的表单均不允许手动录入。
	if _, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "他人"}, Actor: other}); err == nil || model.ErrorCode(err) != "forbidden" {
		t.Fatalf("非创建者手动录入应返回 forbidden: %v", err)
	}
	noCreatorForm, err := svc.CreateForm(ctx, CreateFormInput{Name: "无创建人", Schema: &schema, Status: intPtr(1)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{FormID: noCreatorForm.ID, Data: map[string]any{"name": "无人"}, Actor: creator}); err == nil || model.ErrorCode(err) != "forbidden" {
		t.Fatalf("创建人为空的表单应无人可手动录入: %v", err)
	}

	manual, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{
		FormID: form.ID,
		Data: map[string]any{
			"name": "手工记录", "phone": "13800138000",
			"location": map[string]any{"lat": 31.2304166, "lng": 121.4737014, "source": "manual"},
		},
		IP: "10.0.0.8", UA: "manual-agent", Actor: creator,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manual.Source != model.FormSubmissionSourceManual || manual.CreatedBy == nil || *manual.CreatedBy != creator.ID ||
		manual.CreatedByName != creator.DisplayName || manual.FormVersion != form.Version ||
		len(manual.Schema.Rules) != len(form.Schema.Rules) || manual.EditTokenHash != "" ||
		manual.IP != "10.0.0.8" || manual.UA != "manual-agent" || manual.Revision != 1 || manual.DeletedAt != 0 {
		t.Fatalf("手动录入记录字段异常: %+v", manual)
	}
	if manual.Data["name"] != "手工记录" || manual.Data["phone"] != "13800138000" {
		t.Fatalf("手动录入数据异常: %+v", manual.Data)
	}
	loc, _ := manual.Data["location"].(map[string]any)
	if loc["lat"].(float64) != 31.230417 || loc["lng"].(float64) != 121.473701 || loc["source"] != "manual" {
		t.Fatalf("手动录入定位规范化异常: %+v", loc)
	}
	// 手动录入记录不暴露编辑凭证，公开接口不可见/不可改。
	if _, err := svc.GetSubmission(ctx, form.ID, manual.ID, ""); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("手动记录公开 GET 应返回 ErrNotFound: %v", err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, manual.ID, "", map[string]any{"name": "改"}); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("手动记录公开 PATCH 应返回 ErrNotFound: %v", err)
	}
	logs, err := svc.ListSubmissionLogs(ctx, form.ID, manual.ID)
	if err != nil || len(logs) != 1 {
		t.Fatalf("手动录入日志数量异常: %+v err=%v", logs, err)
	}
	if logs[0].Action != "create" || logs[0].ActorType != "admin" || logs[0].ActorID == nil || *logs[0].ActorID != creator.ID ||
		logs[0].ActorName != creator.Username || logs[0].Summary != "手动录入" {
		t.Fatalf("手动录入日志内容异常: %+v", logs[0])
	}

	// 公开提交 -> 公开修改 -> 删除 -> 恢复 -> 再删除 -> 再恢复，完整日志序列。
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID,
		Data:   map[string]any{"name": "张三", "phone": "13800138000"},
		IP:     "1.2.3.4", UA: "public-agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := created.Submission.ID
	if created.Submission.Source != model.FormSubmissionSourcePublic || created.Submission.CreatedBy != nil {
		t.Fatalf("公开提交来源字段异常: %+v", created.Submission)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sid, created.EditToken, map[string]any{
		"name": "李四", "phone": "13900139000",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteSubmissionWithActor(ctx, form.ID, sid, other); err != nil {
		t.Fatal(err)
	}
	// 已删除记录：管理端可查，公开接口即使持 editToken 也返回 404。
	deleted, err := st.GetFormSubmission(ctx, form.ID, sid)
	if err != nil || deleted.DeletedAt <= 0 || deleted.DeletedBy == nil || *deleted.DeletedBy != other.ID ||
		deleted.DeletedByName != other.DisplayName {
		t.Fatalf("逻辑删除状态字段异常: %+v err=%v", deleted, err)
	}
	if _, err := svc.GetSubmission(ctx, form.ID, sid, created.EditToken); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除后公开 GET 应返回 ErrNotFound: %v", err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sid, created.EditToken, map[string]any{"name": "王五"}); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除后公开 PATCH 应返回 ErrNotFound: %v", err)
	}
	if _, err := svc.DeleteSubmissionWithActor(ctx, form.ID, sid, other); err == nil || model.ErrorCode(err) != "conflict" {
		t.Fatalf("重复删除应返回 conflict: %v", err)
	}
	// 已删除记录也可查日志。
	deletedLogs, err := svc.ListSubmissionLogs(ctx, form.ID, sid)
	if err != nil || len(deletedLogs) != 3 {
		t.Fatalf("删除后日志查询异常: len=%d err=%v", len(deletedLogs), err)
	}
	// 恢复仅创建者可操作。
	if _, err := svc.RestoreSubmissionWithActor(ctx, form.ID, sid, other); err == nil || model.ErrorCode(err) != "forbidden" {
		t.Fatalf("非创建者恢复应返回 forbidden: %v", err)
	}
	if _, err := svc.RestoreSubmissionWithActor(ctx, noCreatorForm.ID, 1, creator); err == nil || model.ErrorCode(err) != "forbidden" {
		t.Fatalf("创建人为空的表单恢复应拒绝: %v", err)
	}
	restored, err := svc.RestoreSubmissionWithActor(ctx, form.ID, sid, creator)
	if err != nil {
		t.Fatal(err)
	}
	if restored.DeletedAt != 0 || restored.DeletedBy != nil || restored.DeletedByName != "" {
		t.Fatalf("恢复后删除状态字段未清空: %+v", restored)
	}
	if _, err := svc.RestoreSubmissionWithActor(ctx, form.ID, sid, creator); err == nil || model.ErrorCode(err) != "conflict" {
		t.Fatalf("未删除记录恢复应返回 conflict: %v", err)
	}
	// 恢复后公开接口按原 editToken 恢复可用。
	got, err := svc.GetSubmission(ctx, form.ID, sid, created.EditToken)
	if err != nil || got.Data["name"] != "李四" {
		t.Fatalf("恢复后公开 GET 异常: %+v err=%v", got, err)
	}
	if _, err := svc.UpdateSubmission(ctx, form.ID, sid, created.EditToken, map[string]any{"name": "王五", "phone": "13900139000"}); err != nil {
		t.Fatalf("恢复后公开 PATCH 失败: %v", err)
	}
	if _, err := svc.DeleteSubmissionWithActor(ctx, form.ID, sid, creator); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestoreSubmissionWithActor(ctx, form.ID, sid, creator); err != nil {
		t.Fatal(err)
	}
	finalLogs, err := svc.ListSubmissionLogs(ctx, form.ID, sid)
	if err != nil {
		t.Fatal(err)
	}
	wantActions := []string{"create", "update", "delete", "restore", "update", "delete", "restore"}
	if len(finalLogs) != len(wantActions) {
		t.Fatalf("日志数量=%d 期望=%d: %+v", len(finalLogs), len(wantActions), finalLogs)
	}
	for i, action := range wantActions {
		if finalLogs[i].Action != action {
			t.Fatalf("第 %d 条日志动作=%q 期望=%q: %+v", i, finalLogs[i].Action, action, finalLogs)
		}
		if i > 0 && finalLogs[i].ID <= finalLogs[i-1].ID {
			t.Fatalf("日志应按时间与 ID 正序返回: %+v", finalLogs)
		}
	}
	if finalLogs[0].ActorType != "public" || finalLogs[0].ActorName != "公开填写" || finalLogs[0].Summary == "" {
		t.Fatalf("公开创建日志异常: %+v", finalLogs[0])
	}
	updateLog := finalLogs[1]
	if updateLog.ActorType != "public" || updateLog.ActorName != "公开填写" ||
		!strings.Contains(updateLog.Summary, "修改字段") || !strings.Contains(updateLog.Summary, "姓名") {
		t.Fatalf("公开修改日志摘要异常: %+v", updateLog)
	}
	changed, _ := updateLog.Detail["changed"].([]any)
	if len(changed) != 2 {
		t.Fatalf("公开修改日志变更明细异常: %+v", updateLog.Detail)
	}
	nameChange := changed[0].(map[string]any)
	if nameChange["field"] != "name" || nameChange["before"] != "张三" || nameChange["after"] != "李四" {
		t.Fatalf("姓名字段变更明细异常: %+v", nameChange)
	}
	phoneChange := changed[1].(map[string]any)
	if phoneChange["field"] != "phone" || phoneChange["before"] != "138****8000" || phoneChange["after"] != "139****9000" {
		t.Fatalf("手机号变更明细应脱敏: %+v", phoneChange)
	}
	if finalLogs[2].Action != model.FormSubmissionLogActionDelete || finalLogs[2].ActorName != other.Username || finalLogs[2].ActorType != "admin" {
		t.Fatalf("删除日志异常: %+v", finalLogs[2])
	}
	if finalLogs[3].Action != model.FormSubmissionLogActionRestore || finalLogs[3].ActorName != creator.Username {
		t.Fatalf("恢复日志异常: %+v", finalLogs[3])
	}
	// 旧数据无日志时返回空数组。
	legacy := &model.FormSubmission{FormID: form.ID, FormVersion: 1, Schema: schema, Data: map[string]any{"name": "旧数据"}, EditTokenHash: "old-hash"}
	if err := st.CreateFormSubmission(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	legacyLogs, err := svc.ListSubmissionLogs(ctx, form.ID, legacy.ID)
	if err != nil || legacyLogs == nil || len(legacyLogs) != 0 {
		t.Fatalf("旧数据日志应返回空数组: %+v err=%v", legacyLogs, err)
	}
	// 删除表单后提交与日志均级联清理。
	if err := st.DeleteForm(ctx, form.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFormSubmission(ctx, form.ID, sid); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单后提交应级联删除: %v", err)
	}
	if logs, err := st.ListFormSubmissionLogs(ctx, form.ID, sid); err != nil || len(logs) != 0 {
		t.Fatalf("删除表单后日志应级联删除: %+v err=%v", logs, err)
	}
}

func TestManualSubmissionNotificationToggle(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	_, svc, actor := newNotificationTestSetup(t, ts)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "手动通知表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled: boolPtr(true), WebhookURL: testWebhookURL, Secret: "test-secret-123",
	}); err != nil {
		t.Fatal(err)
	}
	// notify=false 不触发通知，也不创建发送记录。
	noNotify, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{
		FormID: form.ID, Data: map[string]any{"name": "不通知"}, Notify: false, Actor: actor,
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if deliveryCount(t, svc, noNotify.ID) != 0 {
		t.Fatal("notify=false 不应创建通知发送记录")
	}
	if hits, _, _ := ts.snapshot(); hits != 0 {
		t.Fatalf("notify=false 不应发送企微通知: hits=%d", hits)
	}
	// notify=true 且通知启用时异步发送并创建发送记录。
	withNotify, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{
		FormID: form.ID, Data: map[string]any{"name": "要通知"}, Notify: true, Actor: actor,
	})
	if err != nil {
		t.Fatal(err)
	}
	if deliveryCount(t, svc, withNotify.ID) != 1 {
		t.Fatal("notify=true 应创建唯一通知发送记录")
	}
	waitNotificationDelivery(t, svc, form.ID, withNotify.ID, model.FormNotificationStatusSuccess)
	hits, bodies, _ := ts.snapshot()
	if hits != 1 || len(bodies) != 1 || !strings.Contains(bodies[0], "要通知") {
		t.Fatalf("notify=true 应异步发送企微通知: hits=%d bodies=%v", hits, bodies)
	}
	// 通知配置未启用：即使 notify=true 也不创建发送记录、不发送。
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	disabled, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{
		FormID: form.ID, Data: map[string]any{"name": "通知关闭"}, Notify: true, Actor: actor,
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if deliveryCount(t, svc, disabled.ID) != 0 {
		t.Fatal("通知未启用时不应创建发送记录")
	}
	if hits, _, _ := ts.snapshot(); hits != 1 {
		t.Fatalf("通知未启用时不应发送企微通知: hits=%d", hits)
	}
}

func TestExportSubmissionsByStatus(t *testing.T) {
	ctx := context.Background()
	svc, _, actor := newFormServiceForTest(t)
	schema := lifecycleSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "导出状态表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	active, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "正常记录"}, Actor: actor})
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := svc.CreateManualSubmission(ctx, ManualSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "已删除记录"}, Actor: actor})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteSubmissionWithActor(ctx, form.ID, deleted.ID, actor); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000000, 0)
	readNames := func(status string) []string {
		book, _, err := svc.BuildSubmissionsWorkbookWithStatus(ctx, form.ID, status, at)
		if err != nil {
			t.Fatalf("导出 status=%s 失败: %v", status, err)
		}
		buf, err := book.WriteToBuffer()
		if err != nil {
			t.Fatal(err)
		}
		rows := readExportedRows(t, buf.Bytes())
		names := make([]string, 0)
		for _, row := range rows[1:] {
			// 前三列为提交时间/更新时间/修改次数，第 4 列为姓名字段。
			if len(row) > 3 {
				names = append(names, row[3])
			}
		}
		return names
	}
	if names := readNames(""); len(names) != 1 || names[0] != "正常记录" {
		t.Fatalf("默认导出应仅含正常记录: %v", names)
	}
	if names := readNames("active"); len(names) != 1 || names[0] != "正常记录" {
		t.Fatalf("active 导出应仅含正常记录: %v", names)
	}
	if names := readNames("deleted"); len(names) != 1 || names[0] != "已删除记录" {
		t.Fatalf("deleted 导出应仅含已删除记录: %v", names)
	}
	if names := readNames("all"); len(names) != 2 || names[0] != "正常记录" || names[1] != "已删除记录" {
		t.Fatalf("all 导出应含全部记录: %v", names)
	}
	if _, _, err := svc.BuildSubmissionsWorkbookWithStatus(ctx, form.ID, "bad", at); err == nil || model.ErrorCode(err) != "invalid_argument" {
		t.Fatalf("非法状态导出应返回 invalid_argument: %v", err)
	}
	_ = active
}
