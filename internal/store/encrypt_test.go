package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/datacrypt"
	"github.com/cobight/CobShortLink/internal/model"
)

func newCryptoKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0xa0 + i)
	}
	return base64.StdEncoding.EncodeToString(key)
}

// legacyFixture 保存旧库明文测试数据与敏感标记。
type legacyFixture struct {
	templateID   int64
	versionRowID int64
	formID       int64
	submissionID int64
	deliveryID   int64
	logID        int64
	markers      []string
}

const (
	markTemplateName     = "敏感模板名称MARKER01"
	markTemplateDesc     = "敏感模板描述MARKER02"
	markTemplateFields   = "秘密字段标题MARKER03"
	markVersionName      = "敏感版本名称MARKER04"
	markVersionDesc      = "敏感版本描述MARKER05"
	markVersionFields    = "秘密版本字段MARKER06"
	markVersionSettings  = "秘密版本设置MARKER07"
	markVersionNote      = "秘密版本说明MARKER08"
	markFormName         = "敏感表单名称MARKER09"
	markFormDesc         = "敏感表单描述MARKER10"
	markFormFields       = "表单字段规则MARKER11"
	markFormPasswordHash = "bcrypt哈希MARKER12"
	markSubSchema        = "提交结构快照MARKER13"
	markSubData          = "13800138000"
	markSubDataName      = "张三提交MARKER14"
	markSubIP            = "203.0.113.77"
	markSubUA            = "Mozilla-敏感UA-MARKER15"
	markSubLocation      = "位置验证坐标MARKER16"
	markWebhook          = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=webhook-MARKER17"
	markSecret           = "wecom-secret-MARKER18"
	markLastError        = "发送失败含URL-MARKER19"
	markAmapKey          = "amap-key-MARKER20"
	markAmapCode         = "amap-security-MARKER21"
	markS3Endpoint       = "https://s3-marker22.example.com"
	markS3Region         = "region-marker23"
	markS3Bucket         = "bucket-marker24"
	markS3Access         = "AKIA-MARKER25"
	markS3Secret         = "s3-secret-MARKER26"
	markS3Prefix         = "prefix-marker27"
	markS3Public         = "https://cdn-marker28.example.com"
	markLogActor         = "日志操作人MARKER29"
	markLogSummary       = "日志摘要MARKER30"
	markLogDetail        = "日志明细MARKER31"
)

// createLegacyPlaintextDB 构造已执行最新迁移且包含明文敏感数据的旧库（含提交操作日志明文）。
func createLegacyPlaintextDB(t *testing.T, path string) legacyFixture {
	t.Helper()
	raw := openRawDB(t, path)
	fx := legacyFixture{}
	fx.markers = []string{
		markTemplateName, markTemplateDesc, markTemplateFields,
		markVersionName, markVersionDesc, markVersionFields, markVersionSettings, markVersionNote,
		markFormName, markFormDesc, markFormFields, markFormPasswordHash,
		markSubSchema, markSubData, markSubDataName, markSubIP, markSubUA, markSubLocation,
		markWebhook, markSecret, markLastError,
		markAmapKey, markAmapCode, markS3Endpoint, markS3Region, markS3Bucket,
		markS3Access, markS3Secret, markS3Prefix, markS3Public,
		markLogActor, markLogSummary, markLogDetail,
	}
	ctx := context.Background()
	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	st := &Store{db: raw}
	if err := st.applyMigrations(ctx, all); err != nil {
		t.Fatalf("应用基础迁移失败: %v", err)
	}
	// 旧库不存在新建的 app_settings 敏感值，这里写入全部配置明文。
	if _, err := raw.Exec(`UPDATE app_settings SET
		amap_js_api_key = ?, amap_security_js_code = ?,
		s3_endpoint = ?, s3_region = ?, s3_bucket = ?,
		s3_access_key_id = ?, s3_secret_access_key = ?,
		s3_path_prefix = ?, s3_public_base_url = ?, updated_at = 1700000000
		WHERE id = 1`,
		markAmapKey, markAmapCode, markS3Endpoint, markS3Region, markS3Bucket,
		markS3Access, markS3Secret, markS3Prefix, markS3Public); err != nil {
		t.Fatal(err)
	}
	fieldsJSON := `{"version":1,"rules":[{"type":"input","field":"name","title":"` + markTemplateFields + `"}],"settings":{"submitText":"提交"}}`
	res, err := raw.Exec(`INSERT INTO form_templates
		(name, description, fields_json, status, version, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, 1, 1, NULL, NULL, 1700000000, 1700000100)`,
		markTemplateName, markTemplateDesc, fieldsJSON)
	if err != nil {
		t.Fatal(err)
	}
	fx.templateID, _ = res.LastInsertId()
	versionFields := `{"version":1,"rules":[{"type":"input","field":"name","title":"` + markVersionFields + `"}],"settings":{"theme":"` + markVersionSettings + `"}}`
	vres, err := raw.Exec(`INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_at)
		VALUES (?, 1, ?, ?, ?, ?, 1, ?, 1700000000)`,
		fx.templateID, markVersionName, markVersionDesc, versionFields,
		`{"theme":"`+markVersionSettings+`"}`, markVersionNote)
	if err != nil {
		t.Fatal(err)
	}
	fx.versionRowID, _ = vres.LastInsertId()
	formFields := `{"version":1,"rules":[{"type":"input","field":"name","title":"` + markFormFields + `"}],"settings":{}}`
	fres, err := raw.Exec(`INSERT INTO forms
		(template_id, name, description, public_id, fields_json, version, status,
		 password_hash, password_version, allow_edit, created_at, updated_at)
		VALUES (?, ?, ?, 'legacy-public-id-01', ?, 2, 1, ?, 1, 1, 1700000001, 1700000002)`,
		fx.templateID, markFormName, markFormDesc, formFields, markFormPasswordHash)
	if err != nil {
		t.Fatal(err)
	}
	fx.formID, _ = fres.LastInsertId()
	locationJSON := `{"verified":true,"lat":31.23,"lng":121.47,"accuracyMeters":15,"distanceMeters":10,"verifiedAt":1700000000,"expiresAt":1700001800,"note":"` + markSubLocation + `"}`
	dataJSON := `{"name":"` + markSubDataName + `","phone":"` + markSubData + `"}`
	subSchema := `{"version":1,"rules":[{"type":"input","field":"name","title":"` + markSubSchema + `"}],"settings":{}}`
	sres, err := raw.Exec(`INSERT INTO form_submissions
		(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua, location_verification_json, created_at, updated_at)
		VALUES (?, 2, ?, ?, 'edit-token-hash-legacy-plain', 1, ?, ?, ?, 1700000003, 1700000004)`,
		fx.formID, subSchema, dataJSON, markSubIP, markSubUA, locationJSON)
	if err != nil {
		t.Fatal(err)
	}
	fx.submissionID, _ = sres.LastInsertId()
	if _, err := raw.Exec(`INSERT INTO form_notifications
		(form_id, enabled, wecom_webhook_url, wecom_secret, notify_on_create, mask_sensitive, hide_location, created_at, updated_at)
		VALUES (?, 1, ?, ?, 1, 1, 0, 1700000005, 1700000006)`,
		fx.formID, markWebhook, markSecret); err != nil {
		t.Fatal(err)
	}
	dres, err := raw.Exec(`INSERT INTO form_notification_deliveries
		(form_id, submission_id, status, attempts, last_error, response_code, created_at, updated_at)
		VALUES (?, ?, 'failed', 3, ?, 500, 1700000007, 1700000008)`,
		fx.formID, fx.submissionID, markLastError)
	if err != nil {
		t.Fatal(err)
	}
	fx.deliveryID, _ = dres.LastInsertId()
	lres, err := raw.Exec(`INSERT INTO form_submission_logs
		(form_id, submission_id, action, actor_type, actor_id, actor_name, summary, detail_json, created_at)
		VALUES (?, ?, 'create', 'public', NULL, ?, ?, ?, 1700000009)`,
		fx.formID, fx.submissionID, markLogActor, markLogSummary,
		`{"changed":[{"field":"name","after":"`+markLogDetail+`"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	fx.logID, _ = lres.LastInsertId()
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	return fx
}

func rawString(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var v string
	if err := db.QueryRow(query, args...).Scan(&v); err != nil {
		t.Fatalf("查询失败 %s: %v", query, err)
	}
	return v
}

func requireEncrypted(t *testing.T, label, raw, keyID string, markers ...string) {
	t.Helper()
	if !strings.HasPrefix(raw, "enc:v1:"+keyID+":") {
		t.Fatalf("%s 应为当前 keyId 密文: %q", label, raw)
	}
	for _, marker := range markers {
		if strings.Contains(raw, marker) {
			t.Fatalf("%s 密文含明文标记 %q: %q", label, marker, raw)
		}
	}
}

// TestStartupEncryptsLegacyPlaintextDatabase 验证 008~011 旧库启动升级：
// 所有敏感列落库为 enc:v1 密文、VACUUM/checkpoint 后文件字节无明文残留，
// 读取/搜索/版本恢复等业务功能保持正常，且重复启动幂等。
func TestStartupEncryptsLegacyPlaintextDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-encrypt.db")
	fx := createLegacyPlaintextDB(t, path)
	key := newCryptoKey(t)
	t.Setenv(datacrypt.EnvMasterKey, key)
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	ring, err := datacrypt.KeyringFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	keyID := ring.CurrentKeyID()

	st, err := OpenWithKeyring(path, ring)
	if err != nil {
		t.Fatalf("旧库加密迁移失败: %v", err)
	}
	ctx := context.Background()

	// 逐列检查数据库原始值已是当前密钥密文，且含明文的列不再出现标记。
	checks := []struct {
		table, column, where string
		args                 []any
		markers              []string
	}{
		{"app_settings", "amap_js_api_key", "id = ?", []any{1}, []string{markAmapKey}},
		{"app_settings", "amap_security_js_code", "id = ?", []any{1}, []string{markAmapCode}},
		{"app_settings", "s3_endpoint", "id = ?", []any{1}, []string{markS3Endpoint}},
		{"app_settings", "s3_region", "id = ?", []any{1}, []string{markS3Region}},
		{"app_settings", "s3_bucket", "id = ?", []any{1}, []string{markS3Bucket}},
		{"app_settings", "s3_access_key_id", "id = ?", []any{1}, []string{markS3Access}},
		{"app_settings", "s3_secret_access_key", "id = ?", []any{1}, []string{markS3Secret}},
		{"app_settings", "s3_path_prefix", "id = ?", []any{1}, []string{markS3Prefix}},
		{"app_settings", "s3_public_base_url", "id = ?", []any{1}, []string{markS3Public}},
		{"form_templates", "name", "id = ?", []any{fx.templateID}, []string{markTemplateName}},
		{"form_templates", "description", "id = ?", []any{fx.templateID}, []string{markTemplateDesc}},
		{"form_templates", "fields_json", "id = ?", []any{fx.templateID}, []string{markTemplateFields}},
		{"form_template_versions", "name", "id = ?", []any{fx.versionRowID}, []string{markVersionName}},
		{"form_template_versions", "description", "id = ?", []any{fx.versionRowID}, []string{markVersionDesc}},
		{"form_template_versions", "fields_json", "id = ?", []any{fx.versionRowID}, []string{markVersionFields}},
		{"form_template_versions", "settings_json", "id = ?", []any{fx.versionRowID}, []string{markVersionSettings}},
		{"form_template_versions", "change_note", "id = ?", []any{fx.versionRowID}, []string{markVersionNote}},
		{"forms", "name", "id = ?", []any{fx.formID}, []string{markFormName}},
		{"forms", "description", "id = ?", []any{fx.formID}, []string{markFormDesc}},
		{"forms", "fields_json", "id = ?", []any{fx.formID}, []string{markFormFields}},
		{"forms", "password_hash", "id = ?", []any{fx.formID}, []string{markFormPasswordHash}},
		{"form_submissions", "schema_json", "id = ?", []any{fx.submissionID}, []string{markSubSchema}},
		{"form_submissions", "data_json", "id = ?", []any{fx.submissionID}, []string{markSubDataName}},
		{"form_submissions", "ip", "id = ?", []any{fx.submissionID}, []string{markSubIP}},
		{"form_submissions", "ua", "id = ?", []any{fx.submissionID}, []string{markSubUA}},
		{"form_submissions", "location_verification_json", "id = ?", []any{fx.submissionID}, []string{markSubLocation}},
		{"form_notifications", "wecom_webhook_url", "form_id = ?", []any{fx.formID}, []string{markWebhook}},
		{"form_notifications", "wecom_secret", "form_id = ?", []any{fx.formID}, []string{markSecret}},
		{"form_notification_deliveries", "last_error", "id = ?", []any{fx.deliveryID}, []string{markLastError}},
		{"form_submission_logs", "actor_name", "id = ?", []any{fx.logID}, []string{markLogActor}},
		{"form_submission_logs", "summary", "id = ?", []any{fx.logID}, []string{markLogSummary}},
		{"form_submission_logs", "detail_json", "id = ?", []any{fx.logID}, []string{markLogDetail}},
	}
	for _, c := range checks {
		raw := rawString(t, st.DB(), "SELECT "+c.column+" FROM "+c.table+" WHERE "+c.where, c.args...)
		requireEncrypted(t, c.table+"."+c.column, raw, keyID, c.markers...)
	}
	// 最小索引/排序字段保持明文。
	if v := rawString(t, st.DB(), `SELECT public_id FROM forms WHERE id = ?`, fx.formID); v != "legacy-public-id-01" {
		t.Fatalf("public_id 应保持明文: %q", v)
	}
	if v := rawString(t, st.DB(), `SELECT status || ':' || version FROM forms WHERE id = ?`, fx.formID); v != "1:2" {
		t.Fatalf("状态/版本应保持明文: %q", v)
	}
	if v := rawString(t, st.DB(), `SELECT edit_token_hash FROM form_submissions WHERE id = ?`, fx.submissionID); v != "edit-token-hash-legacy-plain" {
		t.Fatalf("edit_token_hash 摘要应保持明文: %q", v)
	}

	// 读取与搜索在应用层解密后正常工作。
	settings, err := st.GetAppSettings(ctx)
	if err != nil || settings.AmapJSAPIKey != markAmapKey || settings.AmapSecurityJSCode != markAmapCode ||
		settings.S3Endpoint != markS3Endpoint || settings.S3SecretAccessKey != markS3Secret ||
		settings.S3Bucket != markS3Bucket || settings.S3PathPrefix != markS3Prefix || settings.S3PublicBaseURL != markS3Public {
		t.Fatalf("全局配置读取异常: %+v err=%v", settings, err)
	}
	tpl, err := st.GetFormTemplate(ctx, fx.templateID)
	if err != nil || tpl.Name != markTemplateName || tpl.Description != markTemplateDesc ||
		len(tpl.Schema.Rules) != 1 || tpl.Schema.Rules[0]["title"] != markTemplateFields {
		t.Fatalf("模板读取异常: %+v err=%v", tpl, err)
	}
	version, err := st.GetFormTemplateVersion(ctx, fx.templateID, 1)
	if err != nil || version.Name != markVersionName || version.Description != markVersionDesc ||
		version.ChangeNote != markVersionNote || version.Schema.Settings["theme"] != markVersionSettings {
		t.Fatalf("版本详情读取异常: %+v err=%v", version, err)
	}
	versions, err := st.ListFormTemplateVersions(ctx, fx.templateID)
	if err != nil || len(versions) != 1 || versions[0].ChangeNote != markVersionNote || versions[0].FieldCount != 1 {
		t.Fatalf("版本列表读取异常: %+v err=%v", versions, err)
	}
	form, err := st.GetFormByPublicID(ctx, "legacy-public-id-01")
	if err != nil || form.Name != markFormName || form.Description != markFormDesc ||
		form.TemplateName != markTemplateName || form.PasswordHash != markFormPasswordHash ||
		!form.HasPassword || len(form.Schema.Rules) != 1 || form.Schema.Rules[0]["title"] != markFormFields {
		t.Fatalf("表单读取异常: %+v err=%v", form, err)
	}
	sub, err := st.GetFormSubmission(ctx, fx.formID, fx.submissionID)
	if err != nil || sub.Data["name"] != markSubDataName || sub.Data["phone"] != markSubData ||
		sub.IP != markSubIP || sub.UA != markSubUA || sub.LocationVerification == nil ||
		!sub.LocationVerification.Verified || sub.Schema.Rules[0]["title"] != markSubSchema {
		t.Fatalf("提交记录读取异常: %+v err=%v", sub, err)
	}
	notif, err := st.GetFormNotification(ctx, fx.formID)
	if err != nil || notif.WebhookURL != markWebhook || notif.WecomSecret != markSecret {
		t.Fatalf("通知配置读取异常: %+v err=%v", notif, err)
	}
	delivery, err := st.GetFormNotificationDelivery(ctx, fx.deliveryID)
	if err != nil || delivery.LastError != markLastError {
		t.Fatalf("通知发送记录读取异常: %+v err=%v", delivery, err)
	}
	logs, err := st.ListFormSubmissionLogs(ctx, fx.formID, fx.submissionID)
	if err != nil || len(logs) != 1 || logs[0].ActorName != markLogActor ||
		logs[0].Summary != markLogSummary || !strings.Contains(logs[0].Detail["changed"].([]any)[0].(map[string]any)["after"].(string), markLogDetail) {
		t.Fatalf("提交操作日志读取异常: %+v err=%v", logs, err)
	}
	// 旧提交记录默认未删除、来源 public、创建人为空。
	if sub.DeletedAt != 0 || sub.Source != model.FormSubmissionSourcePublic || sub.CreatedBy != nil {
		t.Fatalf("旧提交默认状态异常: %+v", sub)
	}

	// 关键字搜索在应用层解密过滤后仍可用。
	tplList, total, err := st.ListFormTemplates(ctx, FormTemplateFilter{Keyword: markTemplateName, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(tplList) != 1 || tplList[0].ID != fx.templateID {
		t.Fatalf("模板名称关键字搜索异常: total=%d len=%d err=%v", total, len(tplList), err)
	}
	tplList, total, err = st.ListFormTemplates(ctx, FormTemplateFilter{Keyword: markTemplateDesc, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(tplList) != 1 {
		t.Fatalf("模板描述关键字搜索异常: total=%d err=%v", total, err)
	}
	formList, total, err := st.ListForms(ctx, FormFilter{Keyword: markFormName, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(formList) != 1 || formList[0].ID != fx.formID {
		t.Fatalf("表单关键字搜索异常: total=%d len=%d err=%v", total, len(formList), err)
	}
	formList, total, err = st.ListForms(ctx, FormFilter{Keyword: markFormDesc, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(formList) != 1 {
		t.Fatalf("表单描述关键字搜索异常: total=%d err=%v", total, err)
	}
	subList, total, err := st.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: fx.formID, Keyword: markSubData, Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(subList) != 1 || subList[0].ID != fx.submissionID {
		t.Fatalf("提交数据关键字搜索异常: total=%d len=%d err=%v", total, len(subList), err)
	}
	subList, total, err = st.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: fx.formID, Keyword: "敏感UA", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(subList) != 1 {
		t.Fatalf("提交 UA 关键字搜索异常: total=%d err=%v", total, err)
	}
	subList, total, err = st.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: fx.formID, Keyword: "no-such-keyword", Page: 1, PageSize: 10})
	if err != nil || total != 0 || len(subList) != 0 {
		t.Fatalf("无匹配提交搜索异常: total=%d err=%v", total, err)
	}

	// 版本恢复写回解密后的值并以新密钥加密保存。
	restored, err := st.RestoreFormTemplateVersion(ctx, fx.templateID, 1, 1, markVersionNote+"-恢复", nil)
	if err != nil || restored.Name != markVersionName || restored.Version != 2 {
		t.Fatalf("版本恢复异常: %+v err=%v", restored, err)
	}
	rawRestoredName := rawString(t, st.DB(), `SELECT name FROM form_templates WHERE id = ?`, fx.templateID)
	requireEncrypted(t, "forms_templates.name restored", rawRestoredName, keyID, markVersionName)

	// VACUUM/checkpoint 后主库文件与 WAL 文件字节不含任何测试明文标记。
	for _, suffix := range []string{"", "-wal"} {
		file := path + suffix
		data, err := os.ReadFile(file)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		for _, marker := range fx.markers {
			if bytes.Contains(data, []byte(marker)) {
				t.Fatalf("数据库文件 %s 仍残留明文标记 %q", filepath.Base(file), marker)
			}
		}
	}

	// 幂等：再次启动不会二次加密，密文保持不变。
	beforeName := rawString(t, st.DB(), `SELECT name FROM form_templates WHERE id = ?`, fx.templateID)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWithKeyring(path, ring)
	if err != nil {
		t.Fatalf("重复启动失败: %v", err)
	}
	defer reopened.Close()
	afterName := rawString(t, reopened.DB(), `SELECT name FROM form_templates WHERE id = ?`, fx.templateID)
	if afterName != beforeName {
		t.Fatalf("重复启动不应二次加密: before=%q after=%q", beforeName, afterName)
	}
	gotTpl, err := reopened.GetFormTemplate(ctx, fx.templateID)
	if err != nil || gotTpl.Name != markVersionName {
		t.Fatalf("重复启动后模板读取异常: %+v err=%v", gotTpl, err)
	}
}

// TestEncryptMigrationIdempotentAndKeyRotation 验证旧密钥轮换：配置 previous 后
// 启动会以当前密钥重加密、清理旧密文，随后仅用新密钥即可启动且数据可读。
func TestEncryptMigrationIdempotentAndKeyRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rotate.db")
	fx := createLegacyPlaintextDB(t, path)
	oldKey := newCryptoKey(t)
	t.Setenv(datacrypt.EnvMasterKey, oldKey)
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	ringOld, err := datacrypt.KeyringFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	oldID := ringOld.CurrentKeyID()
	st, err := OpenWithKeyring(path, ringOld)
	if err != nil {
		t.Fatal(err)
	}
	// 记录旧密文，后续确认轮换为不同密文且 keyId 变化。
	oldCipher := rawString(t, st.DB(), `SELECT data_json FROM form_submissions WHERE id = ?`, fx.submissionID)
	requireEncrypted(t, "submission data_json old", oldCipher, oldID)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	newKey := make([]byte, 32)
	for i := range newKey {
		newKey[i] = byte(0x40 + i)
	}
	newRaw := base64.StdEncoding.EncodeToString(newKey)
	t.Setenv(datacrypt.EnvMasterKey, newRaw)
	t.Setenv(datacrypt.EnvPreviousMasterKeys, oldKey)
	ringNew, err := datacrypt.KeyringFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	newID := ringNew.CurrentKeyID()
	if newID == oldID {
		t.Fatal("轮换后的 keyId 应不同")
	}
	ctx := context.Background()
	rotated, err := OpenWithKeyring(path, ringNew)
	if err != nil {
		t.Fatalf("带 previous 密钥轮换启动失败: %v", err)
	}
	newCipher := rawString(t, rotated.DB(), `SELECT data_json FROM form_submissions WHERE id = ?`, fx.submissionID)
	requireEncrypted(t, "submission data_json rotated", newCipher, newID, markSubDataName, markSubData)
	if newCipher == oldCipher {
		t.Fatal("轮换后密文应使用新密钥重新加密")
	}
	// 全表所有敏感列 keyId 都应切换到新密钥。
	for _, c := range []struct {
		table, column string
	}{
		{"form_templates", "name"}, {"form_template_versions", "settings_json"},
		{"forms", "password_hash"}, {"form_submissions", "ip"},
		{"form_notifications", "wecom_secret"}, {"app_settings", "amap_js_api_key"},
		{"form_submission_logs", "actor_name"}, {"form_submission_logs", "detail_json"},
	} {
		var raw string
		if err := rotated.DB().QueryRow("SELECT " + c.column + " FROM " + c.table + " LIMIT 1").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(raw, "enc:v1:"+newID+":") {
			t.Fatalf("%s.%s 未轮换到新 keyId: %q", c.table, c.column, raw)
		}
	}
	sub, err := rotated.GetFormSubmission(ctx, fx.formID, fx.submissionID)
	if err != nil || sub.Data["phone"] != markSubData || sub.LocationVerification == nil {
		t.Fatalf("轮换后提交读取异常: %+v err=%v", sub, err)
	}
	// 文件字节不应残留旧密文（其中也可能含未改写的旧页面）。
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(oldCipher)) {
		t.Fatal("轮换后数据库文件仍残留旧密钥密文页面")
	}
	for _, marker := range fx.markers {
		if bytes.Contains(data, []byte(marker)) {
			t.Fatalf("轮换后数据库文件残留明文标记 %q", marker)
		}
	}
	if err := rotated.Close(); err != nil {
		t.Fatal(err)
	}

	// 移除 previous 后仅用新密钥启动应成功。
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	ringOnlyNew, err := datacrypt.KeyringFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	final, err := OpenWithKeyring(path, ringOnlyNew)
	if err != nil {
		t.Fatalf("仅用新密钥启动失败: %v", err)
	}
	defer final.Close()
	got, err := final.GetFormSubmission(ctx, fx.formID, fx.submissionID)
	if err != nil || got.Data["name"] != markSubDataName {
		t.Fatalf("仅新密钥读取异常: %+v err=%v", got, err)
	}
}

// TestStartupEncryptionRejectsDamagedCiphertextAndWrongKey 验证密文损坏或密钥不匹配时
// 启动失败并给出明确提示，且不静默当明文覆盖数据。
func TestStartupEncryptionRejectsDamagedCiphertextAndWrongKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "damaged.db")
	fx := createLegacyPlaintextDB(t, path)
	key := newCryptoKey(t)
	t.Setenv(datacrypt.EnvMasterKey, key)
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	ring, _ := datacrypt.KeyringFromEnv()
	st, err := OpenWithKeyring(path, ring)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// 直接篡改密文 payload。
	raw := openRawDB(t, path)
	orig := rawString(t, raw, `SELECT name FROM form_templates WHERE id = ?`, fx.templateID)
	parts := strings.SplitN(orig, ":", 4)
	payload, _ := base64.StdEncoding.DecodeString(parts[3])
	payload[len(payload)-1] ^= 0xff
	tampered := parts[0] + ":" + parts[1] + ":" + parts[2] + ":" + base64.StdEncoding.EncodeToString(payload)
	if _, err := raw.Exec(`UPDATE form_templates SET name = ? WHERE id = ?`, tampered, fx.templateID); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	_, err = OpenWithKeyring(path, ring)
	if err == nil {
		t.Fatal("密文被篡改时启动应失败")
	}
	if !strings.Contains(err.Error(), "form_templates.name") || !strings.Contains(err.Error(), "已拒绝启动") {
		t.Fatalf("密文损坏错误提示不清晰: %v", err)
	}
	// 失败后原始密文不应被覆盖为明文或其他数据。
	raw2 := openRawDB(t, path)
	after := rawString(t, raw2, `SELECT name FROM form_templates WHERE id = ?`, fx.templateID)
	if after != tampered {
		t.Fatalf("启动失败不应改写损坏密文: got=%q want=%q", after, tampered)
	}
	_ = raw2.Close()

	// 另一把合法密钥且未配置 previous：应因无法解密（keyId 未知）拒绝启动。
	otherKey := make([]byte, 32)
	for i := range otherKey {
		otherKey[i] = byte(0x11 + i)
	}
	t.Setenv(datacrypt.EnvMasterKey, base64.StdEncoding.EncodeToString(otherKey))
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	otherRing, _ := datacrypt.KeyringFromEnv()
	if _, err := OpenWithKeyring(path, otherRing); err == nil {
		t.Fatal("主密钥不匹配时应拒绝启动")
	} else if !strings.Contains(err.Error(), "COB_SHORT_LINK_MASTER_KEY") || !strings.Contains(err.Error(), "已拒绝启动") {
		t.Fatalf("密钥不匹配错误提示不清晰: %v", err)
	}

	// 密文在不同记录间搬移（AAD 不匹配）也应被识别并拒绝启动。
	path2 := filepath.Join(t.TempDir(), "moved.db")
	_ = createLegacyPlaintextDB(t, path2)
	t.Setenv(datacrypt.EnvMasterKey, key)
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	st2, err := OpenWithKeyring(path2, ring)
	if err != nil {
		t.Fatal(err)
	}
	cipher1 := rawString(t, st2.DB(), `SELECT name FROM form_templates WHERE id = ?`, 1)
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}
	raw3 := openRawDB(t, path2)
	// 新增一行并复制 id=1 的密文，AAD 绑定 id 不同，应解密失败。
	if _, err := raw3.Exec(`INSERT INTO form_templates
		(name, description, fields_json, status, version, created_at, updated_at)
		VALUES (?, '', '', 1, 1, 1, 1)`, cipher1); err != nil {
		t.Fatal(err)
	}
	_ = raw3.Close()
	if _, err := OpenWithKeyring(path2, ring); err == nil {
		t.Fatal("密文搬移到其他记录应因 AAD 不匹配拒绝启动")
	}
}

// TestOpenRequiresMasterKey 验证主密钥缺失时即使空库/新库也拒绝打开。
func TestOpenRequiresMasterKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-key.db")
	t.Setenv(datacrypt.EnvMasterKey, "")
	t.Setenv(datacrypt.EnvPreviousMasterKeys, "")
	if _, err := Open(path); err == nil {
		t.Fatal("缺少 COB_SHORT_LINK_MASTER_KEY 时 Open 必须失败")
	} else if !strings.Contains(err.Error(), datacrypt.EnvMasterKey) {
		t.Fatalf("缺少主密钥错误应提示环境变量: %v", err)
	}
	if _, err := OpenWithKeyring(path, nil); err == nil {
		t.Fatal("未提供密钥环时 OpenWithKeyring 必须失败")
	}
	// 默认测试主密钥下空库可打开（验证失败路径不残留半成品文件）。
	t.Setenv(datacrypt.EnvMasterKey, testMasterKey)
	st, err := Open(path)
	if err != nil {
		t.Fatalf("合法主密钥打开空库失败: %v", err)
	}
	defer st.Close()
}

// TestPlaintextFallbackReadCompatibility 验证遗留非 enc: 明文仍可按兼容模式读取（新写入均为密文）。
func TestPlaintextFallbackReadCompatibility(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	gen := &model.Form{Name: "兼容表单", PublicID: "fallback-public-01", Schema: testFormSchema(), Version: 1, Status: 1, AllowEdit: true}
	if err := st.CreateForm(ctx, gen); err != nil {
		t.Fatal(err)
	}
	sub := &model.FormSubmission{FormID: gen.ID, FormVersion: 1, Schema: testFormSchema(), Data: map[string]any{"name": "兼容"}, EditTokenHash: "h"}
	if err := st.CreateFormSubmission(ctx, sub); err != nil {
		t.Fatal(err)
	}
	d, _, err := st.EnsureFormNotificationDelivery(ctx, gen.ID, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟旧版本/外部直接写入的明文 last_error，读取应兼容返回明文。
	if _, err := st.DB().Exec(`UPDATE form_notification_deliveries SET last_error = '旧明文错误' WHERE id = ?`, d.ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetFormNotificationDelivery(ctx, d.ID)
	if err != nil || got.LastError != "旧明文错误" {
		t.Fatalf("旧明文兼容读取失败: %+v err=%v", got, err)
	}
}
