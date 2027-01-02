// Package apicrypt 实现管理端敏感 settings 接口的应用层加密协议。
// 协议基于临时 P-256 ECDH 协商共享密钥，再用 HKDF-SHA256 按请求/响应方向
// 派生两把 32 字节 AES-256-GCM 密钥，避免明文敏感配置出现在网络请求/响应体中。
package apicrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"golang.org/x/crypto/hkdf"
)

const (
	// Version 是当前加密协议版本号。
	Version = 1
	// Algorithm 是协商使用的椭圆曲线算法名称。
	Algorithm = "P-256"
	// KeyIDHeader 是 GET 加密请求携带服务端密钥标识的请求头。
	KeyIDHeader = "X-Crypto-Key-Id"
	// ClientPubHeader 是 GET 加密请求携带客户端临时公钥的请求头。
	ClientPubHeader = "X-Crypto-Client-Pub"
	// EncryptedHeader 标识响应体已被应用层加密。
	EncryptedHeader = "X-Content-Encrypted"
	// EncryptedHeaderValue 是当前响应加密标识值。
	EncryptedHeaderValue = "v1"
	// HKDFSalt 是 HKDF-Extract 使用的固定 salt。
	HKDFSalt = "cob-short-link:api:v1:salt"
	// HKDFInfoRequest 是派发请求加密密钥使用的 HKDF info。
	HKDFInfoRequest = "cob-short-link:api:v1:req"
	// HKDFInfoResponse 是派发响应加密密钥使用的 HKDF info。
	HKDFInfoResponse = "cob-short-link:api:v1:resp"
	// NonceSize 是 AES-256-GCM 使用的随机 nonce 字节数。
	NonceSize = 12
	// KeySize 是 AES-256 密钥字节数。
	KeySize = 32
	// TimestampWindowSeconds 是 PUT 加密信封允许的时钟偏差窗口（秒）。
	TimestampWindowSeconds = 300
)

// Params 是 GET /api/v1/crypto/params 返回的公开加密参数。
type Params struct {
	Version   int    `json:"version"`
	KeyID     string `json:"keyId"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"publicKey"`
}

// RequestEnvelope 是 PUT 加密请求体信封。
type RequestEnvelope struct {
	V         int    `json:"v"`
	KeyID     string `json:"keyId"`
	ClientPub string `json:"clientPub"`
	RequestID string `json:"requestId"`
	TS        int64  `json:"ts"`
	Nonce     string `json:"nonce"`
	Data      string `json:"data"`
}

// ResponseEnvelope 是所有加密响应的 JSON 信封。
type ResponseEnvelope struct {
	V     int    `json:"v"`
	Nonce string `json:"nonce"`
	Data  string `json:"data"`
}

// ErrorBody 是握手、防重放或密钥不匹配时返回的明文小 JSON 错误体。
type ErrorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	KeyID string `json:"keyId,omitempty"`
}

// EncodeBase64URL 使用无填充的 base64url 编码字节。
func EncodeBase64URL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// DecodeBase64URL 解码无填充的 base64url 字符串。
func DecodeBase64URL(s string) ([]byte, error) {
	if s == "" {
		return nil, errors.New("base64url 字符串为空")
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// KeyIDForPublicKey 用公钥 SHA-256 哈希前 8 字节作为服务端密钥短标识。
func KeyIDForPublicKey(pub []byte) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// DeriveKeys 根据 ECDH 共享密钥按请求/响应方向派生两把 AES-256 密钥。
func DeriveKeys(sharedSecret []byte) (requestKey, responseKey []byte, err error) {
	if len(sharedSecret) == 0 {
		return nil, nil, errors.New("共享密钥为空")
	}
	requestKey, err = deriveKey(sharedSecret, HKDFInfoRequest)
	if err != nil {
		return nil, nil, err
	}
	responseKey, err = deriveKey(sharedSecret, HKDFInfoResponse)
	if err != nil {
		return nil, nil, err
	}
	return requestKey, responseKey, nil
}

// deriveKey 使用 HKDF-SHA256 派生单把 32 字节密钥。
func deriveKey(sharedSecret []byte, info string) ([]byte, error) {
	reader := hkdf.New(sha256.New, sharedSecret, []byte(HKDFSalt), []byte(info))
	key := make([]byte, KeySize)
	if _, err := reader.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// RequestAAD 生成 PUT 请求 AES-GCM 附加认证数据，绑定 method/path/keyId/requestId/ts。
func RequestAAD(method, path, keyID, requestID string, ts int64) []byte {
	return []byte(strings.Join([]string{method, path, keyID, requestID, strconv.FormatInt(ts, 10)}, "\n"))
}

// ResponseAAD 生成响应 AES-GCM 附加认证数据，绑定 method/path/keyId/status/requestId。
// GET 请求没有 requestId，最后一行为空字符串。
func ResponseAAD(method, path, keyID string, status int, requestID string) []byte {
	return []byte(strings.Join([]string{method, path, keyID, strconv.Itoa(status), requestID}, "\n"))
}

// Encrypt 使用 AES-256-GCM 加密明文并附加 AAD。
func Encrypt(key, nonce, plaintext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("nonce 长度无效")
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nil
}

// Decrypt 使用 AES-256-GCM 校验 AAD 并解密密文（含认证标签）。
func Decrypt(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("nonce 长度无效")
	}
	return gcm.Open(nil, nonce, ciphertext, aad)
}

// newGCM 创建 AES-256-GCM 加密器。
func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("AES-256 密钥长度无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ParsePeerPublicKey 解析客户端 65 字节未压缩 P-256 公钥。
func ParsePeerPublicKey(raw []byte) (*ecdh.PublicKey, error) {
	return ecdh.P256().NewPublicKey(raw)
}
