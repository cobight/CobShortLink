package form

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"github.com/cobight/CobShortLink/internal/model"
)

const (
	exportSheetName    = "提交记录"
	exportHeaderTime   = "提交时间"
	exportHeaderUpdate = "最后更新时间"
	exportHeaderRev    = "修改次数"
)

type exportColumn struct {
	field      string
	label      string
	historical bool
}

var exportColumnTitles = []string{exportHeaderTime, exportHeaderUpdate, exportHeaderRev}

func findRuleInSchema(schema model.FormSchema, field string) map[string]any {
	for _, rule := range schema.Rules {
		if name, _ := rule["field"].(string); name == field {
			return rule
		}
	}
	return nil
}

func exportRuleLabel(rule map[string]any, field string) string {
	if rule == nil {
		return field
	}
	label := strings.TrimSpace(fieldLabel(rule))
	if label == "" {
		return field
	}
	return label
}

// exportColumns 按当前字段顺序生成列，并把历史快照中出现但当前已删除的字段追加到末尾且标注（历史）。
func exportColumns(form model.FormSchema, submissions []*model.FormSubmission) []exportColumn {
	cols := make([]exportColumn, 0)
	seen := map[string]bool{}
	currentFields := map[string]bool{}
	for _, rule := range form.Rules {
		field, _ := rule["field"].(string)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		currentFields[field] = true
		cols = append(cols, exportColumn{field: field, label: exportRuleLabel(rule, field)})
	}
	historicalSeen := map[string]bool{}
	for _, sub := range submissions {
		if sub == nil {
			continue
		}
		for _, rule := range sub.Schema.Rules {
			field, _ := rule["field"].(string)
			if field == "" || currentFields[field] || historicalSeen[field] {
				continue
			}
			historicalSeen[field] = true
			cols = append(cols, exportColumn{
				field:      field,
				label:      exportRuleLabel(rule, field) + "（历史）",
				historical: true,
			})
		}
		extraKeys := make([]string, 0)
		for field := range sub.Data {
			if field == "" || currentFields[field] || historicalSeen[field] {
				continue
			}
			if findRuleInSchema(sub.Schema, field) == nil {
				extraKeys = append(extraKeys, field)
			}
		}
		sort.Strings(extraKeys)
		for _, field := range extraKeys {
			historicalSeen[field] = true
			cols = append(cols, exportColumn{field: field, label: field + "（历史）", historical: true})
		}
	}
	return cols
}

// sanitizeExcelCell 防止文本值以 = + - @ 或控制前缀触发 Excel 公式注入。
func sanitizeExcelCell(value string) string {
	if value == "" {
		return value
	}
	r, _ := utf8.DecodeRuneInString(value)
	switch r {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	if unicode.IsControl(r) {
		return "'" + value
	}
	return value
}

// ExportSubmissionsFileName 生成 {表单名称}-提交记录-{yyyyMMdd-HHmmss}.xlsx 文件名。
func ExportSubmissionsFileName(formName string, now time.Time) string {
	name := strings.TrimSpace(formName)
	if name == "" {
		name = "表单"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_", "\r", " ", "\n", " ", "\t", " ")
	name = replacer.Replace(name)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "表单"
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = string(runes[:80])
	}
	return fmt.Sprintf("%s-提交记录-%s.xlsx", name, now.In(exportLocation).Format("20060102-150405"))
}

// NormalizeSubmissionStatus 规范化提交记录状态筛选参数。
// 空值默认 active；仅接受 active/deleted/all，其它值返回参数错误。
func NormalizeSubmissionStatus(raw string) (string, error) {
	status := strings.ToLower(strings.TrimSpace(raw))
	switch status {
	case "", "active":
		return "active", nil
	case "deleted", "all":
		return status, nil
	default:
		return "", invalidf("status 仅支持 active、deleted 或 all")
	}
}

// BuildSubmissionsWorkbook 使用 excelize StreamWriter 构建默认（正常记录）提交记录的 XLSX 工作簿。
func (s *Service) BuildSubmissionsWorkbook(ctx context.Context, formID int64, now time.Time) (*excelize.File, string, error) {
	return s.BuildSubmissionsWorkbookWithStatus(ctx, formID, "active", now)
}

// BuildSubmissionsWorkbookWithStatus 按状态筛选构建提交记录 XLSX 工作簿。
// 默认仅导出正常记录，支持 deleted（仅已删除）与 all（全部记录）。
func (s *Service) BuildSubmissionsWorkbookWithStatus(ctx context.Context, formID int64, status string, now time.Time) (*excelize.File, string, error) {
	normalizedStatus, err := NormalizeSubmissionStatus(status)
	if err != nil {
		return nil, "", err
	}
	form, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, "", err
	}
	submissions, err := s.Store.ListFormSubmissionsByStatus(ctx, formID, normalizedStatus)
	if err != nil {
		return nil, "", err
	}
	cols := exportColumns(form.Schema, submissions)
	fileName := ExportSubmissionsFileName(form.Name, now)

	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", exportSheetName); err != nil {
		_ = f.Close()
		return nil, "", err
	}
	sw, err := f.NewStreamWriter(exportSheetName)
	if err != nil {
		_ = f.Close()
		return nil, "", err
	}
	headerStyle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#E8F0FE"}},
		Alignment: &excelize.Alignment{
			Vertical: "center",
		},
	})
	if err != nil {
		_ = f.Close()
		return nil, "", err
	}
	// StreamWriter 要求列宽必须在写入首行之前设置。
	if totalCols := len(exportColumnTitles) + len(cols); totalCols > 0 {
		if err := sw.SetColWidth(1, totalCols, 20); err != nil {
			_ = f.Close()
			return nil, "", err
		}
	}
	headers := make([]interface{}, 0, len(exportColumnTitles)+len(cols))
	for _, title := range exportColumnTitles {
		headers = append(headers, excelize.Cell{StyleID: headerStyle, Value: title})
	}
	for _, col := range cols {
		headers = append(headers, excelize.Cell{StyleID: headerStyle, Value: sanitizeExcelCell(col.label)})
	}
	if err := sw.SetRow("A1", headers); err != nil {
		_ = f.Close()
		return nil, "", err
	}
	for index, sub := range submissions {
		row := make([]interface{}, 0, len(headers))
		row = append(row,
			formatLocalTime(sub.CreatedAt),
			formatLocalTime(sub.UpdatedAt),
			sub.Revision,
		)
		for _, col := range cols {
			value, present := sub.Data[col.field]
			if !present || value == nil {
				row = append(row, "")
				continue
			}
			rule := findRuleInSchema(sub.Schema, col.field)
			if rule == nil {
				rule = findRuleInSchema(form.Schema, col.field)
			}
			display := FormatSubmissionValue(rule, value)
			row = append(row, sanitizeExcelCell(display))
		}
		cell, err := excelize.CoordinatesToCellName(1, index+2)
		if err != nil {
			_ = f.Close()
			return nil, "", err
		}
		if err := sw.SetRow(cell, row); err != nil {
			_ = f.Close()
			return nil, "", err
		}
	}
	if err := sw.Flush(); err != nil {
		_ = f.Close()
		return nil, "", err
	}
	return f, fileName, nil
}
