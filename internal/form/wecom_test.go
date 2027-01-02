package form

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
)

type capturedWecomRequest struct {
	Method      string
	Host        string
	Path        string
	RawQuery    string
	ContentType string
	Body        []byte
}

// rewriteTransport 仅用于测试：保留原始 qyapi.weixin.qq.com URL 校验，把请求转发到本地 httptest。
type rewriteTransport struct {
	mu       sync.Mutex
	base     http.RoundTripper
	target   *url.URL
	requests []capturedWecomRequest
}

func newRewriteTransport(t *testing.T, server *httptest.Server) *rewriteTransport {
	t.Helper()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &rewriteTransport{base: server.Client().Transport, target: u}
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	rt.mu.Lock()
	rt.requests = append(rt.requests, capturedWecomRequest{
		Method:      req.Method,
		Host:        req.URL.Host,
		Path:        req.URL.Path,
		RawQuery:    req.URL.RawQuery,
		ContentType: req.Header.Get("Content-Type"),
		Body:        append([]byte(nil), body...),
	})
	rt.mu.Unlock()
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	clone.Host = rt.target.Host
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.ContentLength = int64(len(body))
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func (rt *rewriteTransport) captured() []capturedWecomRequest {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make([]capturedWecomRequest, len(rt.requests))
	copy(out, rt.requests)
	return out
}

func TestValidateWecomWebhookURLAndMask(t *testing.T) {
	valid := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456"
	got, err := ValidateWecomWebhookURL("  " + valid + "  ")
	if err != nil || got != valid {
		t.Fatalf("合法 Webhook 应通过: got=%q err=%v", got, err)
	}
	bad := []string{
		"",
		"http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456",
		"https://evil.example/cgi-bin/webhook/send?key=test-key-123456",
		"https://qyapi.weixin.qq.com.evil.example/cgi-bin/webhook/send?key=test-key-123456",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/upload?key=test-key-123456",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456&debug=1",
		"https://user:pass@qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456",
		"https://qyapi.weixin.qq.com:8443/cgi-bin/webhook/send?key=test-key-123456",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456#frag",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + strings.Repeat("a", 300),
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=" + strings.Repeat("a", 460),
	}
	for _, raw := range bad {
		if _, err := ValidateWecomWebhookURL(raw); err == nil {
			t.Fatalf("非法 Webhook 应拒绝: %q", raw)
		} else if strings.Contains(err.Error(), "test-key-123456") || strings.Contains(err.Error(), "pass") {
			t.Fatalf("错误信息泄露敏感配置: %v", err)
		}
	}
	masked := MaskWecomWebhookURL(valid)
	if masked != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=****3456" {
		t.Fatalf("Webhook 掩码异常: %q", masked)
	}
	if strings.Contains(masked, "test-key") || !strings.Contains(masked, "****") {
		t.Fatalf("Webhook 掩码不应泄露完整 key: %q", masked)
	}
	if MaskWecomWebhookURL("") != "" {
		t.Fatal("空 Webhook 掩码应为空")
	}
	if MaskWecomWebhookURL("not-a-url") != "****" {
		t.Fatalf("非法 URL 掩码应固定为 ****: %q", MaskWecomWebhookURL("not-a-url"))
	}
}

func TestValidateWecomSecret(t *testing.T) {
	if v, err := ValidateWecomSecret("  "); err != nil || v != "" {
		t.Fatalf("空 Secret 应允许且表示不加签: %q %v", v, err)
	}
	if v, err := ValidateWecomSecret(" abc+123/="); err != nil || v != "abc+123/=" {
		t.Fatalf("合法 Secret 异常: %q %v", v, err)
	}
	for _, bad := range []string{"abc def", "abc\n123", strings.Repeat("x", MaxWecomSecretLength+1)} {
		if _, err := ValidateWecomSecret(bad); err == nil {
			t.Fatalf("非法 Secret 应拒绝: %q", bad)
		}
	}
}

func TestWecomSignatureVectorAndSignedURL(t *testing.T) {
	const timestamp int64 = 1700000000000
	const secret = "test-secret-123"
	const wantSign = "wZ7y3d63egNuxxobkwJGnqpm2R6ixdh7+HrMXU2Ik+U="
	if got := WecomSignature(timestamp, secret); got != wantSign {
		t.Fatalf("加签结果=%q want=%q", got, wantSign)
	}
	raw := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456"
	signed, err := BuildWecomSignedURL(raw, secret, time.UnixMilli(timestamp))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("timestamp") != "1700000000000" || q.Get("sign") != wantSign || q.Get("key") != "test-key-123456" {
		t.Fatalf("签名 URL 参数异常: %s", signed)
	}
	if !strings.Contains(signed, "sign=wZ7y3d63egNuxxobkwJGnqpm2R6ixdh7%2BHrMXU2Ik%2BU%3D") {
		t.Fatalf("签名参数应按官方算法 URL 编码: %s", signed)
	}
	unsigned, err := BuildWecomSignedURL(raw, "", time.UnixMilli(timestamp))
	if err != nil || unsigned != raw {
		t.Fatalf("未设置 Secret 不应加签: %q err=%v", unsigned, err)
	}
}

func TestWecomSenderSuccessAndSignature(t *testing.T) {
	mode := "success"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if mode == "error" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"errcode":93000,"errmsg":"invalid webhook url key=test-key-123456 test-secret-123"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer server.Close()
	transport := newRewriteTransport(t, server)
	client := &http.Client{Transport: transport}
	sender := NewWecomSender(client)
	sender.Timeout = time.Second
	raw := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456"
	at := time.UnixMilli(1700000000000)

	res, err := sender.Send(context.Background(), raw, "test-secret-123", "### 测试消息\n> 内容", at)
	if err != nil || res.ResponseCode != 200 || res.ErrCode != 0 {
		t.Fatalf("发送成功失败: res=%+v err=%v", res, err)
	}
	reqs := transport.captured()
	if len(reqs) != 1 || reqs[0].Method != http.MethodPost || reqs[0].Host != WecomWebhookHost || reqs[0].Path != WecomWebhookPath {
		t.Fatalf("请求目标异常: %+v", reqs)
	}
	q, _ := url.ParseQuery(reqs[0].RawQuery)
	if q.Get("timestamp") != "1700000000000" || q.Get("sign") != WecomSignature(1700000000000, "test-secret-123") {
		t.Fatalf("请求加签参数异常: %q", reqs[0].RawQuery)
	}
	if !strings.Contains(reqs[0].ContentType, "application/json") {
		t.Fatalf("Content-Type 异常: %q", reqs[0].ContentType)
	}
	var payload struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Content string `json:"content"`
		} `json:"markdown"`
	}
	if err := json.Unmarshal(reqs[0].Body, &payload); err != nil || payload.MsgType != "markdown" || payload.Markdown.Content != "### 测试消息\n> 内容" {
		t.Fatalf("请求体异常: %s err=%v", reqs[0].Body, err)
	}

	// 不带 secret 时不应出现 timestamp/sign。
	res, err = sender.Send(context.Background(), raw, "", "无签名消息", at)
	if err != nil || res.ResponseCode != 200 {
		t.Fatalf("无签名发送失败: %+v %v", res, err)
	}
	reqs = transport.captured()
	q, _ = url.ParseQuery(reqs[1].RawQuery)
	if q.Has("timestamp") || q.Has("sign") || q.Get("key") != "test-key-123456" {
		t.Fatalf("无签名请求不应附加签名参数: %q", reqs[1].RawQuery)
	}

	// 企业微信业务错误：错误信息脱敏，不泄露 URL/key/secret。
	mode = "error"
	res, err = sender.Send(context.Background(), raw, "test-secret-123", "失败消息", at)
	if err == nil {
		t.Fatalf("errcode 非 0 应失败: %+v", res)
	}
	for _, forbidden := range []string{"test-key-123456", "test-secret-123", "qyapi.weixin.qq.com"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("错误信息泄露 %q: %v", forbidden, err)
		}
	}
	if !strings.Contains(err.Error(), "errcode=93000") {
		t.Fatalf("错误信息应包含 errcode: %v", err)
	}
}

func TestWecomSenderRejectsSSRFRedirectAndSanitizesNetworkError(t *testing.T) {
	// 非企业微信域名在发送前直接拒绝，不发起任何请求。
	transport := &rewriteTransport{}
	sender := NewWecomSender(&http.Client{Transport: transport})
	if _, err := sender.Send(context.Background(), "https://evil.example/cgi-bin/webhook/send?key=test-key-123456", "", "x", time.Now()); err == nil {
		t.Fatal("非企微域名应被拒绝")
	}
	if len(transport.captured()) != 0 {
		t.Fatal("非法目标不应发起 HTTP 请求")
	}

	// 3xx 不跟随，防止通过重定向绕过域名校验。
	redirectHits := 0
	var redirectServer *httptest.Server
	redirectServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectHits++
		http.Redirect(w, r, redirectServer.URL+"/evil", http.StatusFound)
	}))
	defer redirectServer.Close()
	redirectTransport := newRewriteTransport(t, redirectServer)
	redirectSender := NewWecomSender(&http.Client{Transport: redirectTransport})
	raw := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456"
	if _, err := redirectSender.Send(context.Background(), raw, "", "x", time.Now()); err == nil {
		t.Fatal("3xx 重定向应视为失败")
	}
	if redirectHits != 1 || len(redirectTransport.captured()) != 1 {
		t.Fatalf("不应跟随重定向: hits=%d requests=%d", redirectHits, len(redirectTransport.captured()))
	}

	// 网络错误对象可能包含完整 URL，发送器错误必须脱敏。
	netSender := NewWecomSender(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(`Post "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456": connection refused test-secret-123`)
	})})
	_, err := netSender.Send(context.Background(), raw, "test-secret-123", "x", time.Now())
	if err == nil {
		t.Fatal("网络错误应返回失败")
	}
	for _, forbidden := range []string{"test-key-123456", "test-secret-123", "qyapi.weixin.qq.com"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("网络错误泄露 %q: %v", forbidden, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestWecomSenderTimeoutAndMarkdownTruncation(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer server.Close()
	sender := NewWecomSender(&http.Client{Transport: newRewriteTransport(t, server)})
	sender.Timeout = 30 * time.Millisecond
	_, err := sender.Send(context.Background(), "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key-123456", "", "x", time.Now())
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("慢请求应超时: %v", err)
	}

	content := "### 标题\n" + strings.Repeat("- 字段内容很长", 2000)
	truncated := TruncateWecomMarkdown(content)
	if len(truncated) > WecomMarkdownMaxBytes || !utf8.ValidString(truncated) {
		t.Fatalf("截断后超限或 UTF-8 非法: len=%d valid=%v", len(truncated), utf8.ValidString(truncated))
	}
	if !strings.HasSuffix(truncated, wecomTruncatedSuffix) {
		t.Fatalf("截断后缺少后台查看提示: %q", truncated[len(truncated)-100:])
	}
	short := "### 短消息"
	if TruncateWecomMarkdown(short) != short {
		t.Fatal("短消息不应被修改")
	}
}

func TestBuildSubmissionMarkdownMappingMaskingAndHideLocation(t *testing.T) {
	schema := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名"},
			{"type": "input", "field": "phone", "title": "手机号"},
			{"type": "input", "field": "id_card", "title": "身份证号"},
			{"type": "select", "field": "city", "title": "城市", "options": []any{
				map[string]any{"label": "北京", "value": "bj"},
				map[string]any{"label": "上海", "value": "sh"},
			}},
			{"type": "checkbox", "field": "hobby", "title": "爱好", "options": []any{
				map[string]any{"label": "阅读", "value": "read"},
				map[string]any{"label": "运动", "value": "sport"},
			}},
			{"type": "switch", "field": "agree", "title": "同意条款"},
			{"type": "switch", "field": "notice", "title": "通知开关", "props": map[string]any{"activeText": "同意", "inactiveText": "拒绝"}},
			{"type": "hidden_location", "field": "location", "title": "定位信息", "props": map[string]any{"precision": 6}},
		},
		Settings: map[string]any{"fieldPresets": map[string]any{"phone": "phone", "id_card": "id_card"}},
	}
	sub := &model.FormSubmission{
		ID:        88,
		CreatedAt: 1700000000,
		Schema:    schema,
		Data: map[string]any{
			"name":     "张三",
			"phone":    "13800138000",
			"id_card":  "110101199003071234",
			"city":     "sh",
			"hobby":    []any{"read", "sport"},
			"agree":    true,
			"notice":   false,
			"location": map[string]any{"lat": 31.230416, "lng": 121.473701, "accuracy": 10.5, "source": "browser"},
		},
	}
	cfg := &model.FormNotificationConfig{Enabled: true, MaskSensitive: true, HideLocation: false}
	msg := BuildSubmissionMarkdown("报名表单", sub, cfg)
	for _, want := range []string{
		"### 新提交通知",
		"> 表单：报名表单",
		"> 提交时间：2023-11-15 06:13:20",
		"> 提交记录：#88",
		"- **姓名**：张三",
		"- **手机号**：138****8000",
		"- **身份证号**：110***********1234",
		"- **城市**：上海",
		"- **爱好**：阅读、运动",
		"- **同意条款**：是",
		"- **通知开关**：拒绝",
		"- **定位信息**：纬度 31.230416, 经度 121.473701（±10.5 米） · 浏览器定位",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("通知内容缺少 %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "13800138000") || strings.Contains(msg, "110101199003071234") || strings.Contains(msg, "editToken") {
		t.Fatalf("通知内容泄露原始敏感值: %s", msg)
	}

	// 关闭脱敏后展示原值，但仍不得出现公开访问链接或凭证字段。
	cfg.MaskSensitive = false
	rawMsg := BuildSubmissionMarkdown("报名表单", sub, cfg)
	if !strings.Contains(rawMsg, "13800138000") || !strings.Contains(rawMsg, "110101199003071234") {
		t.Fatalf("关闭脱敏应展示原始值: %s", rawMsg)
	}
	if strings.Contains(rawMsg, "http://") || strings.Contains(rawMsg, "https://") {
		t.Fatalf("通知不应包含公开链接: %s", rawMsg)
	}

	// 隐藏定位后不显示坐标与降级状态（包括降级定位对象）。
	cfg.MaskSensitive = true
	cfg.HideLocation = true
	hiddenMsg := BuildSubmissionMarkdown("报名表单", sub, cfg)
	if strings.Contains(hiddenMsg, "定位信息") || strings.Contains(hiddenMsg, "纬度") || strings.Contains(hiddenMsg, "浏览器定位") {
		t.Fatalf("hide_location 开启后不应显示定位: %s", hiddenMsg)
	}
	sub.Data["location"] = map[string]any{"source": "denied"}
	degradedMsg := BuildSubmissionMarkdown("报名表单", sub, cfg)
	if strings.Contains(degradedMsg, "用户拒绝定位") {
		t.Fatalf("hide_location 开启后不应显示定位降级: %s", degradedMsg)
	}
	cfg.HideLocation = false
	degradedMsg = BuildSubmissionMarkdown("报名表单", sub, cfg)
	if !strings.Contains(degradedMsg, "用户拒绝定位（降级）") {
		t.Fatalf("定位降级状态应展示: %s", degradedMsg)
	}

	// 超长内容截断并提示后台查看。
	sub.Data["name"] = strings.Repeat("长内容", 1500)
	truncated := BuildSubmissionMarkdown("报名表单", sub, cfg)
	if len(truncated) > WecomMarkdownMaxBytes || !strings.HasSuffix(truncated, wecomTruncatedSuffix) {
		t.Fatalf("超长通知未安全截断: len=%d", len(truncated))
	}
}

func TestBuildTestNotificationMarkdown(t *testing.T) {
	msg := BuildTestNotificationMarkdown("测试<form>", time.Unix(1700000000, 0))
	if !strings.Contains(msg, "企业微信通知测试") || !strings.Contains(msg, "测试<form>") || !strings.Contains(msg, "2023-11-15 06:13:20") {
		t.Fatalf("测试消息异常: %s", msg)
	}
	if strings.Contains(msg, "http://") || strings.Contains(msg, "https://") {
		t.Fatalf("测试消息不应包含链接: %s", msg)
	}
	if len(msg) > WecomMarkdownMaxBytes {
		t.Fatal("测试消息超长")
	}
}
