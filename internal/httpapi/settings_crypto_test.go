package httpapi_test

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/apicrypt"
)

// 注：本文件同时提供 settings 加密客户端测试辅助函数，现有 settings 测试通过公共 helper 自动走加密客户端。

// testCryptoParams 是测试客户端解析到的公开加密参数。
type testCryptoParams struct {
	Version   int    `json:"version"`
	KeyID     string `json:"keyId"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"publicKey"`
}

// testEncryptedContext 保存一次加密请求的客户端响应解密上下文。
type testEncryptedContext struct {
	method    string
	path      string
	keyID     string
	requestID string
	respKey   []byte
}

// isEncryptedSettingsRoute 判断路由是否属于强制应用层加密的 settings 接口。
func isEncryptedSettingsRoute(method, path string) bool {
	switch {
	case path == "/api/v1/settings/runtime" && (method == http.MethodGet || method == http.MethodPut):
		return true
	case path == "/api/v1/settings/amap" && method == http.MethodGet:
		return true
	default:
		return false
	}
}

// fetchCryptoParams 通过公开接口获取当前服务端加密参数并校验格式与 no-store。
func (e *env) fetchCryptoParams(t *testing.T, client *http.Client) testCryptoParams {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.baseURL+e.cfg.AdminPath+"/api/v1/crypto/params", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("获取加密参数失败: status=%d body=%s", resp.StatusCode, raw)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("加密参数响应必须 no-store，实际 %q", resp.Header.Get("Cache-Control"))
	}
	var params testCryptoParams
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("解析加密参数失败: %v body=%s", err, raw)
	}
	if params.Version != apicrypt.Version || params.Algorithm != apicrypt.Algorithm || params.KeyID == "" {
		t.Fatalf("加密参数异常: %+v", params)
	}
	pub, err := apicrypt.DecodeBase64URL(params.PublicKey)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		t.Fatalf("服务端公钥格式异常: len=%d err=%v", len(pub), err)
	}
	return params
}

// buildEncryptedSettingsRequest 模拟浏览器客户端生成临时 P-256 密钥并构造加密请求。
func (e *env) buildEncryptedSettingsRequest(t *testing.T, params testCryptoParams, method, path string, body any, csrf bool, headers map[string]string) (*http.Request, testEncryptedContext) {
	t.Helper()
	serverPubRaw, err := apicrypt.DecodeBase64URL(params.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	serverPub, err := apicrypt.ParsePeerPublicKey(serverPubRaw)
	if err != nil {
		t.Fatal(err)
	}
	clientPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := clientPriv.ECDH(serverPub)
	if err != nil {
		t.Fatal(err)
	}
	reqKey, respKey, err := apicrypt.DeriveKeys(shared)
	if err != nil {
		t.Fatal(err)
	}
	clientPub := apicrypt.EncodeBase64URL(clientPriv.PublicKey().Bytes())
	ctx := testEncryptedContext{method: method, path: path, keyID: params.KeyID, respKey: respKey}

	var reqBody io.Reader
	if method == http.MethodGet || method == http.MethodHead {
		ctx.requestID = ""
	} else {
		plaintext, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		requestIDBytes := make([]byte, 16)
		if _, err := rand.Read(requestIDBytes); err != nil {
			t.Fatal(err)
		}
		ctx.requestID = apicrypt.EncodeBase64URL(requestIDBytes)
		ts := time.Now().Unix()
		nonce := make([]byte, apicrypt.NonceSize)
		if _, err := rand.Read(nonce); err != nil {
			t.Fatal(err)
		}
		aad := apicrypt.RequestAAD(method, path, params.KeyID, ctx.requestID, ts)
		ciphertext, err := apicrypt.Encrypt(reqKey, nonce, plaintext, aad)
		if err != nil {
			t.Fatal(err)
		}
		env := apicrypt.RequestEnvelope{
			V:         apicrypt.Version,
			KeyID:     params.KeyID,
			ClientPub: clientPub,
			RequestID: ctx.requestID,
			TS:        ts,
			Nonce:     apicrypt.EncodeBase64URL(nonce),
			Data:      apicrypt.EncodeBase64URL(ciphertext),
		}
		encoded, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		reqBody = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, e.baseURL+e.cfg.AdminPath+path, reqBody)
	if err != nil {
		t.Fatal(err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodGet || method == http.MethodHead {
		req.Header.Set(apicrypt.KeyIDHeader, params.KeyID)
		req.Header.Set(apicrypt.ClientPubHeader, clientPub)
	}
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Origin", e.baseURL)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, ctx
}

// decryptSettingsResponse 解密服务端响应信封并返回解析后的 JSON 与明文。
func decryptSettingsResponse(t *testing.T, ctx testEncryptedContext, status int, raw []byte) (map[string]any, []byte) {
	t.Helper()
	var env apicrypt.ResponseEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("响应不是合法加密信封: %v body=%s", err, raw)
	}
	if env.V != apicrypt.Version {
		t.Fatalf("响应信封版本异常: %+v", env)
	}
	nonce, err := apicrypt.DecodeBase64URL(env.Nonce)
	if err != nil || len(nonce) != apicrypt.NonceSize {
		t.Fatalf("响应 nonce 异常: len=%d err=%v", len(nonce), err)
	}
	data, err := apicrypt.DecodeBase64URL(env.Data)
	if err != nil {
		t.Fatalf("响应密文编码异常: %v", err)
	}
	aad := apicrypt.ResponseAAD(ctx.method, ctx.path, ctx.keyID, status, ctx.requestID)
	plain, err := apicrypt.Decrypt(ctx.respKey, nonce, data, aad)
	if err != nil {
		t.Fatalf("响应解密失败: %v", err)
	}
	var out map[string]any
	if len(bytes.TrimSpace(plain)) > 0 {
		if err := json.Unmarshal(plain, &out); err != nil {
			t.Fatalf("响应解密后不是 JSON: %v plain=%s", err, plain)
		}
	}
	return out, plain
}

// encryptedSettingsCall 通过加密客户端调用 settings 路由并断言响应一定为加密信封。
func (e *env) encryptedSettingsCall(t *testing.T, client *http.Client, method, path string, body any, csrf bool, headers map[string]string, want int) (*http.Response, map[string]any, []byte) {
	t.Helper()
	params := e.fetchCryptoParams(t, client)
	req, ctx := e.buildEncryptedSettingsRequest(t, params, method, path, body, csrf, headers)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, resp.StatusCode, want, raw)
	}
	if resp.Header.Get(apicrypt.EncryptedHeader) != apicrypt.EncryptedHeaderValue {
		t.Fatalf("%s %s 响应缺少加密标识: headers=%v body=%s", method, path, resp.Header, raw)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("%s %s 加密响应必须 no-store，实际 %q", method, path, cc)
	}
	out, _ := decryptSettingsResponse(t, ctx, resp.StatusCode, raw)
	return resp, out, raw
}

// TestCryptoParamsAnonymousAndNoStore 验证公开加密参数接口匿名可读、no-store 且两次读取 keyId 稳定。
func TestCryptoParamsAnonymousAndNoStore(t *testing.T) {
	e := newEnv(t)
	anon := e.publicClient()
	first := e.fetchCryptoParams(t, anon)
	second := e.fetchCryptoParams(t, anon)
	if first != second {
		t.Fatalf("同一进程内加密参数应保持稳定: first=%+v second=%+v", first, second)
	}
}

// TestSettingsRoutesRejectPlaintext 验证三个敏感 settings 接口收到明文请求时返回明确 crypto_required，不返回敏感数据。
func TestSettingsRoutesRejectPlaintext(t *testing.T) {
	e := newEnv(t)

	// GET runtime / amap 缺少加密头 -> 400 crypto_required。
	for _, path := range []string{"/api/v1/settings/runtime", "/api/v1/settings/amap"} {
		resp := e.do(t, e.req(http.MethodGet, path, nil, false))
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("明文 GET %s 应返回 400，实际 %d body=%s", path, resp.StatusCode, raw)
		}
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if body["code"] != "crypto_required" {
			t.Fatalf("明文 GET %s 错误码异常: %s", path, raw)
		}
		if resp.Header.Get(apicrypt.EncryptedHeader) != "" {
			t.Fatalf("明文 GET %s 不应带加密响应标识", path)
		}
	}

	// PUT runtime 发送明文字段 -> 400 crypto_required，且配置未写入。
	plainBody := map[string]any{"amapJsApiKey": "plain-amap-key-should-not-save", "amapSecurityJsCode": "plain-secret"}
	resp := e.do(t, e.req(http.MethodPut, "/api/v1/settings/runtime", plainBody, true))
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("明文 PUT 应返回 400，实际 %d body=%s", resp.StatusCode, raw)
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if body["code"] != "crypto_required" {
		t.Fatalf("明文 PUT 错误码异常: %s", raw)
	}
	if strings.Contains(string(raw), "plain-amap-key-should-not-save") {
		t.Fatalf("明文 PUT 错误响应泄露了请求内容: %s", raw)
	}
}

// TestSettingsCryptoEnvelopeAndNoPlaintextLeak 验证加密响应信封、响应头、无明文泄露以及业务错误同样加密。
func TestSettingsCryptoEnvelopeAndNoPlaintextLeak(t *testing.T) {
	e := newEnv(t)
	amapKey := "crypto-test-amap-key-123456"
	amapCode := "crypto-test-security-code-abcdef"
	s3Secret := "crypto-test-s3-secret-987654"

	// 保存配置：请求/响应 wire 均为密文，无敏感明文。
	_, saved, rawSaved := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"amapJsApiKey": amapKey, "amapSecurityJsCode": amapCode,
		"s3Endpoint": "https://s3.example.com", "s3Region": "us-east-1",
		"s3Bucket": "crypto-bucket", "s3AccessKeyId": "AKIA-CRYPTO-123", "s3SecretAccessKey": s3Secret,
	}, true, http.StatusOK)
	if saved["amap"].(map[string]any)["hasJsApiKey"] != true {
		t.Fatalf("解密后保存视图异常: %+v", saved)
	}
	for _, secret := range []string{amapKey, amapCode, s3Secret, "AKIA-CRYPTO-123"} {
		if strings.Contains(string(rawSaved), secret) {
			t.Fatalf("PUT 响应 wire 泄露明文 %q: %s", secret, rawSaved)
		}
	}

	// GET runtime：wire 密文，解密后为掩码视图。
	resp, got, rawGot := e.adminCall(t, http.MethodGet, "/api/v1/settings/runtime", nil, false, http.StatusOK)
	if got["s3"].(map[string]any)["bucket"] != "crypto-bucket" {
		t.Fatalf("GET runtime 解密内容异常: %+v", got)
	}
	for _, secret := range []string{amapKey, amapCode, s3Secret} {
		if strings.Contains(string(rawGot), secret) {
			t.Fatalf("GET runtime wire 泄露明文 %q: %s", secret, rawGot)
		}
	}
	if resp.Header.Get("Content-Type") == "" || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("加密响应 Content-Type 异常: %q", resp.Header.Get("Content-Type"))
	}

	// GET amap：解密后返回明文 Key 给具备权限的登录用户，但 wire 密文不含明文。
	_, amapPlain, rawAmap := e.adminCall(t, http.MethodGet, "/api/v1/settings/amap", nil, false, http.StatusOK)
	if amapPlain["jsApiKey"] != amapKey || amapPlain["securityJsCode"] != amapCode {
		t.Fatalf("GET amap 解密内容异常: %+v", amapPlain)
	}
	if strings.Contains(string(rawAmap), amapKey) || strings.Contains(string(rawAmap), amapCode) {
		t.Fatalf("GET amap wire 泄露明文: %s", rawAmap)
	}

	// 业务参数校验失败（400 invalid_argument）同样加密返回，前端能显示错误码。
	_, errBody, rawErr := e.adminCall(t, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"amapJsApiKey": "bad key with space",
	}, true, http.StatusBadRequest)
	if errBody["code"] != "invalid_argument" {
		t.Fatalf("加密业务错误响应异常: %s", rawErr)
	}
}

// TestSettingsCryptoReplayExpiredTamperAndKeyMismatch 验证重放、过期、篡改与 keyId 不匹配的错误码。
func TestSettingsCryptoReplayExpiredTamperAndKeyMismatch(t *testing.T) {
	e := newEnv(t)
	params := e.fetchCryptoParams(t, e.client)

	// 构造一次合法 PUT，然后重放同一信封 -> 409 crypto_replay。
	req, _, encoded := e.buildRawEncryptedRequest(t, params, http.MethodPut, "/api/v1/settings/runtime", map[string]any{
		"clearAmapJsApiKey": true,
	}, true, nil, true)
	firstResp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	firstRaw, _ := io.ReadAll(firstResp.Body)
	firstResp.Body.Close()
	if firstResp.StatusCode != http.StatusOK {
		t.Fatalf("首次加密 PUT 失败: %d %s", firstResp.StatusCode, firstRaw)
	}
	replayReq, err := http.NewRequest(http.MethodPut, e.baseURL+e.cfg.AdminPath+"/api/v1/settings/runtime", bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	replayReq.Header.Set("Content-Type", "application/json")
	replayReq.Header.Set("X-Requested-With", "fetch")
	replayReq.Header.Set("Origin", e.baseURL)
	replayResp, err := e.client.Do(replayReq)
	if err != nil {
		t.Fatal(err)
	}
	replayRaw, _ := io.ReadAll(replayResp.Body)
	replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusConflict || !strings.Contains(string(replayRaw), `"crypto_replay"`) {
		t.Fatalf("重放应返回 409 crypto_replay: %d %s", replayResp.StatusCode, replayRaw)
	}

	// 时间戳过期 -> 400 crypto_expired（直接用旧 ts 构造信封）。
	expiredResp := e.doRawEncryptedEnvelope(t, params, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, func(env *apicrypt.RequestEnvelope) {
		env.TS = time.Now().Add(-10 * time.Minute).Unix()
	}, true)
	if expiredResp.StatusCode != http.StatusBadRequest || !strings.Contains(string(expiredResp.Body), `"crypto_expired"`) {
		t.Fatalf("过期时间戳应返回 400 crypto_expired: %d %s", expiredResp.StatusCode, expiredResp.Body)
	}

	// 密文篡改 -> 400 crypto_invalid。
	tamperedResp := e.doRawEncryptedEnvelope(t, params, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, func(env *apicrypt.RequestEnvelope) {
		data, _ := apicrypt.DecodeBase64URL(env.Data)
		data[0] ^= 0xff
		env.Data = apicrypt.EncodeBase64URL(data)
	}, true)
	if tamperedResp.StatusCode != http.StatusBadRequest || !strings.Contains(string(tamperedResp.Body), `"crypto_invalid"`) {
		t.Fatalf("密文篡改应返回 400 crypto_invalid: %d %s", tamperedResp.StatusCode, tamperedResp.Body)
	}

	// AAD 中的请求路径与加密时不一致（把 runtime 密文发到不匹配路由不可行，改为篡改 requestId 字段）。
	aadTamperedResp := e.doRawEncryptedEnvelope(t, params, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, func(env *apicrypt.RequestEnvelope) {
		env.RequestID = env.RequestID + "-tampered"
	}, true)
	if aadTamperedResp.StatusCode != http.StatusBadRequest || !strings.Contains(string(aadTamperedResp.Body), `"crypto_invalid"`) {
		t.Fatalf("AAD 不匹配应返回 400 crypto_invalid: %d %s", aadTamperedResp.StatusCode, aadTamperedResp.Body)
	}

	// keyId 不匹配（模拟服务重启）-> 明文 409 crypto_key_mismatch，携带当前 keyId。
	stale := params
	stale.KeyID = "stale-key-id"
	{
		clientPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
		req, _ := e.buildEncryptedSettingsRequest(t, stale, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil)
		// buildEncryptedSettingsRequest 会用 stale.KeyID 作为头/协商标识，但派生密钥仍基于当前公钥；
		// 服务端应先校验 keyId 并返回当前 keyId。
		_ = clientPriv
		resp, err := e.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("旧 keyId GET 应返回 409，实际 %d %s", resp.StatusCode, raw)
		}
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if body["code"] != "crypto_key_mismatch" || body["keyId"] != params.KeyID {
			t.Fatalf("keyId 不匹配响应异常: %s", raw)
		}
		if resp.Header.Get(apicrypt.EncryptedHeader) != "" {
			t.Fatalf("keyId 不匹配响应应为明文小 JSON")
		}
	}
	{
		stalePut := stale
		resp := e.doRawEncryptedEnvelope(t, stalePut, http.MethodPut, "/api/v1/settings/runtime", map[string]any{}, true, nil, false)
		if resp.StatusCode != http.StatusConflict || !strings.Contains(string(resp.Body), `"crypto_key_mismatch"`) || !strings.Contains(string(resp.Body), params.KeyID) {
			t.Fatalf("旧 keyId PUT 应返回 409 明文当前 keyId: %d %s", resp.StatusCode, resp.Body)
		}
	}
}

// TestSettingsCryptoPermissionsRemainEncrypted 验证加密握手成功后未登录/无权限仍按原权限返回并加密错误响应。
func TestSettingsCryptoPermissionsRemainEncrypted(t *testing.T) {
	e := newEnv(t)
	anon := e.publicClient()
	resp, out, raw := e.publicCall(t, anon, http.MethodGet, "/api/v1/settings/runtime", nil, false, nil, http.StatusUnauthorized)
	if resp.Header.Get(apicrypt.EncryptedHeader) != apicrypt.EncryptedHeaderValue {
		t.Fatalf("未登录错误响应用于加密")
	}
	if out["code"] != "unauthorized" {
		t.Fatalf("未登录解密错误码异常: %s", raw)
	}
	if strings.Contains(string(raw), `"unauthorized"`) {
		t.Fatalf("未登录响应 wire 不应出现明文错误 JSON: %s", raw)
	}
}

// rawCryptoResponse 保存明文协议错误响应，便于断言状态码与 JSON 错误码。
type rawCryptoResponse struct {
	StatusCode int
	Body       []byte
	Header     http.Header
}

// buildRawEncryptedRequest 构造可控的加密信封请求，返回请求对象、响应解密上下文与信封编码字节。
func (e *env) buildRawEncryptedRequest(t *testing.T, params testCryptoParams, method, path string, body any, csrf bool, mutate func(*apicrypt.RequestEnvelope), useHeaders bool) (*http.Request, testEncryptedContext, []byte) {
	t.Helper()
	serverPubRaw, err := apicrypt.DecodeBase64URL(params.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	serverPub, err := apicrypt.ParsePeerPublicKey(serverPubRaw)
	if err != nil {
		t.Fatal(err)
	}
	clientPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := clientPriv.ECDH(serverPub)
	if err != nil {
		t.Fatal(err)
	}
	reqKey, respKey, err := apicrypt.DeriveKeys(shared)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	reqIDBytes := make([]byte, 16)
	_, _ = rand.Read(reqIDBytes)
	requestID := apicrypt.EncodeBase64URL(reqIDBytes)
	ts := time.Now().Unix()
	nonce := make([]byte, apicrypt.NonceSize)
	_, _ = rand.Read(nonce)
	aad := apicrypt.RequestAAD(method, path, params.KeyID, requestID, ts)
	ciphertext, err := apicrypt.Encrypt(reqKey, nonce, plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}
	env := apicrypt.RequestEnvelope{
		V:         apicrypt.Version,
		KeyID:     params.KeyID,
		ClientPub: apicrypt.EncodeBase64URL(clientPriv.PublicKey().Bytes()),
		RequestID: requestID,
		TS:        ts,
		Nonce:     apicrypt.EncodeBase64URL(nonce),
		Data:      apicrypt.EncodeBase64URL(ciphertext),
	}
	if mutate != nil {
		mutate(&env)
	}
	encoded, _ := json.Marshal(env)
	req, err := http.NewRequest(method, e.baseURL+e.cfg.AdminPath+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if useHeaders {
		// 同时带请求头以便服务端若按 GET 读取也能解析；PUT 以信封为准。
		req.Header.Set(apicrypt.KeyIDHeader, env.KeyID)
		req.Header.Set(apicrypt.ClientPubHeader, env.ClientPub)
	}
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Origin", e.baseURL)
	}
	ctx := testEncryptedContext{method: method, path: path, keyID: env.KeyID, requestID: env.RequestID, respKey: respKey}
	return req, ctx, encoded
}

// doRawEncryptedEnvelope 构造可控的加密信封请求并返回原始响应，不要求响应必须加密。
func (e *env) doRawEncryptedEnvelope(t *testing.T, params testCryptoParams, method, path string, body any, csrf bool, mutate func(*apicrypt.RequestEnvelope), useHeaders bool) rawCryptoResponse {
	t.Helper()
	req, _, _ := e.buildRawEncryptedRequest(t, params, method, path, body, csrf, mutate, useHeaders)
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return rawCryptoResponse{StatusCode: resp.StatusCode, Body: raw, Header: resp.Header}
}
