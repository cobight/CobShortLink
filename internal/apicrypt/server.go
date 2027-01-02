package apicrypt

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// maxEnvelopeBytes 限制加密请求信封的读取上限，覆盖约 1MB 明文经 base64 膨胀后的体积。
const maxEnvelopeBytes = 4 << 20

// Server 持有进程生命周期内的临时 P-256 密钥对及短期 requestId 防重放缓存。
type Server struct {
	private *ecdh.PrivateKey
	public  []byte
	keyID   string

	mu          sync.Mutex
	seen        map[string]time.Time
	lastCleanup time.Time
	now         func() time.Time
}

// NewServer 生成新的临时 P-256 服务端密钥对，作为进程生命周期内 settings 加密协商密钥。
func NewServer() (*Server, error) {
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return newServerWithKey(private), nil
}

// newServerWithKey 用给定私钥构造服务端实例。
func newServerWithKey(private *ecdh.PrivateKey) *Server {
	public := private.PublicKey().Bytes()
	return &Server{
		private: private,
		public:  public,
		keyID:   KeyIDForPublicKey(public),
		seen:    make(map[string]time.Time),
		now:     time.Now,
	}
}

// Params 返回公开加密参数（公钥为无填充 base64url 的 65 字节未压缩点）。
func (s *Server) Params() Params {
	return Params{
		Version:   Version,
		KeyID:     s.keyID,
		Algorithm: Algorithm,
		PublicKey: EncodeBase64URL(s.public),
	}
}

// KeyID 返回当前服务端密钥标识。
func (s *Server) KeyID() string {
	return s.keyID
}

// Protect 包装目标处理器：GET/HEAD 从请求头读取协商信息，PUT 等方法从加密信封读取，
// 校验通过后把解密后的请求交给原处理器，并把原处理器的所有响应（含错误）加密为信封返回。
func (s *Server) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.protectHeaderHandshake(w, r, next)
		default:
			s.protectEnvelopeRequest(w, r, next)
		}
	})
}

// protectHeaderHandshake 处理 GET/HEAD 的请求头握手并加密响应。
func (s *Server) protectHeaderHandshake(w http.ResponseWriter, r *http.Request, next http.Handler) {
	keyID := r.Header.Get(KeyIDHeader)
	clientPub := r.Header.Get(ClientPubHeader)
	if keyID == "" || clientPub == "" {
		writeCryptoError(w, http.StatusBadRequest, "crypto_required", "该接口必须使用应用层加密请求", "")
		return
	}
	if keyID != s.keyID {
		writeCryptoError(w, http.StatusConflict, "crypto_key_mismatch", "加密密钥已失效，请重新获取加密参数后重试", s.keyID)
		return
	}
	_, responseKey, ok := s.deriveFromPeer(clientPub)
	if !ok {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "客户端公钥无效", "")
		return
	}
	s.serveEncryptedResponse(w, r, next, responseKey, "")
}

// protectEnvelopeRequest 处理 PUT 等带加密信封请求体的请求并加密响应。
func (s *Server) protectEnvelopeRequest(w http.ResponseWriter, r *http.Request, next http.Handler) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxEnvelopeBytes+1))
	if err != nil || len(body) > maxEnvelopeBytes {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "加密请求体读取失败或超出大小限制", "")
		return
	}
	var env RequestEnvelope
	if err := json.Unmarshal(body, &env); err != nil ||
		env.V == 0 || env.KeyID == "" || env.ClientPub == "" || env.RequestID == "" ||
		env.TS == 0 || env.Nonce == "" || env.Data == "" {
		// 明文请求体（缺少信封必需字段）统一返回 crypto_required。
		writeCryptoError(w, http.StatusBadRequest, "crypto_required", "该接口必须使用应用层加密请求", "")
		return
	}
	if env.V != Version {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "不支持的加密协议版本", "")
		return
	}
	if len(env.RequestID) > 128 {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "requestId 不合法", "")
		return
	}
	if env.KeyID != s.keyID {
		writeCryptoError(w, http.StatusConflict, "crypto_key_mismatch", "加密密钥已失效，请重新获取加密参数后重试", s.keyID)
		return
	}
	now := s.now()
	if !withinTimestampWindow(now.Unix(), env.TS) {
		writeCryptoError(w, http.StatusBadRequest, "crypto_expired", "加密请求时间戳超出允许范围", "")
		return
	}
	requestKey, responseKey, ok := s.deriveFromPeer(env.ClientPub)
	if !ok {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "客户端公钥无效", "")
		return
	}
	nonce, err := DecodeBase64URL(env.Nonce)
	if err != nil || len(nonce) != NonceSize {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "nonce 无效", "")
		return
	}
	data, err := DecodeBase64URL(env.Data)
	if err != nil {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "密文编码无效", "")
		return
	}
	aad := RequestAAD(r.Method, r.URL.Path, env.KeyID, env.RequestID, env.TS)
	plaintext, err := Decrypt(requestKey, nonce, data, aad)
	if err != nil {
		writeCryptoError(w, http.StatusBadRequest, "crypto_invalid", "加密请求解密失败", "")
		return
	}
	if !s.consumeRequestID(env.RequestID, now, env.TS) {
		writeCryptoError(w, http.StatusConflict, "crypto_replay", "加密请求已重放", "")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(plaintext))
	r.ContentLength = int64(len(plaintext))
	r.Header.Set("Content-Type", "application/json")
	s.serveEncryptedResponse(w, r, next, responseKey, env.RequestID)
}

// deriveFromPeer 解析客户端公钥并派生请求/响应两把密钥。
func (s *Server) deriveFromPeer(clientPub string) (requestKey, responseKey []byte, ok bool) {
	raw, err := DecodeBase64URL(clientPub)
	if err != nil || len(raw) != 65 {
		return nil, nil, false
	}
	peer, err := ParsePeerPublicKey(raw)
	if err != nil {
		return nil, nil, false
	}
	shared, err := s.private.ECDH(peer)
	if err != nil {
		return nil, nil, false
	}
	requestKey, responseKey, err = DeriveKeys(shared)
	if err != nil {
		return nil, nil, false
	}
	return requestKey, responseKey, true
}

// consumeRequestID 记录已使用的 requestId；重复使用返回 false，过期记录自动清理。
func (s *Server) consumeRequestID(requestID string, now time.Time, ts int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, expireAt := range s.seen {
		if !expireAt.After(now) {
			delete(s.seen, key)
		}
	}
	if expireAt, exists := s.seen[requestID]; exists && expireAt.After(now) {
		return false
	}
	base := now
	if tsTime := time.Unix(ts, 0); tsTime.After(base) {
		base = tsTime
	}
	s.seen[requestID] = base.Add(TimestampWindowSeconds * time.Second)
	s.lastCleanup = now
	return true
}

// serveEncryptedResponse 缓冲原处理器响应并用响应密钥加密为 JSON 信封。
func (s *Server) serveEncryptedResponse(w http.ResponseWriter, r *http.Request, next http.Handler, responseKey []byte, requestID string) {
	buffered := &bufferedResponseWriter{header: make(http.Header)}
	next.ServeHTTP(buffered, r)
	status := buffered.status
	if status == 0 {
		status = http.StatusOK
	}
	nonce := make([]byte, NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		writeCryptoError(w, http.StatusInternalServerError, "crypto_internal", "响应加密失败", "")
		return
	}
	aad := ResponseAAD(r.Method, r.URL.Path, s.keyID, status, requestID)
	ciphertext, err := Encrypt(responseKey, nonce, buffered.buf.Bytes(), aad)
	if err != nil {
		writeCryptoError(w, http.StatusInternalServerError, "crypto_internal", "响应加密失败", "")
		return
	}
	payload, err := json.Marshal(ResponseEnvelope{
		V:     Version,
		Nonce: EncodeBase64URL(nonce),
		Data:  EncodeBase64URL(ciphertext),
	})
	if err != nil {
		writeCryptoError(w, http.StatusInternalServerError, "crypto_internal", "响应加密失败", "")
		return
	}
	h := w.Header()
	for key, values := range buffered.header {
		h.Del(key)
		for _, value := range values {
			h.Add(key, value)
		}
	}
	h.Del("Content-Length")
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set(EncryptedHeader, EncryptedHeaderValue)
	h.Set("Content-Length", strconv.Itoa(len(payload)))
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}

// bufferedResponseWriter 捕获原处理器的状态码、响应头与响应体以便统一加密。
type bufferedResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

// Header 返回可写入的响应头集合。
func (b *bufferedResponseWriter) Header() http.Header {
	return b.header
}

// WriteHeader 记录首次写入的状态码。
func (b *bufferedResponseWriter) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

// Write 记录响应体并返回写入长度。
func (b *bufferedResponseWriter) Write(data []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.buf.Write(data)
}

// withinTimestampWindow 判断请求时间戳与服务端当前时间差是否在允许窗口内。
func withinTimestampWindow(nowUnix, ts int64) bool {
	diff := nowUnix - ts
	if diff < 0 {
		diff = -diff
	}
	return diff <= TimestampWindowSeconds
}

// writeCryptoError 输出握手/防重放/密钥不匹配的明文小 JSON 错误响应，不含任何敏感数据。
func writeCryptoError(w http.ResponseWriter, status int, code, message, currentKeyID string) {
	body, _ := json.Marshal(ErrorBody{Error: message, Code: code, KeyID: currentKeyID})
	w.Header().Del("Content-Length")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// ErrKeyMismatch 用于调用方识别密钥不匹配错误。
var ErrKeyMismatch = errors.New("crypto_key_mismatch")
