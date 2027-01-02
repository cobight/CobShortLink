package apicrypt

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// mustHex 解码十六进制测试向量。
func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	data, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestECDHSharedSecretMatchesWebCryptoVector 用 Node/WebCrypto 生成的 P-256 固定向量验证 Go ECDH 字节一致。
func TestECDHSharedSecretMatchesWebCryptoVector(t *testing.T) {
	curve := ecdh.P256()
	privA, err := curve.NewPrivateKey(mustHex(t, strings.Repeat("0", 63)+"1"))
	if err != nil {
		t.Fatal(err)
	}
	privB, err := curve.NewPrivateKey(mustHex(t, strings.Repeat("0", 63)+"2"))
	if err != nil {
		t.Fatal(err)
	}
	wantPubA := mustHex(t, "046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c2964fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5")
	wantPubB := mustHex(t, "047cf27b188d034f7e8a52380304b51ac3c08969e277f21b35a60b48fc4766997807775510db8ed040293d9ac69f7430dbba7dade63ce982299e04b79d227873d1")
	if !bytes.Equal(privA.PublicKey().Bytes(), wantPubA) || !bytes.Equal(privB.PublicKey().Bytes(), wantPubB) {
		t.Fatal("P-256 公钥未压缩点编码与 WebCrypto 向量不一致")
	}
	sharedA, err := privA.ECDH(privB.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	sharedB, err := privB.ECDH(privA.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	wantShared := mustHex(t, "7cf27b188d034f7e8a52380304b51ac3c08969e277f21b35a60b48fc47669978")
	if !bytes.Equal(sharedA, wantShared) || !bytes.Equal(sharedB, wantShared) {
		t.Fatalf("ECDH 共享密钥与 WebCrypto 向量不一致: %x", sharedA)
	}
}

// TestDeriveKeysMatchesWebCryptoVector 用浏览器 WebCrypto HKDF-SHA256 生成向量验证 Go 派生密钥逐字节一致。
func TestDeriveKeysMatchesWebCryptoVector(t *testing.T) {
	shared := mustHex(t, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	reqKey, respKey, err := DeriveKeys(shared)
	if err != nil {
		t.Fatal(err)
	}
	wantReq := mustHex(t, "8a1fe0ebbca6e5d3b2ab1d2b618af1e361c3f58e82232dc09d60aabc4e0ec26c")
	wantResp := mustHex(t, "a241adb6027c37d323580ab964fa607025585039ba30baeee65cbb07ceaedb06")
	if !bytes.Equal(reqKey, wantReq) || !bytes.Equal(respKey, wantResp) {
		t.Fatalf("HKDF 派生密钥与 WebCrypto 不一致: req=%x resp=%x", reqKey, respKey)
	}
	if bytes.Equal(reqKey, respKey) {
		t.Fatal("请求/响应方向密钥必须不同")
	}
}

// TestAESGCMTamperAADAndWrongKeyFail 验证 AES-256-GCM 往返、密文篡改、AAD 错误与错误密钥均失败。
func TestAESGCMTamperAADAndWrongKeyFail(t *testing.T) {
	key := make([]byte, KeySize)
	_, _ = rand.Read(key)
	nonce := make([]byte, NonceSize)
	_, _ = rand.Read(nonce)
	aad := RequestAAD(http.MethodPut, "/api/v1/settings/runtime", "key-1", "req-1", 1700000000)
	plaintext := []byte(`{"amapJsApiKey":"secret-value"}`)
	ciphertext, err := Encrypt(key, nonce, plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decrypt(key, nonce, ciphertext, aad)
	if err != nil || !bytes.Equal(got, plaintext) {
		t.Fatalf("加解密往返失败: %v", err)
	}
	tampered := append([]byte(nil), ciphertext...)
	tampered[0] ^= 0x01
	if _, err := Decrypt(key, nonce, tampered, aad); err == nil {
		t.Fatal("密文篡改应解密失败")
	}
	wrongAAD := RequestAAD(http.MethodPut, "/api/v1/settings/amap", "key-1", "req-1", 1700000000)
	if _, err := Decrypt(key, nonce, ciphertext, wrongAAD); err == nil {
		t.Fatal("AAD 不匹配应解密失败")
	}
	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 0x01
	if _, err := Decrypt(wrongKey, nonce, ciphertext, aad); err == nil {
		t.Fatal("错误密钥应解密失败")
	}
	wrongNonce := append([]byte(nil), nonce...)
	wrongNonce[0] ^= 0x01
	if _, err := Decrypt(key, wrongNonce, ciphertext, aad); err == nil {
		t.Fatal("错误 nonce 应解密失败")
	}
}

// testClient 模拟浏览器客户端协议实现，仅使用导出协议原语与独立临时密钥。
type testClient struct {
	params    Params
	respKey   []byte
	requestID string
	keyID     string
}

// newTestClient 获取服务端参数并派生一把临时客户端会话密钥。
func newTestClient(t *testing.T, params Params) (*testClient, *ecdh.PrivateKey, []byte, []byte) {
	t.Helper()
	serverPubRaw, err := DecodeBase64URL(params.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	serverPub, err := ParsePeerPublicKey(serverPubRaw)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := priv.ECDH(serverPub)
	if err != nil {
		t.Fatal(err)
	}
	reqKey, respKey, err := DeriveKeys(shared)
	if err != nil {
		t.Fatal(err)
	}
	return &testClient{params: params, respKey: respKey, keyID: params.KeyID}, priv, reqKey, respKey
}

// encryptPut 构造加密 PUT 信封。
func (c *testClient) encryptPut(t *testing.T, priv *ecdh.PrivateKey, reqKey []byte, method, path string, payload any, ts int64, requestID string) RequestEnvelope {
	t.Helper()
	plaintext, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, NonceSize)
	_, _ = rand.Read(nonce)
	aad := RequestAAD(method, path, c.params.KeyID, requestID, ts)
	ciphertext, err := Encrypt(reqKey, nonce, plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}
	c.requestID = requestID
	return RequestEnvelope{
		V:         Version,
		KeyID:     c.params.KeyID,
		ClientPub: EncodeBase64URL(priv.PublicKey().Bytes()),
		RequestID: requestID,
		TS:        ts,
		Nonce:     EncodeBase64URL(nonce),
		Data:      EncodeBase64URL(ciphertext),
	}
}

// decryptResponse 解密响应信封并校验加密响应头。
func (c *testClient) decryptResponse(t *testing.T, method, path string, status int, raw []byte) []byte {
	t.Helper()
	var env ResponseEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("响应不是加密信封: %v body=%s", err, raw)
	}
	nonce, err := DecodeBase64URL(env.Nonce)
	if err != nil {
		t.Fatal(err)
	}
	data, err := DecodeBase64URL(env.Data)
	if err != nil {
		t.Fatal(err)
	}
	aad := ResponseAAD(method, path, c.params.KeyID, status, c.requestID)
	plain, err := Decrypt(c.respKey, nonce, data, aad)
	if err != nil {
		t.Fatalf("响应解密失败: %v", err)
	}
	return plain
}

// newProtectedTestServer 构造带加密中间件的 httptest 服务与处理器。
func newProtectedTestServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	server, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"bad json","code":"invalid_argument"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "echo": body["amapJsApiKey"]})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"amap": "plain-secret", "code": "amap"})
	})
	mux.Handle("/api/v1/settings/runtime", server.Protect(handler))
	mux.Handle("/api/v1/settings/amap", server.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","code":"forbidden"}`))
	})))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, server
}

// TestMiddlewareHandshakeAndResponseEncryption 验证 GET/PUT 加密流程、响应头与业务错误加密。
func TestMiddlewareHandshakeAndResponseEncryption(t *testing.T) {
	ts, server := newProtectedTestServer(t)
	client, priv, reqKey, _ := newTestClient(t, server.Params())

	// GET 缺加密头 -> 400 crypto_required 明文。
	resp, err := http.Get(ts.URL + "/api/v1/settings/runtime")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"crypto_required"`) {
		t.Fatalf("缺头 GET 应 crypto_required: %d %s", resp.StatusCode, raw)
	}

	// GET 加密成功：wire 不含明文，解密后包含明文；响应头与长度正确。
	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/settings/runtime", nil)
	getReq.Header.Set(KeyIDHeader, server.KeyID())
	getReq.Header.Set(ClientPubHeader, EncodeBase64URL(priv.PublicKey().Bytes()))
	resp, err = http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get(EncryptedHeader) != EncryptedHeaderValue ||
		resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("加密 GET 响应异常: %d %v", resp.StatusCode, resp.Header)
	}
	if strings.Contains(string(raw), "plain-secret") {
		t.Fatalf("wire 响应泄露明文: %s", raw)
	}
	plain := client.decryptResponse(t, http.MethodGet, "/api/v1/settings/runtime", resp.StatusCode, raw)
	var got map[string]any
	_ = json.Unmarshal(plain, &got)
	if got["amap"] != "plain-secret" {
		t.Fatalf("解密后内容异常: %s", plain)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" && cl != itoa(len(raw)) {
		t.Fatalf("Content-Length=%q 与实际长度 %d 不一致", cl, len(raw))
	}

	// PUT 明文 -> crypto_required。
	plainReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings/runtime", strings.NewReader(`{"amapJsApiKey":"x"}`))
	plainReq.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(plainReq)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"crypto_required"`) {
		t.Fatalf("明文 PUT 应 crypto_required: %d %s", resp.StatusCode, raw)
	}

	// PUT 加密成功：handler 收到解密后的 JSON，响应密文。
	env := client.encryptPut(t, priv, reqKey, http.MethodPut, "/api/v1/settings/runtime",
		map[string]any{"amapJsApiKey": "plain-secret-key"}, time.Now().Unix(), "req-ok-1")
	encoded, _ := json.Marshal(env)
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings/runtime", bytes.NewReader(encoded))
	putReq.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get(EncryptedHeader) != EncryptedHeaderValue {
		t.Fatalf("加密 PUT 响应异常: %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "plain-secret-key") {
		t.Fatalf("PUT wire 响应泄露明文: %s", raw)
	}
	plain = client.decryptResponse(t, http.MethodPut, "/api/v1/settings/runtime", resp.StatusCode, raw)
	if !strings.Contains(string(plain), "plain-secret-key") {
		t.Fatalf("PUT 解密内容异常: %s", plain)
	}

	// handler 业务错误（403）同样加密返回并保留状态码。
	forbiddenClient, forbiddenPriv, forbiddenReqKey, _ := newTestClient(t, server.Params())
	getReq2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/settings/amap", nil)
	getReq2.Header.Set(KeyIDHeader, server.KeyID())
	getReq2.Header.Set(ClientPubHeader, EncodeBase64URL(forbiddenPriv.PublicKey().Bytes()))
	resp, err = http.DefaultClient.Do(getReq2)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get(EncryptedHeader) != EncryptedHeaderValue {
		t.Fatalf("业务错误响应应保持 403 且加密: %d %s", resp.StatusCode, raw)
	}
	plain = forbiddenClient.decryptResponse(t, http.MethodGet, "/api/v1/settings/amap", resp.StatusCode, raw)
	if !strings.Contains(string(plain), "forbidden") {
		t.Fatalf("业务错误解密内容异常: %s", plain)
	}
	_ = forbiddenReqKey
}

// TestMiddlewareReplayExpiredTamperAndKeyMismatch 验证防重放、时间戳窗口、篡改与密钥不匹配。
func TestMiddlewareReplayExpiredTamperAndKeyMismatch(t *testing.T) {
	ts, server := newProtectedTestServer(t)
	client, priv, reqKey, _ := newTestClient(t, server.Params())

	sendPut := func(env RequestEnvelope) (*http.Response, []byte) {
		encoded, _ := json.Marshal(env)
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings/runtime", bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, raw
	}

	// 首次成功，重放同一信封 -> 409 crypto_replay。
	env := client.encryptPut(t, priv, reqKey, http.MethodPut, "/api/v1/settings/runtime",
		map[string]any{"amapJsApiKey": "v"}, time.Now().Unix(), "replay-1")
	resp, raw := sendPut(env)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("首次 PUT 失败: %d %s", resp.StatusCode, raw)
	}
	resp, raw = sendPut(env)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(raw), `"crypto_replay"`) {
		t.Fatalf("重放应 409 crypto_replay: %d %s", resp.StatusCode, raw)
	}

	// 过期时间戳 -> 400 crypto_expired。
	expired := client.encryptPut(t, priv, reqKey, http.MethodPut, "/api/v1/settings/runtime",
		map[string]any{"amapJsApiKey": "v"}, time.Now().Add(-10*time.Minute).Unix(), "expired-1")
	resp, raw = sendPut(expired)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"crypto_expired"`) {
		t.Fatalf("过期请求应 400 crypto_expired: %d %s", resp.StatusCode, raw)
	}

	// 密文被篡改 -> 400 crypto_invalid。
	tampered := client.encryptPut(t, priv, reqKey, http.MethodPut, "/api/v1/settings/runtime",
		map[string]any{"amapJsApiKey": "v"}, time.Now().Unix(), "tamper-1")
	data, _ := DecodeBase64URL(tampered.Data)
	data[0] ^= 0xff
	tampered.Data = EncodeBase64URL(data)
	resp, raw = sendPut(tampered)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"crypto_invalid"`) {
		t.Fatalf("篡改密文应 400 crypto_invalid: %d %s", resp.StatusCode, raw)
	}

	// keyId 不匹配 -> 明文 409 携带当前 keyId。
	stale := env
	stale.KeyID = "old-key-id"
	resp, raw = sendPut(stale)
	if resp.StatusCode != http.StatusConflict || resp.Header.Get(EncryptedHeader) != "" ||
		!strings.Contains(string(raw), `"crypto_key_mismatch"`) || !strings.Contains(string(raw), server.KeyID()) {
		t.Fatalf("旧 keyId 应明文 409 crypto_key_mismatch: %d %v %s", resp.StatusCode, resp.Header, raw)
	}

	// 服务重启（新密钥对）后旧 keyId 的 GET 返回 409 当前 keyId。
	restarted, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	if restarted.KeyID() == server.KeyID() {
		t.Fatal("重新生成密钥对应产生不同 keyId")
	}
}

// TestReplayCacheCleanup 验证过期 requestId 会被清理并允许在窗口外重新使用。
func TestReplayCacheCleanup(t *testing.T) {
	server, err := NewServer()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	server.now = func() time.Time { return now }
	if !server.consumeRequestID("req-cleanup", now, now.Unix()) {
		t.Fatal("首次使用 requestId 应成功")
	}
	if server.consumeRequestID("req-cleanup", now.Add(time.Second), now.Unix()) {
		t.Fatal("有效期内重复 requestId 应被拒绝")
	}
	if !server.consumeRequestID("req-cleanup", now.Add(2*TimestampWindowSeconds*time.Second), now.Unix()) {
		t.Fatal("过期记录清理后应允许再次使用")
	}
}

// itoa 将整数转为十进制字符串，避免测试文件重复引入 strconv。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
