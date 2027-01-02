package form

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
)

const testWebhookURL = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456"

type wecomTestServer struct {
	server *httptest.Server
	mu     sync.Mutex
	fail   bool
	delay  time.Duration
	hits   int
	bodies []string
	query  []string
}

func newWecomTestServer(t *testing.T) *wecomTestServer {
	t.Helper()
	ts := &wecomTestServer{}
	ts.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			if n > 0 {
				body.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		ts.mu.Lock()
		ts.hits++
		ts.bodies = append(ts.bodies, body.String())
		ts.query = append(ts.query, r.URL.RawQuery)
		fail := ts.fail
		delay := ts.delay
		ts.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		w.Header().Set("Content-Type", "application/json")
		if fail {
			_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook url key=test-key-123456"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	t.Cleanup(ts.server.Close)
	return ts
}

func (ts *wecomTestServer) setFail(fail bool) {
	ts.mu.Lock()
	ts.fail = fail
	ts.mu.Unlock()
}

func (ts *wecomTestServer) snapshot() (int, []string, []string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.hits, append([]string(nil), ts.bodies...), append([]string(nil), ts.query...)
}

func newNotificationTestSetup(t *testing.T, ts *wecomTestServer) (*NotificationService, *Service, *model.User) {
	t.Helper()
	svc, st, actor := newFormServiceForTest(t)
	var client *http.Client
	if ts != nil {
		client = &http.Client{Transport: newRewriteTransport(t, ts.server)}
	}
	notif := NewNotificationService(st, client)
	notif.RetryBaseDelay = time.Millisecond
	notif.MaxAttempts = 3
	svc.SetNotificationService(notif)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = notif.Shutdown(ctx)
	})
	return notif, svc, actor
}

func notificationTestSchema() model.FormSchema {
	return model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
			{"type": "input", "field": "phone", "title": "手机号"},
			{"type": "hidden_location", "field": "location", "title": "定位信息", "props": map[string]any{"precision": 6}},
		},
		Settings: map[string]any{"fieldPresets": map[string]any{"phone": "phone"}},
	}
}

func waitNotificationDelivery(t *testing.T, svc *Service, formID, subID int64, want string) *model.FormNotificationDelivery {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		delivery, err := svc.GetSubmissionNotification(context.Background(), formID, subID)
		if err != nil {
			t.Fatal(err)
		}
		if delivery != nil && delivery.Status == want {
			return delivery
		}
		time.Sleep(10 * time.Millisecond)
	}
	delivery, _ := svc.GetSubmissionNotification(context.Background(), formID, subID)
	t.Fatalf("等待通知状态 %q 超时，当前=%+v", want, delivery)
	return nil
}

func deliveryCount(t *testing.T, svc *Service, subID int64) int {
	t.Helper()
	var count int
	if err := svc.Store.DB().QueryRow(`SELECT COUNT(1) FROM form_notification_deliveries WHERE submission_id = ?`, subID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestFormNotificationConfigMaskingKeepAndClear(t *testing.T) {
	ctx := context.Background()
	_, svc, actor := newNotificationTestSetup(t, nil)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "通知配置表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := svc.GetFormNotification(ctx, form.ID)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Enabled || defaults.HasWebhook || defaults.HasSecret || defaults.WebhookMasked != "" ||
		!defaults.MaskSensitive || !defaults.NotifyOnCreate || defaults.HideLocation {
		t.Fatalf("默认通知配置异常: %+v", defaults)
	}

	// 非法 URL 与缺少 Webhook 的启用都应拒绝，错误不泄露原始 key。
	badURL := "https://evil.example/cgi-bin/webhook/send?key=super-secret-key"
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(false), WebhookURL: badURL}); err == nil {
		t.Fatal("非企微 URL 应拒绝")
	} else if strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("校验错误泄露 key: %v", err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(true)}); err == nil {
		t.Fatal("启用但无 Webhook 应拒绝")
	}

	maskFalse := false
	hideTrue := true
	saved, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled:       boolPtr(false),
		WebhookURL:    testWebhookURL,
		Secret:        "test-secret-123",
		MaskSensitive: &maskFalse,
		HideLocation:  &hideTrue,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HasWebhook || !saved.HasSecret || saved.Enabled || saved.MaskSensitive || !saved.HideLocation || !saved.NotifyOnCreate {
		t.Fatalf("保存后的通知视图异常: %+v", saved)
	}
	if saved.WebhookMasked != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=****3456" || strings.Contains(saved.WebhookMasked, "test-key-123456") {
		t.Fatalf("Webhook 掩码异常: %q", saved.WebhookMasked)
	}
	raw, err := svc.Store.GetFormNotification(ctx, form.ID)
	if err != nil || raw.WebhookURL != testWebhookURL || raw.WecomSecret != "test-secret-123" {
		t.Fatalf("后端应保存完整配置供发送: %+v err=%v", raw, err)
	}

	// 空 URL/Secret 保持原值；启用成功后再次保存空白仍保留配置。
	saved, err = svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(true), WebhookURL: "   ", Secret: ""})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Enabled || !saved.HasWebhook || !saved.HasSecret || saved.MaskSensitive || !saved.HideLocation {
		t.Fatalf("空值应保持原配置与开关: %+v", saved)
	}
	raw, _ = svc.Store.GetFormNotification(ctx, form.ID)
	if raw.WebhookURL != testWebhookURL || raw.WecomSecret != "test-secret-123" {
		t.Fatalf("空值覆盖了原值: %+v", raw)
	}

	// 显式清除 Webhook 但保持启用应被拒绝且不改变已保存配置。
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(true), ClearWebhook: true}); err == nil {
		t.Fatal("启用状态清除 Webhook 应拒绝")
	}
	raw, _ = svc.Store.GetFormNotification(ctx, form.ID)
	if raw.WebhookURL != testWebhookURL || !raw.Enabled {
		t.Fatalf("失败保存不应改变原配置: %+v", raw)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{ClearSecret: true, Secret: "new-secret"}); err == nil {
		t.Fatal("同时设置并清除 Secret 应拒绝")
	}
	saved, err = svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled:      boolPtr(false),
		ClearWebhook: true,
		ClearSecret:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.HasWebhook || saved.HasSecret || saved.WebhookMasked != "" || saved.Enabled {
		t.Fatalf("清除标记未生效: %+v", saved)
	}
	raw, _ = svc.Store.GetFormNotification(ctx, form.ID)
	if raw.WebhookURL != "" || raw.WecomSecret != "" {
		t.Fatalf("清除后数据库仍有敏感配置: %+v", raw)
	}

	if _, err := svc.GetFormNotification(ctx, 999999); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在表单应返回 NotFound: %v", err)
	}
	if _, err := svc.SaveFormNotification(ctx, 999999, NotificationUpdate{}); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("不存在表单保存应返回 NotFound: %v", err)
	}
}

func TestFormNotificationTestMessage(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	_, svc, actor := newNotificationTestSetup(t, ts)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "测试通知表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TestFormNotification(ctx, form.ID); err == nil {
		t.Fatal("未保存 Webhook 时发送测试应拒绝")
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled: boolPtr(false), WebhookURL: testWebhookURL, Secret: "test-secret-123",
	}); err != nil {
		t.Fatal(err)
	}
	result, err := svc.TestFormNotification(ctx, form.ID)
	if err != nil || !result.OK || result.Message == "" {
		t.Fatalf("测试消息发送失败: result=%+v err=%v", result, err)
	}
	hits, bodies, queries := ts.snapshot()
	if hits != 1 || len(bodies) != 1 || !strings.Contains(bodies[0], "企业微信通知测试") {
		t.Fatalf("测试请求异常: hits=%d body=%v", hits, bodies)
	}
	if !strings.Contains(queries[0], "timestamp=") || !strings.Contains(queries[0], "sign=") {
		t.Fatalf("测试消息应带加签参数: %q", queries[0])
	}
	if strings.Contains(bodies[0], "test-secret-123") || strings.Contains(bodies[0], "http://") || strings.Contains(bodies[0], "https://") {
		t.Fatalf("测试消息不应包含凭证或公开链接: %s", bodies[0])
	}

	// 失败结果返回脱敏后的失败原因，不泄露完整 URL/Secret。
	ts.setFail(true)
	result, err = svc.TestFormNotification(ctx, form.ID)
	if err != nil || result.OK || result.Error == "" {
		t.Fatalf("测试失败结果异常: result=%+v err=%v", result, err)
	}
	for _, forbidden := range []string{"test-key-123456", "test-secret-123", "qyapi.weixin.qq.com"} {
		if strings.Contains(result.Error, forbidden) {
			t.Fatalf("失败原因泄露 %q: %s", forbidden, result.Error)
		}
	}
	if !strings.Contains(result.Error, "errcode=93000") {
		t.Fatalf("失败原因应包含 errcode: %s", result.Error)
	}
	var deliveryCountRows int
	if err := svc.Store.DB().QueryRow(`SELECT COUNT(1) FROM form_notification_deliveries`).Scan(&deliveryCountRows); err != nil || deliveryCountRows != 0 {
		t.Fatalf("测试消息不应写入提交发送记录: count=%d err=%v", deliveryCountRows, err)
	}
}

func TestSubmissionNotificationAsyncSuccessAndUpdateNoResend(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	notif, svc, actor := newNotificationTestSetup(t, ts)
	if notif.MaxAttempts != 3 {
		t.Fatalf("默认最大尝试次数应为 3: %d", notif.MaxAttempts)
	}
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "报名推送表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled: boolPtr(true), WebhookURL: testWebhookURL,
	}); err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID,
		Data: map[string]any{
			"name": "张三", "phone": "13800138000",
			"location": map[string]any{"lat": 31.230416, "lng": 121.473701, "source": "browser"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery := waitNotificationDelivery(t, svc, form.ID, created.Submission.ID, model.FormNotificationStatusSuccess)
	if delivery.Attempts != 1 || delivery.ResponseCode != 200 || delivery.LastError != "" {
		t.Fatalf("异步成功记录异常: %+v", delivery)
	}
	if count := deliveryCount(t, svc, created.Submission.ID); count != 1 {
		t.Fatalf("单次提交应只有一条发送记录: %d", count)
	}
	hits, bodies, _ := ts.snapshot()
	if hits != 1 {
		t.Fatalf("应只发送一次: %d", hits)
	}
	for _, want := range []string{"新提交通知", "报名推送表单", "张三", "138****8000", "定位信息"} {
		if !strings.Contains(bodies[0], want) {
			t.Fatalf("通知内容缺少 %q: %s", want, bodies[0])
		}
	}
	if strings.Contains(bodies[0], "13800138000") || strings.Contains(bodies[0], "editToken") {
		t.Fatalf("通知内容泄露敏感信息: %s", bodies[0])
	}

	// 修改提交不触发通知，不新增发送记录、不额外请求。
	if _, err := svc.UpdateSubmission(ctx, form.ID, created.Submission.ID, created.EditToken, map[string]any{
		"name": "李四", "phone": "13900139000",
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	hitsAfter, _, _ := ts.snapshot()
	if hitsAfter != 1 {
		t.Fatalf("修改提交不应重复发送通知: hits=%d", hitsAfter)
	}
	deliveryAfter, _ := svc.GetSubmissionNotification(ctx, form.ID, created.Submission.ID)
	if deliveryAfter.Attempts != 1 || deliveryCount(t, svc, created.Submission.ID) != 1 {
		t.Fatalf("修改提交不应改变发送记录: %+v", deliveryAfter)
	}
}

func TestSubmissionNotificationDisabledNotCreateRecord(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	_, svc, actor := newNotificationTestSetup(t, ts)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "关闭通知表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled: boolPtr(false), WebhookURL: testWebhookURL,
	}); err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "未启用"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	delivery, err := svc.GetSubmissionNotification(ctx, form.ID, created.Submission.ID)
	if err != nil || delivery != nil {
		t.Fatalf("关闭通知不应创建发送记录: delivery=%+v err=%v", delivery, err)
	}
	hits, _, _ := ts.snapshot()
	if hits != 0 {
		t.Fatalf("关闭通知不应请求企微: hits=%d", hits)
	}
	if _, err := svc.RetrySubmissionNotification(ctx, form.ID, created.Submission.ID); err == nil || !strings.Contains(err.Error(), "未找到通知发送记录") {
		t.Fatalf("无记录手动重试应返回清晰错误: %v", err)
	}
}

func TestSubmissionNotificationRetryBackoffAndReuseRecord(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	ts.setFail(true)
	_, svc, actor := newNotificationTestSetup(t, ts)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "重试通知表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{
		Enabled: boolPtr(true), WebhookURL: testWebhookURL, Secret: "test-secret-123",
	}); err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "失败重试"}})
	if err != nil {
		t.Fatal(err)
	}
	delivery := waitNotificationDelivery(t, svc, form.ID, created.Submission.ID, model.FormNotificationStatusFailed)
	if delivery.Attempts != 3 || delivery.ResponseCode != 200 || !strings.Contains(delivery.LastError, "errcode=93000") {
		t.Fatalf("初始失败记录异常: %+v", delivery)
	}
	for _, forbidden := range []string{"test-key-123456", "test-secret-123", "qyapi.weixin.qq.com"} {
		if strings.Contains(delivery.LastError, forbidden) {
			t.Fatalf("lastError 泄露 %q: %s", forbidden, delivery.LastError)
		}
	}
	hits, _, _ := ts.snapshot()
	if hits != 3 {
		t.Fatalf("初始应发送 1 次并重试 2 次共 3 次: %d", hits)
	}
	if count := deliveryCount(t, svc, created.Submission.ID); count != 1 {
		t.Fatalf("失败重试不应创建多条记录: %d", count)
	}

	// 恢复成功后手动重试复用同一记录，attempts+1。
	ts.setFail(false)
	retried, err := svc.RetrySubmissionNotification(ctx, form.ID, created.Submission.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID != delivery.ID || retried.Status != model.FormNotificationStatusSuccess || retried.Attempts != 4 || retried.LastError != "" {
		t.Fatalf("手动重试记录异常: %+v (原 ID=%d)", retried, delivery.ID)
	}
	hitsAfterRetry, _, _ := ts.snapshot()
	if hitsAfterRetry != 4 {
		t.Fatalf("手动重试应只新增一次请求: hits=%d", hitsAfterRetry)
	}
	if _, err := svc.RetrySubmissionNotification(ctx, form.ID, created.Submission.ID); err == nil {
		t.Fatal("已成功记录再次重试应拒绝")
	}
	if hitsAfter, _, _ := ts.snapshot(); hitsAfter != 4 {
		t.Fatalf("已成功记录重试不应发起请求: %d", hitsAfter)
	}

	// 通知配置被关闭后手动重试失败记录应拒绝。
	created2, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "另一条"}})
	if err != nil {
		t.Fatal(err)
	}
	// 等第二条也成功后关闭通知。
	waitNotificationDelivery(t, svc, form.ID, created2.Submission.ID, model.FormNotificationStatusSuccess)
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	// 直接插入一个失败记录以验证关闭通知后的重试拒绝，不影响正常提交路径。
	sub3, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "关闭后重试"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.DB().Exec(`INSERT INTO form_notification_deliveries
		(form_id, submission_id, status, attempts, last_error, response_code, created_at, updated_at)
		VALUES (?, ?, 'failed', 3, '旧错误', 500, 1, 1)`, form.ID, sub3.Submission.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RetrySubmissionNotification(ctx, form.ID, sub3.Submission.ID); err == nil || !strings.Contains(err.Error(), "未启用或未配置") {
		t.Fatalf("关闭通知后重试应返回清晰错误: %v", err)
	}
}

func TestSubmissionNotificationQueueFullMarksFailed(t *testing.T) {
	ctx := context.Background()
	svc, st, actor := newFormServiceForTest(t)
	// 手工构造容量为 1 且无 worker 的服务，验证队列满时非阻塞落库失败记录。
	notif := &NotificationService{
		Store:  st,
		Sender: NewWecomSender(nil),
		Queue:  make(chan notificationJob, 1),
	}
	svc.SetNotificationService(notif)
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "队列表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(true), WebhookURL: testWebhookURL}); err != nil {
		t.Fatal(err)
	}
	sub1, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "一"}})
	if err != nil {
		t.Fatal(err)
	}
	sub2, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "二"}})
	if err != nil {
		t.Fatal(err)
	}
	d1, _ := svc.GetSubmissionNotification(ctx, form.ID, sub1.Submission.ID)
	if d1 == nil || d1.Status != model.FormNotificationStatusPending {
		t.Fatalf("第一条应入队等待: %+v", d1)
	}
	d2, _ := svc.GetSubmissionNotification(ctx, form.ID, sub2.Submission.ID)
	if d2 == nil || d2.Status != model.FormNotificationStatusFailed || !strings.Contains(d2.LastError, "队列已满") {
		t.Fatalf("队列满时第二条应记录失败: %+v", d2)
	}
	// 清理队列中未消费任务避免 goroutine 泄露（该测试未启动 worker）。
	<-notif.Queue
}

func TestNotificationServiceShutdownDrainsQueue(t *testing.T) {
	ctx := context.Background()
	ts := newWecomTestServer(t)
	ts.mu.Lock()
	ts.delay = 20 * time.Millisecond
	ts.mu.Unlock()
	notif, svc, actor := newNotificationTestSetup(t, ts)
	notif.MaxAttempts = 1
	schema := notificationTestSchema()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "关闭排空表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveFormNotification(ctx, form.ID, NotificationUpdate{Enabled: boolPtr(true), WebhookURL: testWebhookURL}); err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "排空"}})
	if err != nil {
		t.Fatal(err)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := notif.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("优雅关闭超时: %v", err)
	}
	// Shutdown 返回后已入队任务必须处理完成并落库成功。
	delivery, err := svc.GetSubmissionNotification(ctx, form.ID, created.Submission.ID)
	if err != nil || delivery == nil || delivery.Status != model.FormNotificationStatusSuccess || delivery.Attempts != 1 {
		t.Fatalf("关闭后通知未完成落库: %+v err=%v", delivery, err)
	}
	hits, _, _ := ts.snapshot()
	if hits != 1 {
		t.Fatalf("关闭排空应发送一次: %d", hits)
	}
}
