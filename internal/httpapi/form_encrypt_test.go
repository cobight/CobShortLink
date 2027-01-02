package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func httpRawValue(t *testing.T, e *env, query string, args ...any) string {
	t.Helper()
	var v string
	if err := e.store.DB().QueryRow(query, args...).Scan(&v); err != nil {
		t.Fatalf("查询原始数据库值失败: %v", err)
	}
	return v
}

func assertHTTPEncrypted(t *testing.T, label, raw string, forbidden ...string) {
	t.Helper()
	if !strings.HasPrefix(raw, "enc:v1:") {
		t.Fatalf("%s 落库应为 enc:v1 密文: %q", label, raw)
	}
	for _, item := range forbidden {
		if item != "" && strings.Contains(raw, item) {
			t.Fatalf("%s 密文泄露明文 %q: %q", label, item, raw)
		}
	}
}

// TestEncryptedFormDataSearchXLSXNotificationAndSettings 验证 API 全链路下敏感数据落库为密文，
// 同时名称/描述/提交数据关键字搜索、XLSX 导出、密码、通知配置与全局设置功能保持正常。
func TestEncryptedFormDataSearchXLSXNotificationAndSettings(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	tplName := "加密搜索模板甲"
	tplDesc := "加密模板秘密描述乙"
	tpl := e.createHTTPTemplate(t, tplName, httpFormSchema())
	tplID := int64(tpl["id"].(float64))
	e.adminJSON(t, http.MethodPatch, "/api/v1/form-templates/"+itoa64(tplID), map[string]any{
		"description": tplDesc, "changeNote": "加密版本说明丙", "baseVersion": 1,
	}, http.StatusOK)

	// 模板与版本表原始列均为密文。
	assertHTTPEncrypted(t, "form_templates.name",
		httpRawValue(t, e, `SELECT name FROM form_templates WHERE id = ?`, tplID), tplName)
	assertHTTPEncrypted(t, "form_templates.description",
		httpRawValue(t, e, `SELECT description FROM form_templates WHERE id = ?`, tplID), tplDesc)
	assertHTTPEncrypted(t, "form_templates.fields_json",
		httpRawValue(t, e, `SELECT fields_json FROM form_templates WHERE id = ?`, tplID), "姓名")
	for _, col := range []string{"name", "description", "fields_json", "settings_json", "change_note"} {
		var raw string
		if err := e.store.DB().QueryRow(`SELECT `+col+` FROM form_template_versions WHERE template_id = ? ORDER BY version DESC LIMIT 1`, tplID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		assertHTTPEncrypted(t, "form_template_versions."+col, raw, tplName, tplDesc, "加密版本说明丙", "提交")
	}

	formName := "加密搜索表单丁"
	formDesc := "加密表单秘密描述戊"
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": formName, "description": formDesc, "schema": httpFormSchema(),
		"status": 1, "password": "secret123",
	})
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	assertHTTPEncrypted(t, "forms.name",
		httpRawValue(t, e, `SELECT name FROM forms WHERE id = ?`, formID), formName)
	assertHTTPEncrypted(t, "forms.description",
		httpRawValue(t, e, `SELECT description FROM forms WHERE id = ?`, formID), formDesc)
	assertHTTPEncrypted(t, "forms.fields_json",
		httpRawValue(t, e, `SELECT fields_json FROM forms WHERE id = ?`, formID), "姓名")
	passwordRaw := httpRawValue(t, e, `SELECT password_hash FROM forms WHERE id = ?`, formID)
	assertHTTPEncrypted(t, "forms.password_hash", passwordRaw, "secret123", "$2a$", "$2b$")

	// 公开页通过密码校验并提交含手机号与名称的数据。
	client := e.publicClient()
	e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/verify-password", map[string]any{"password": "secret123"}, true, nil, http.StatusOK)
	_, _, _ = e.publicCall(t, client, http.MethodPost, "/api/v1/public/forms/"+publicID+"/submissions", map[string]any{
		"data": map[string]any{"name": "提交搜索关键字己", "phone": "13912345678"},
	}, true, nil, http.StatusCreated)
	var subID int64
	if err := e.store.DB().QueryRow(`SELECT id FROM form_submissions WHERE form_id = ?`, formID).Scan(&subID); err != nil {
		t.Fatal(err)
	}
	assertHTTPEncrypted(t, "form_submissions.schema_json",
		httpRawValue(t, e, `SELECT schema_json FROM form_submissions WHERE id = ?`, subID), "姓名")
	assertHTTPEncrypted(t, "form_submissions.data_json",
		httpRawValue(t, e, `SELECT data_json FROM form_submissions WHERE id = ?`, subID), "提交搜索关键字己", "13912345678")
	for _, col := range []string{"ip", "ua"} {
		raw := httpRawValue(t, e, `SELECT `+col+` FROM form_submissions WHERE id = ?`, subID)
		if raw != "" {
			assertHTTPEncrypted(t, "form_submissions."+col, raw)
		}
	}

	// 关键字搜索：模板名称/描述、表单名称/描述、提交数据内容均可用。
	list, _ := e.adminJSON(t, http.MethodGet, "/api/v1/form-templates?keyword="+tplName, nil, http.StatusOK)
	if list["total"].(float64) != 1 || list["items"].([]any)[0].(map[string]any)["name"] != tplName {
		t.Fatalf("模板名称关键字搜索异常: %v", list)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/form-templates?keyword="+tplDesc, nil, http.StatusOK)
	if list["total"].(float64) != 1 {
		t.Fatalf("模板描述关键字搜索异常: %v", list)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/forms?keyword="+formName, nil, http.StatusOK)
	if list["total"].(float64) != 1 || list["items"].([]any)[0].(map[string]any)["name"] != formName {
		t.Fatalf("表单名称关键字搜索异常: %v", list)
	}
	list, _ = e.adminJSON(t, http.MethodGet, "/api/v1/forms?keyword="+formDesc, nil, http.StatusOK)
	if list["total"].(float64) != 1 {
		t.Fatalf("表单描述关键字搜索异常: %v", list)
	}
	for _, kw := range []string{"提交搜索关键字己", "13912345678"} {
		subs, _ := e.adminJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions?keyword=%s&page=1&pageSize=10", formID, kw), nil, http.StatusOK)
		if subs["total"].(float64) != 1 || len(subs["items"].([]any)) != 1 {
			t.Fatalf("提交数据关键字 %q 搜索异常: %v", kw, subs)
		}
		item := subs["items"].([]any)[0].(map[string]any)
		data := item["data"].(map[string]any)
		if data["name"] != "提交搜索关键字己" || data["phone"] != "13912345678" {
			t.Fatalf("提交记录解密值异常: %v", data)
		}
	}
	subs, _ := e.adminJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions?keyword=not-exists-xyz&page=1&pageSize=10", formID), nil, http.StatusOK)
	if subs["total"].(float64) != 0 || len(subs["items"].([]any)) != 0 {
		t.Fatalf("无匹配提交搜索异常: %v", subs)
	}

	// XLSX 导出使用解密后的表单名与提交数据。
	exportReq := e.req(http.MethodGet, fmt.Sprintf("/api/v1/forms/%d/submissions/export.xlsx", formID), nil, false)
	exportResp := e.do(t, exportReq)
	exportBody, err := io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if exportResp.StatusCode != http.StatusOK {
		t.Fatalf("XLSX 导出状态异常: %d %s", exportResp.StatusCode, exportBody)
	}
	if !strings.Contains(exportResp.Header.Get("Content-Disposition"), "%E5%8A%A0%E5%AF%86") && !strings.Contains(exportResp.Header.Get("Content-Disposition"), "form-") {
		t.Fatalf("导出文件名头异常: %s", exportResp.Header.Get("Content-Disposition"))
	}
	book, err := excelize.OpenReader(bytes.NewReader(exportBody))
	if err != nil {
		t.Fatalf("解析导出 XLSX 失败: %v", err)
	}
	defer book.Close()
	rows, err := book.GetRows("提交记录")
	if err != nil {
		t.Fatal(err)
	}
	foundPhone := false
	for _, row := range rows {
		for _, cell := range row {
			if cell == "13912345678" || cell == "提交搜索关键字己" {
				foundPhone = true
			}
		}
	}
	if !foundPhone {
		t.Fatalf("XLSX 导出未包含解密后的提交数据: %v", rows)
	}

	// 通知配置 Webhook/Secret 落库为密文，接口仍可读取并返回掩码。
	notifWebhook := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=encrypt-key-123456"
	notifSecret := "encrypt-secret-value"
	notifPath := "/api/v1/forms/" + itoa64(formID) + "/notification"
	_, _, rawNotifResp := e.adminCall(t, http.MethodPut, notifPath, map[string]any{
		"enabled": false, "webhookUrl": notifWebhook, "secret": notifSecret,
	}, true, http.StatusOK)
	assertNoSecretFields(t, rawNotifResp, "encrypt-key-123456", notifSecret)
	assertHTTPEncrypted(t, "form_notifications.wecom_webhook_url",
		httpRawValue(t, e, `SELECT wecom_webhook_url FROM form_notifications WHERE form_id = ?`, formID), "encrypt-key-123456")
	assertHTTPEncrypted(t, "form_notifications.wecom_secret",
		httpRawValue(t, e, `SELECT wecom_secret FROM form_notifications WHERE form_id = ?`, formID), notifSecret)
	_, notifView, _ := e.adminCall(t, http.MethodGet, notifPath, nil, false, http.StatusOK)
	if notifView["notification"].(map[string]any)["hasWebhook"] != true || notifView["notification"].(map[string]any)["hasSecret"] != true {
		t.Fatalf("通知配置读取异常: %v", notifView)
	}

	// 全局高德/S3 配置全部值列落库为密文。
	amapKey := "http-amap-key-encrypt-123"
	amapCode := "http-amap-secret-encrypt-456"
	s3Secret := "http-s3-secret-encrypt-789"
	_, _, _ = e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"amapJsApiKey": amapKey, "amapSecurityJsCode": amapCode,
		"s3Endpoint": "https://s3.example.com", "s3Region": "us-east-1",
		"s3Bucket": "encrypt-bucket", "s3AccessKeyId": "AKIA-ENCRYPT-123", "s3SecretAccessKey": s3Secret,
	}, true, http.StatusOK)
	cols := []string{
		"amap_js_api_key", "amap_security_js_code", "s3_endpoint", "s3_region", "s3_bucket",
		"s3_access_key_id", "s3_secret_access_key",
	}
	for _, col := range cols {
		raw := httpRawValue(t, e, `SELECT `+col+` FROM app_settings WHERE id = 1`)
		assertHTTPEncrypted(t, "app_settings."+col, raw, amapKey, amapCode, s3Secret, "s3.example.com", "encrypt-bucket")
	}
	plain, err := e.store.GetAppSettings(ctx)
	if err != nil || plain.AmapJSAPIKey != amapKey || plain.AmapSecurityJSCode != amapCode || plain.S3SecretAccessKey != s3Secret {
		t.Fatalf("全局配置解密读取异常: %+v err=%v", plain, err)
	}
}
