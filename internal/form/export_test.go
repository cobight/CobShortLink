package form

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/cobight/CobShortLink/internal/model"
)

func exportTestRule(ruleType, field, title string) map[string]any {
	return map[string]any{"type": ruleType, "field": field, "title": title}
}

func exportSchemaV1() model.FormSchema {
	return model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名", "validate": []any{map[string]any{"required": true}}},
			{"type": "select", "field": "choice", "title": "选择", "options": []any{
				map[string]any{"label": "选项一", "value": "a"},
				map[string]any{"label": "选项二", "value": "b"},
			}},
			{"type": "checkbox", "field": "tags", "title": "标签", "options": []any{
				map[string]any{"label": "阅读", "value": "r"},
				map[string]any{"label": "运动", "value": "s"},
			}},
			{"type": "switch", "field": "agree", "title": "同意"},
			{"type": "hidden_location", "field": "location", "title": "定位", "props": map[string]any{"precision": 6}},
			exportTestRule("input", "f_eq", "等号"),
			exportTestRule("input", "f_plus", "加号"),
			exportTestRule("input", "f_minus", "减号"),
			exportTestRule("input", "f_at", "艾特"),
			exportTestRule("input", "old_field", "旧字段"),
		},
		Settings: map[string]any{},
	}
}

func exportSchemaV2() model.FormSchema {
	v1 := exportSchemaV1()
	rules := make([]map[string]any, 0, len(v1.Rules))
	for _, rule := range v1.Rules {
		if rule["field"] == "old_field" {
			continue
		}
		rules = append(rules, rule)
	}
	return model.FormSchema{Version: 1, Rules: rules, Settings: v1.Settings}
}

func readExportedRows(t *testing.T, data []byte) [][]string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows(exportSheetName)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(rows); i++ {
		for len(rows[i]) < len(rows[0]) {
			rows[i] = append(rows[i], "")
		}
	}
	return rows
}

func TestBuildSubmissionsWorkbookMappingHistoryInjectionAndEmpty(t *testing.T) {
	ctx := context.Background()
	svc, st, actor := newFormServiceForTest(t)
	schemaV1 := exportSchemaV1()
	form, err := svc.CreateForm(ctx, CreateFormInput{Name: "报名/表单:2026", Schema: &schemaV1, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	sub1, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID,
		Data: map[string]any{
			"name": "张三", "choice": "b", "tags": []any{"r", "s"}, "agree": true,
			"location": map[string]any{"lat": 31.230416, "lng": 121.473701, "accuracy": 10.5, "source": "browser"},
			"f_eq":     "=1+1", "f_plus": "+1+2", "f_minus": "-1-2", "f_at": "@SUM(A1)",
			"old_field": "旧值",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	schemaV2 := exportSchemaV2()
	form, err = svc.UpdateForm(ctx, form.ID, UpdateFormInput{Schema: &schemaV2}, actor)
	if err != nil {
		t.Fatal(err)
	}
	sub2, err := svc.CreateSubmission(ctx, CreateSubmissionInput{
		FormID: form.ID,
		Data: map[string]any{
			"name": "李四", "choice": "a", "tags": []any{}, "agree": false,
			"f_eq": "普通文本",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE form_submissions SET created_at = ?, updated_at = ?, revision = ? WHERE id = ?`,
		1700000000, 1700003600, 2, sub1.Submission.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE form_submissions SET created_at = ?, updated_at = ?, revision = ? WHERE id = ?`,
		1700007200, 1700007200, 1, sub2.Submission.ID); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)
	workbook, fileName, err := svc.BuildSubmissionsWorkbook(ctx, form.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	wantName := "报名_表单_2026-提交记录-20260102-230405.xlsx"
	if fileName != wantName {
		t.Fatalf("导出文件名=%q want=%q", fileName, wantName)
	}
	if got := ExportSubmissionsFileName("   ", at); !strings.HasPrefix(got, "表单-提交记录-") {
		t.Fatalf("空表单名文件名异常: %q", got)
	}
	var buf bytes.Buffer
	if err := workbook.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rows := readExportedRows(t, buf.Bytes())
	if len(rows) != 3 {
		t.Fatalf("导出行数=%d want=3: %v", len(rows), rows)
	}
	wantHeader := []string{"提交时间", "最后更新时间", "修改次数", "姓名", "选择", "标签", "同意", "定位", "等号", "加号", "减号", "艾特", "旧字段（历史）"}
	if strings.Join(rows[0], "|") != strings.Join(wantHeader, "|") {
		t.Fatalf("表头=%v want=%v", rows[0], wantHeader)
	}
	wantRow1 := []string{
		"2023-11-15 06:13:20", "2023-11-15 07:13:20", "2",
		"张三", "选项二", "阅读、运动", "是",
		"纬度 31.230416, 经度 121.473701（±10.5 米） · 浏览器定位",
		"'=1+1", "'+1+2", "'-1-2", "'@SUM(A1)", "旧值",
	}
	if strings.Join(rows[1], "|") != strings.Join(wantRow1, "|") {
		t.Fatalf("第一行=%v want=%v", rows[1], wantRow1)
	}
	wantRow2 := []string{
		"2023-11-15 08:13:20", "2023-11-15 08:13:20", "1",
		"李四", "选项一", "未选择", "否", "", "普通文本", "", "", "", "",
	}
	if strings.Join(rows[2], "|") != strings.Join(wantRow2, "|") {
		t.Fatalf("第二行=%v want=%v", rows[2], wantRow2)
	}

	// 空记录也导出且仅有表头。
	emptySchema := model.FormSchema{
		Version: 1,
		Rules: []map[string]any{
			{"type": "input", "field": "name", "title": "姓名"},
		},
		Settings: map[string]any{},
	}
	emptyForm, err := svc.CreateForm(ctx, CreateFormInput{Name: "空表单", Schema: &emptySchema, Status: intPtr(1)}, actor)
	if err != nil {
		t.Fatal(err)
	}
	emptyBook, _, err := svc.BuildSubmissionsWorkbook(ctx, emptyForm.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	defer emptyBook.Close()
	buf.Reset()
	if err := emptyBook.Write(&buf); err != nil {
		t.Fatal(err)
	}
	emptyRows := readExportedRows(t, buf.Bytes())
	if len(emptyRows) != 1 || strings.Join(emptyRows[0], "|") != "提交时间|最后更新时间|修改次数|姓名" {
		t.Fatalf("空记录导出异常: %v", emptyRows)
	}
	if _, _, err := svc.BuildSubmissionsWorkbook(ctx, 999999, at); err == nil {
		t.Fatal("不存在表单导出应失败")
	}
}
