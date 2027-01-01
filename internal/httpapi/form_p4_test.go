package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

var pngSignature = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}

func fetchRaw(t *testing.T, e *env, path string) (*http.Response, []byte) {
	t.Helper()
	resp := e.do(t, e.req(http.MethodGet, path, nil, false))
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func assertPNGResponse(t *testing.T, resp *http.Response, data []byte, wantName string) {
	t.Helper()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("二维码状态=%d want=200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("二维码 Content-Type=%q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, wantName) {
		t.Fatalf("二维码 Content-Disposition=%q want contains %q", cd, wantName)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "private") {
		t.Fatalf("二维码 Cache-Control=%q", cc)
	}
	if len(data) == 0 || !bytes.HasPrefix(data, pngSignature) {
		t.Fatalf("二维码响应不是有效 PNG，len=%d", len(data))
	}
}

func TestAdminFormShortLinkQRCodeLifecycle(t *testing.T) {
	e := newEnvWithConfig(t, "", func(cfg *config.Config) {
		cfg.PublicBaseURL = "https://admin.example.com"
	})
	ctx := context.Background()
	form, raw := e.createHTTPForm(t, map[string]any{
		"name": "短链表单", "description": "公开表单", "schema": httpFormSchema(),
		"status": 1, "password": "secret123", "createShortLink": true, "domainId": 1,
	})
	assertNoSecretFields(t, raw, "secret123", "passwordHash", "password_hash", "$2a$", "$2b$")
	formID := int64(form["id"].(float64))
	publicID := form["publicId"].(string)
	linkID := int64(form["linkId"].(float64))
	wantPublicURL := "https://admin.example.com/form/" + publicID
	if form["publicUrl"] != wantPublicURL {
		t.Fatalf("publicUrl=%v want=%s", form["publicUrl"], wantPublicURL)
	}
	if form["passwordEnabled"] != true || form["hasPassword"] != true {
		t.Fatalf("密码状态字段异常: %v", form)
	}
	if form["domainId"].(float64) != 1 || int64(form["linkId"].(float64)) != linkID {
		t.Fatalf("表单关联字段异常: %v", form)
	}
	shortURL, _ := form["shortUrl"].(string)
	if !strings.HasPrefix(shortURL, "https://s1.test/") {
		t.Fatalf("shortUrl=%q", shortURL)
	}
	domainObj, _ := form["domain"].(map[string]any)
	if domainObj == nil || domainObj["host"] != "s1.test" {
		t.Fatalf("表单域名信息异常: %v", form["domain"])
	}

	link, err := e.store.GetLink(ctx, linkID)
	if err != nil {
		t.Fatal(err)
	}
	if link.Mode != model.LinkModeRedirect || link.TargetURL != wantPublicURL || link.ShortURL != shortURL || link.Title != "短链表单" {
		t.Fatalf("关联短链异常: %+v", link)
	}
	ops, _, err := e.store.ListLinkOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpCreate, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	foundCreateOp := false
	for _, op := range ops {
		if op.TargetURL == wantPublicURL && op.DomainHost == "s1.test" && op.Title == "短链表单" {
			foundCreateOp = true
		}
	}
	if !foundCreateOp {
		t.Fatalf("未找到表单短链创建操作日志: %+v", ops)
	}

	// 表单列表与详情都返回公开链接、短链、域名与密码状态。
	list, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=10", nil, http.StatusOK)
	items := list["items"].([]any)
	if len(items) == 0 {
		t.Fatal("表单列表为空")
	}
	listForm := items[0].(map[string]any)
	if listForm["publicUrl"] != wantPublicURL || listForm["shortUrl"] != shortURL || listForm["passwordEnabled"] != true {
		t.Fatalf("列表缺少公开展示字段: %v", listForm)
	}
	got, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	if got["form"].(map[string]any)["shortUrl"] != shortURL {
		t.Fatalf("详情缺少短链字段: %v", got)
	}

	// 二维码：尺寸参数生效，优先短链内容；停用短链后回退公开链接，PNG 内容应变化。
	resp, qrLinked := fetchRaw(t, e, "/api/v1/forms/"+itoa64(formID)+"/qrcode?size=256")
	assertPNGResponse(t, resp, qrLinked, "qrcode-form-"+itoa64(formID)+".png")
	e.adminJSON(t, http.MethodPost, "/api/v1/links/"+itoa64(linkID)+"/status", map[string]any{"status": 0}, http.StatusOK)
	resp, qrFallback := fetchRaw(t, e, "/api/v1/forms/"+itoa64(formID)+"/qrcode?size=256")
	assertPNGResponse(t, resp, qrFallback, "qrcode-form-"+itoa64(formID)+".png")
	if bytes.Equal(qrLinked, qrFallback) {
		t.Fatal("停用短链后二维码内容未回退到公开链接")
	}
	e.adminJSON(t, http.MethodPost, "/api/v1/links/"+itoa64(linkID)+"/status", map[string]any{"status": 1}, http.StatusOK)

	// 停用表单：管理端详情与二维码仍可用，公开页 410，关联短链保留。
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formID), map[string]any{"status": 0}, http.StatusOK)
	got, _ = e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	if got["form"].(map[string]any)["status"].(float64) != 0 {
		t.Fatalf("停用表单状态异常: %v", got)
	}
	resp, disabledQR := fetchRaw(t, e, "/api/v1/forms/"+itoa64(formID)+"/qrcode?size=128")
	assertPNGResponse(t, resp, disabledQR, "qrcode-form-"+itoa64(formID)+".png")
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/"+publicID, nil, false, nil, http.StatusGone)
	if stillLink, err := e.store.GetLink(ctx, linkID); err != nil || stillLink.Status != 1 {
		t.Fatalf("停用表单不应删除或停用短链: %+v err=%v", stillLink, err)
	}
	shortResp := e.shortGet(t, "s1.test", "/"+link.Code)
	if shortResp.StatusCode != http.StatusFound {
		shortResp.Body.Close()
		t.Fatalf("停用表单后短链仍应跳转到公开页: status=%d", shortResp.StatusCode)
	}
	if loc := shortResp.Header.Get("Location"); loc != wantPublicURL {
		shortResp.Body.Close()
		t.Fatalf("短链跳转目标=%q want=%q", loc, wantPublicURL)
	}
	shortResp.Body.Close()

	// 删除表单：关联短链一并删除并记录操作日志，表单/二维码/短链均不可再访问。
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formID), nil, http.StatusOK)
	if _, err := e.store.GetLink(ctx, linkID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单应删除关联短链: err=%v", err)
	}
	delOps, _, err := e.store.ListLinkOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpDelete, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	foundDeleteOp := false
	for _, op := range delOps {
		if op.LinkID != nil && *op.LinkID == linkID && op.Code == link.Code {
			foundDeleteOp = true
		}
	}
	if !foundDeleteOp {
		t.Fatalf("删除表单未记录短链删除日志: %+v", delOps)
	}
	resp, _ = fetchRaw(t, e, "/api/v1/forms/"+itoa64(formID)+"/qrcode")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("删除表单后二维码状态=%d want=404", resp.StatusCode)
	}
	deleteShortResp := e.shortGet(t, "s1.test", "/"+link.Code)
	deleteShortResp.Body.Close()
	if deleteShortResp.StatusCode != http.StatusNotFound {
		t.Fatalf("删除表单后短链状态=%d want=404", deleteShortResp.StatusCode)
	}
	e.publicCall(t, e.publicClient(), http.MethodGet, "/api/v1/public/forms/"+publicID, nil, false, nil, http.StatusNotFound)
}

func TestAdminFormQRCodeWithoutShortLinkAndRollback(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	form, _ := e.createHTTPForm(t, map[string]any{
		"name": "无短链表单", "schema": httpFormSchema(), "status": 1,
	})
	formID := int64(form["id"].(float64))
	publicURL, _ := form["publicUrl"].(string)
	if publicURL != e.baseURL+"/form/"+form["publicId"].(string) {
		t.Fatalf("默认 publicUrl=%q want 请求协议+Host", publicURL)
	}
	if _, ok := form["shortUrl"]; ok {
		t.Fatalf("无短链表单不应返回 shortUrl: %v", form)
	}
	resp, data := fetchRaw(t, e, "/api/v1/forms/"+itoa64(formID)+"/qrcode")
	assertPNGResponse(t, resp, data, "qrcode-form-"+itoa64(formID)+".png")

	// 管理端默认信任代理时，publicUrl 按转发头推断。
	req, err := http.NewRequest(http.MethodGet, e.baseURL+e.cfg.AdminPath+"/api/v1/forms/"+itoa64(formID), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "public.example.com")
	resp = e.do(t, req)
	var detail map[string]any
	_ = decodeJSONBody(t, resp, &detail)
	if detail["form"].(map[string]any)["publicUrl"] != "https://public.example.com/form/"+form["publicId"].(string) {
		t.Fatalf("可信代理转发头未生效: %v", detail)
	}

	// 关闭 trustProxy 后忽略转发头，仍使用直连请求 Host 与协议。
	untrusted := newEnvWithConfig(t, "", func(cfg *config.Config) { cfg.TrustProxy = false })
	uForm, _ := untrusted.createHTTPForm(t, map[string]any{
		"name": "不信任代理表单", "schema": httpFormSchema(), "status": 1,
	})
	uID := int64(uForm["id"].(float64))
	uReq, err := http.NewRequest(http.MethodGet, untrusted.baseURL+untrusted.cfg.AdminPath+"/api/v1/forms/"+itoa64(uID), nil)
	if err != nil {
		t.Fatal(err)
	}
	uReq.Header.Set("X-Forwarded-Proto", "https")
	uReq.Header.Set("X-Forwarded-Host", "evil.example.com")
	uResp := untrusted.do(t, uReq)
	var uDetail map[string]any
	_ = decodeJSONBody(t, uResp, &uDetail)
	if uDetail["form"].(map[string]any)["publicUrl"] != untrusted.baseURL+"/form/"+uForm["publicId"].(string) {
		t.Fatalf("trustProxy=false 时不应采用转发头: %v", uDetail)
	}

	// Host（或可信代理的 X-Forwarded-Host）含路径等非法字符时拒绝推断公开地址，不生成相对地址。
	badReq, err := http.NewRequest(http.MethodGet, e.baseURL+e.cfg.AdminPath+"/api/v1/forms/"+itoa64(formID), nil)
	if err != nil {
		t.Fatal(err)
	}
	badReq.Header.Set("X-Forwarded-Host", "bad/host")
	badResp := e.do(t, badReq)
	var badDetail map[string]any
	_ = decodeJSONBody(t, badResp, &badDetail)
	if got, ok := badDetail["form"].(map[string]any)["publicUrl"]; ok && got != "" {
		t.Fatalf("非法 Host 不应生成 publicUrl: %v", got)
	}
	// 非法转发 Host 在写接口会被同源校验或公开地址校验拒绝，且不会产生表单。
	beforeBadHost, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=1", nil, http.StatusOK)
	badCreateReq := e.req(http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "非法Host短链表单", "schema": httpFormSchema(), "createShortLink": true, "domainId": 1,
	}, true)
	badCreateReq.Header.Set("X-Forwarded-Host", "bad/host")
	badCreateResp := e.do(t, badCreateReq)
	badCreateResp.Body.Close()
	if badCreateResp.StatusCode != http.StatusBadRequest && badCreateResp.StatusCode != http.StatusForbidden {
		t.Fatalf("非法 Host 创建短链表单状态=%d want 400/403", badCreateResp.StatusCode)
	}
	afterBadHost, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=1", nil, http.StatusOK)
	if afterBadHost["total"].(float64) != beforeBadHost["total"].(float64) {
		t.Fatalf("非法 Host 创建失败后表单数变化: before=%v after=%v", beforeBadHost["total"], afterBadHost["total"])
	}

	// 缺少域名与域名不存在时创建失败并回滚，不留下空表单。
	before, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=1", nil, http.StatusOK)
	beforeTotal := before["total"].(float64)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "缺域名短链表单", "schema": httpFormSchema(), "createShortLink": true,
	}, http.StatusBadRequest)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "坏域名短链表单", "schema": httpFormSchema(), "createShortLink": true, "domainId": 999999,
	}, http.StatusBadRequest)
	after, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms?page=1&pageSize=1", nil, http.StatusOK)
	if after["total"].(float64) != beforeTotal {
		t.Fatalf("短链创建失败后表单未回滚: before=%v after=%v", beforeTotal, after["total"])
	}
	ops, _, err := e.store.ListLinkOperations(ctx, store.LinkOperationFilter{Action: model.LinkOpCreate, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if strings.Contains(op.Title, "坏域名短链表单") || strings.Contains(op.Title, "缺域名短链表单") {
			t.Fatalf("失败的表单创建不应留下短链日志: %+v", op)
		}
	}
}

func TestFormShortLinkQRCodePermissionsAndCascade(t *testing.T) {
	e := newEnvWithConfig(t, "", func(cfg *config.Config) { cfg.PublicBaseURL = "https://admin.example.com" })
	adminForm, _ := e.createHTTPForm(t, map[string]any{
		"name": "管理员表单", "schema": httpFormSchema(), "status": 1, "createShortLink": true, "domainId": 1,
	})
	adminFormID := int64(adminForm["id"].(float64))

	// 匿名访问二维码接口返回 401。
	anonResp, err := http.Get(e.baseURL + e.cfg.AdminPath + "/api/v1/forms/" + itoa64(adminFormID) + "/qrcode")
	if err != nil {
		t.Fatal(err)
	}
	anonResp.Body.Close()
	if anonResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("匿名二维码状态=%d want=401", anonResp.StatusCode)
	}

	// 运营：可读模板、可管理表单并生成短链、可用二维码，但不能写模板。
	e.createTestUser(t, "operator1", "operator", "operatorpass123")
	e.logout(t)
	e.login(t, "operator1", "operatorpass123")
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates", nil, http.StatusOK)
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "运营模板", "schema": httpFormSchema()}, http.StatusForbidden)
	resp, body := fetchRaw(t, e, "/api/v1/forms/"+itoa64(adminFormID)+"/qrcode")
	assertPNGResponse(t, resp, body, "qrcode-form-"+itoa64(adminFormID)+".png")
	opForm, _ := e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "运营短链表单", "schema": httpFormSchema(), "status": 1, "createShortLink": true, "domainId": 1,
	}, http.StatusCreated)
	opTpl := opForm["form"].(map[string]any)
	opFormID := int64(opTpl["id"].(float64))
	opLinkID := int64(opTpl["linkId"].(float64))
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(opFormID), map[string]any{"description": "运营修改"}, http.StatusOK)

	// 只读角色：可查表单/模板与二维码，所有写操作 403。
	e.logout(t)
	e.login(t, "viewer", "viewerpassword")
	e.adminJSON(t, http.MethodGet, "/api/v1/form-templates", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms", nil, http.StatusOK)
	e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(adminFormID), nil, http.StatusOK)
	resp, body = fetchRaw(t, e, "/api/v1/forms/"+itoa64(adminFormID)+"/qrcode")
	assertPNGResponse(t, resp, body, "qrcode-form-"+itoa64(adminFormID)+".png")
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "只读模板", "schema": httpFormSchema()}, http.StatusForbidden)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"name": "只读表单", "schema": httpFormSchema()}, http.StatusForbidden)
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(adminFormID), map[string]any{"name": "改名"}, http.StatusForbidden)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(adminFormID), nil, http.StatusForbidden)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(adminFormID)+"/password", map[string]any{"password": "secret123"}, http.StatusForbidden)

	// 自定义角色有 form:write/domain:read 但没有 link:write：
	// 普通建表单成功，勾选生成短链被拒绝。
	customRole := &model.Role{Code: "form_only_write", Name: "表单运营", Permissions: []string{"form:read", "form:write", "domain:read"}}
	if err := e.store.CreateRole(context.Background(), customRole); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("formonlypass123")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateUser(context.Background(), &model.User{
		Username: "formonly", PasswordHash: hash, DisplayName: "表单运营", RoleID: customRole.ID, Status: 1,
	}); err != nil {
		t.Fatal(err)
	}
	e.logout(t)
	e.login(t, "formonly", "formonlypass123")
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{"name": "普通表单", "schema": httpFormSchema()}, http.StatusCreated)
	e.adminJSON(t, http.MethodPost, "/api/v1/forms", map[string]any{
		"name": "无短链权限表单", "schema": httpFormSchema(), "createShortLink": true, "domainId": 1,
	}, http.StatusForbidden)

	// 管理员可全管，并可删除运营创建的表单（其关联短链随表单一起清理）。
	e.logout(t)
	e.login(t, "admin", "devpassword123")
	e.adminJSON(t, http.MethodPost, "/api/v1/form-templates", map[string]any{"name": "管理员模板", "schema": httpFormSchema()}, http.StatusCreated)
	e.adminJSON(t, http.MethodPut, "/api/v1/forms/"+itoa64(adminFormID)+"/password", map[string]any{"password": "secret123"}, http.StatusOK)

	// 篡改 linkId 指向他人短链时，详情不泄露该短链，删除表单也不会级联删除他人短链。
	foreignForm, _ := e.createHTTPForm(t, map[string]any{"name": "跨账号短链表单", "schema": httpFormSchema(), "status": 1})
	foreignFormID := int64(foreignForm["id"].(float64))
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(foreignFormID), map[string]any{"linkId": opLinkID, "domainId": 1}, http.StatusOK)
	foreignDetail, _ := e.adminJSON(t, http.MethodGet, "/api/v1/forms/"+itoa64(foreignFormID), nil, http.StatusOK)
	foreignTpl := foreignDetail["form"].(map[string]any)
	if got, ok := foreignTpl["shortUrl"]; ok && got != "" {
		t.Fatalf("跨账号关联不应返回 shortUrl: %v", foreignTpl)
	}
	resp, body = fetchRaw(t, e, "/api/v1/forms/"+itoa64(foreignFormID)+"/qrcode")
	assertPNGResponse(t, resp, body, "qrcode-form-"+itoa64(foreignFormID)+".png")
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(foreignFormID), nil, http.StatusOK)
	if _, err := e.store.GetLink(context.Background(), opLinkID); err != nil {
		t.Fatalf("删除表单不应级联删除他人的短链: err=%v", err)
	}
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(opFormID), nil, http.StatusOK)
	if _, err := e.store.GetLink(context.Background(), opLinkID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("管理员删除他人表单应清理关联短链: err=%v", err)
	}
}

func TestFormDeleteKeepsUnrelatedSameOwnerLink(t *testing.T) {
	e := newEnvWithConfig(t, "", func(cfg *config.Config) { cfg.PublicBaseURL = "https://admin.example.com" })
	ctx := context.Background()
	formA, _ := e.createHTTPForm(t, map[string]any{
		"name": "表单A", "schema": httpFormSchema(), "status": 1, "createShortLink": true, "domainId": 1,
	})
	formAID := int64(formA["id"].(float64))
	linkID := int64(formA["linkId"].(float64))
	formB, _ := e.createHTTPForm(t, map[string]any{"name": "表单B", "schema": httpFormSchema(), "status": 1})
	formBID := int64(formB["id"].(float64))
	e.adminJSON(t, http.MethodPatch, "/api/v1/forms/"+itoa64(formBID), map[string]any{"linkId": linkID, "domainId": 1}, http.StatusOK)
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formBID), nil, http.StatusOK)
	if _, err := e.store.GetLink(ctx, linkID); err != nil {
		t.Fatalf("删除表单B不应删除同账号但目标不匹配的短链: err=%v", err)
	}
	e.adminJSON(t, http.MethodDelete, "/api/v1/forms/"+itoa64(formAID), nil, http.StatusOK)
	if _, err := e.store.GetLink(ctx, linkID); !model.Is(err, model.ErrNotFound) {
		t.Fatalf("删除表单A应清理其关联短链: err=%v", err)
	}
}

func decodeJSONBody(t *testing.T, resp *http.Response, out any) error {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态=%d body=%s", resp.StatusCode, data)
	}
	return json.Unmarshal(data, out)
}
