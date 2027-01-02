package form

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
)

func geofenceSchemaForTest(g map[string]any) model.FormSchema {
	schema := simpleSchemaForTest()
	schema.Settings["geofence"] = g
	return schema
}

func validGeofenceMap() map[string]any {
	return map[string]any{
		"enabled":           true,
		"centerLat":         31.230416,
		"centerLng":         121.473701,
		"centerName":        "人民广场",
		"centerAddress":     "上海市黄浦区人民大道",
		"radiusMeters":      500.0,
		"maxAccuracyMeters": 100.0,
	}
}

func TestGeofenceSchemaValidation(t *testing.T) {
	valid := geofenceSchemaForTest(validGeofenceMap())
	if err := ValidateSchema(valid); err != nil {
		t.Fatalf("合法 geofence 配置应通过: %v", err)
	}
	// 旧表单无 geofence 默认关闭。
	legacy := simpleSchemaForTest()
	if cfg, ok := ParseGeofence(legacy.Settings); ok || cfg.Enabled {
		t.Fatalf("旧表单 geofence 应默认关闭: %+v", cfg)
	}
	// 关闭状态仅 enabled=false 合法；缺省 maxAccuracy 默认 100。
	disabled := geofenceSchemaForTest(map[string]any{"enabled": false})
	if err := ValidateSchema(disabled); err != nil {
		t.Fatalf("关闭状态应合法: %v", err)
	}
	if _, ok := ParseGeofence(disabled.Settings); ok {
		t.Fatal("关闭状态不应生效")
	}
	noAcc := validGeofenceMap()
	delete(noAcc, "maxAccuracyMeters")
	cfg, ok := ParseGeofence(map[string]any{"geofence": noAcc})
	if !ok || cfg.MaxAccuracyMeters != DefaultGeofenceAccuracyMeters {
		t.Fatalf("缺省 maxAccuracyMeters 应默认 100: %+v ok=%v", cfg, ok)
	}

	cases := []struct {
		name string
		g    any
	}{
		{"非对象", "yes"},
		{"enabled 非布尔", map[string]any{"enabled": "true"}},
		{"未知属性", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "foo": 1}},
		{"缺少中心点", map[string]any{"enabled": true, "radiusMeters": 500}},
		{"仅纬度", map[string]any{"enabled": true, "centerLat": 31.2, "radiusMeters": 500}},
		{"纬度超界", map[string]any{"enabled": true, "centerLat": 91, "centerLng": 121.4, "radiusMeters": 500}},
		{"经度超界", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": -181, "radiusMeters": 500}},
		{"半径过小", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 9}},
		{"半径过大", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 100001}},
		{"半径缺失", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4}},
		{"精度过小", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "maxAccuracyMeters": 9}},
		{"精度过大", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "maxAccuracyMeters": 2001}},
		{"精度非数字", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "maxAccuracyMeters": "100"}},
		{"纬度 NaN", map[string]any{"enabled": true, "centerLat": math.NaN(), "centerLng": 121.4, "radiusMeters": 500}},
		{"名称过长", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "centerName": strings.Repeat("名", 201)}},
		{"地址过长", map[string]any{"enabled": true, "centerLat": 31.2, "centerLng": 121.4, "radiusMeters": 500, "centerAddress": strings.Repeat("址", 501)}},
		{"关闭但字段非法", map[string]any{"enabled": false, "radiusMeters": 1}},
	}
	for _, tc := range cases {
		schema := geofenceSchemaForTest(nil)
		schema.Settings["geofence"] = tc.g
		if err := ValidateSchema(schema); err == nil {
			t.Fatalf("%s 应被拒绝", tc.name)
		} else if model.ErrorCode(err) != "invalid_argument" {
			t.Fatalf("%s 错误码应为 invalid_argument: %v", tc.name, err)
		}
	}
	// 边界值 10/100000 与 10/2000 合法。
	edge := validGeofenceMap()
	edge["radiusMeters"] = 10.0
	edge["maxAccuracyMeters"] = 2000.0
	if err := ValidateSchema(geofenceSchemaForTest(edge)); err != nil {
		t.Fatalf("边界值应合法: %v", err)
	}
	edge["radiusMeters"] = 100000.0
	edge["maxAccuracyMeters"] = 10.0
	if err := ValidateSchema(geofenceSchemaForTest(edge)); err != nil {
		t.Fatalf("边界值应合法: %v", err)
	}
}

func TestGeofenceTemplateSnapshotAndFingerprint(t *testing.T) {
	ctx := context.Background()
	svc, _, actor := newFormServiceForTest(t)
	schema := geofenceSchemaForTest(validGeofenceMap())
	schema.Settings["theme"] = "sakura"
	tpl, err := svc.CreateTemplate(ctx, TemplateInput{Name: "位置模板", Schema: schema}, actor)
	if err != nil {
		t.Fatalf("创建模板失败: %v", err)
	}
	if _, ok := ParseGeofence(tpl.Schema.Settings); !ok {
		t.Fatal("模板应保留 geofence 设置")
	}
	form, err := svc.CreateForm(ctx, CreateFormInput{TemplateID: &tpl.ID, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatalf("从模板创建表单失败: %v", err)
	}
	cfg, ok := FormGeofence(form)
	if !ok || cfg.RadiusMeters != 500 || cfg.CenterName != "人民广场" {
		t.Fatalf("模板快照未透传 geofence: %+v ok=%v", cfg, ok)
	}
	if form.Schema.Settings["theme"] != "sakura" {
		t.Fatalf("原有主题设置丢失: %+v", form.Schema.Settings)
	}
	fp1 := GeofenceFingerprint(form)
	if fp1 == "" || fp1 == "disabled" {
		t.Fatalf("启用 geofence 的指纹异常: %q", fp1)
	}
	// 仅重存表单（无 schema 变化）也会递增 revision 并改变指纹。
	reloaded, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{Name: strPtr("改名后")}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.GeofenceRevision <= form.GeofenceRevision {
		t.Fatalf("更新表单应递增 geofence_revision: before=%d after=%d", form.GeofenceRevision, reloaded.GeofenceRevision)
	}
	fp2 := GeofenceFingerprint(reloaded)
	if fp2 == fp1 {
		t.Fatal("重存表单后 geofence 指纹应变化")
	}
	// 配置变更（半径）指纹变化。
	newSchema := cloneSchema(reloaded.Schema)
	g := validGeofenceMap()
	g["radiusMeters"] = 800.0
	newSchema.Settings["geofence"] = g
	updated, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{Schema: &newSchema}, actor)
	if err != nil {
		t.Fatal(err)
	}
	fp3 := GeofenceFingerprint(updated)
	if fp3 == fp2 {
		t.Fatal("半径变化后 geofence 指纹应变化")
	}
	// 关闭 geofence 后指纹为 disabled。
	offSchema := cloneSchema(updated.Schema)
	offSchema.Settings["geofence"] = map[string]any{"enabled": false}
	off, err := svc.UpdateForm(ctx, form.ID, UpdateFormInput{Schema: &offSchema}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if GeofenceFingerprint(off) != "disabled" {
		t.Fatal("关闭 geofence 后指纹应为 disabled")
	}
}

func strPtr(s string) *string { return &s }

func TestSubmissionRequiresLocationVerificationWhenGeofenceEnabled(t *testing.T) {
	ctx := context.Background()
	svc, _, actor := newFormServiceForTest(t)
	schema := geofenceSchemaForTest(validGeofenceMap())
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "门禁表单", Schema: &schema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSubmission(ctx, CreateSubmissionInput{FormID: form.ID, Data: map[string]any{"name": "张三"}}); err == nil || model.ErrorCode(err) != "location_verification_required" {
		t.Fatalf("缺少定位验证提交应返回 location_verification_required: %v", err)
	}
	verification := &model.LocationVerification{
		Verified: true, Lat: 31.2285, Lng: 121.4780,
		AccuracyMeters: 15, DistanceMeters: 12.5, VerifiedAt: 1700000000, ExpiresAt: 1700001800,
	}
	created, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID, Data: map[string]any{"name": "张三"}, LocationVerification: verification,
	})
	if err != nil {
		t.Fatalf("携带定位验证提交失败: %v", err)
	}
	if created.Submission.LocationVerification == nil || created.Submission.LocationVerification.AccuracyMeters != 15 {
		t.Fatalf("提交记录未保存定位验证信息: %+v", created.Submission.LocationVerification)
	}
	stored, err := svc.Store.GetFormSubmission(ctx, form.ID, created.Submission.ID)
	if err != nil || stored.LocationVerification == nil || stored.LocationVerification.DistanceMeters != 12.5 {
		t.Fatalf("数据库未持久化定位验证信息: %+v err=%v", stored, err)
	}
	// 修改同样强制验证。
	if _, err := svc.UpdateSubmission(ctx, form.ID, created.Submission.ID, created.EditToken, map[string]any{"name": "李四"}); err == nil || model.ErrorCode(err) != "location_verification_required" {
		t.Fatalf("修改缺少定位验证应被拒绝: %v", err)
	}
	verification2 := &model.LocationVerification{
		Verified: true, Lat: 31.2290, Lng: 121.4782,
		AccuracyMeters: 20, DistanceMeters: 30, VerifiedAt: 1700000100, ExpiresAt: 1700001900,
	}
	updated, err := svc.UpdateSubmission(ctx, form.ID, created.Submission.ID, created.EditToken, map[string]any{"name": "李四"}, verification2)
	if err != nil {
		t.Fatalf("携带定位验证修改失败: %v", err)
	}
	if updated.Revision != 2 || updated.LocationVerification == nil || updated.LocationVerification.DistanceMeters != 30 {
		t.Fatalf("修改后定位验证信息异常: %+v", updated)
	}
}
