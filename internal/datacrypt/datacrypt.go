// Package datacrypt 提供基于 AES-256-GCM 的应用层字段加密能力。
// 密文格式为 enc:v1:<keyId>:<base64(nonce|ciphertext|tag)>，
// 并通过 AAD 绑定表名、列名与记录 ID，防止密文在不同列/记录之间搬移。
package datacrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	// Algorithm 是当前密文格式版本前缀。
	Algorithm = "enc:v1:"
	// KeySize 是 AES-256 密钥字节长度。
	KeySize = 32
	// NonceSize 是 GCM 标准随机 nonce 长度。
	NonceSize = 12
	// keyIDBytes 是密钥哈希短标识截取的字节数（十六进制 16 位）。
	keyIDBytes = 8
)

// EnvMasterKey 是当前主密钥的环境变量名。
const EnvMasterKey = "COB_SHORT_LINK_MASTER_KEY"

// EnvPreviousMasterKeys 是用于解密旧密文/轮换的旧主密钥环境变量名（多个以逗号分隔）。
const EnvPreviousMasterKeys = "COB_SHORT_LINK_MASTER_KEY_PREVIOUS"

// Key 表示一把已解析的 AES-256 密钥及其短标识。
type Key struct {
	// ID 是密钥 SHA-256 摘要前 8 字节的十六进制短标识。
	ID string
	// Bytes 是 32 字节原始密钥。
	Bytes [KeySize]byte
}

// GenerateMasterKey 使用 crypto/rand 生成 32 字节随机主密钥并编码为标准 base64 字符串。
// 返回值等价于 `openssl rand -base64 32`，但不依赖本机安装 openssl。
func GenerateMasterKey() (string, error) {
	buf := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", fmt.Errorf("生成随机主密钥失败: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buf), nil
}

// ParseKey 解析主密钥：接受标准 base64（解码后 32 字节）或 64 位十六进制字符串。
// 错误信息不包含原始密钥内容。
func ParseKey(raw string) (Key, error) {
	var out Key
	s := strings.TrimSpace(raw)
	if s == "" {
		return out, errors.New("主密钥不能为空")
	}
	var decoded []byte
	if len(s) == KeySize*2 && isHex(s) {
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != KeySize {
			return out, errors.New("主密钥十六进制格式非法，需要 64 位十六进制字符")
		}
		decoded = b
	} else {
		if len(s) == 0 || strings.ContainsAny(s, " \t\r\n") {
			return out, errors.New("主密钥格式非法，需要 base64（32 字节）或 64 位 hex")
		}
		// 优先按标准 base64 解析；同时兼容去除填充的 base64 写法。
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(s)
		}
		if err != nil {
			return out, errors.New("主密钥格式非法，需要 base64（32 字节）或 64 位 hex")
		}
		decoded = b
	}
	if len(decoded) != KeySize {
		return out, fmt.Errorf("主密钥解码后长度必须为 %d 字节，实际为 %d 字节", KeySize, len(decoded))
	}
	copy(out.Bytes[:], decoded)
	sum := sha256.Sum256(out.Bytes[:])
	out.ID = hex.EncodeToString(sum[:keyIDBytes])
	return out, nil
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// ColumnAAD 生成绑定表名、列名与记录 ID 的附加认证数据。
func ColumnAAD(table, column string, recordID int64) string {
	return table + ":" + column + ":" + strconv.FormatInt(recordID, 10)
}

// IsEncrypted 报告字符串是否带有加密标记前缀。
func IsEncrypted(s string) bool {
	return strings.HasPrefix(s, "enc:")
}

// IsCurrentKey 报告密文是否使用当前主密钥 keyId。
func IsCurrentKey(ciphertext string, current Key) bool {
	parts := strings.SplitN(ciphertext, ":", 4)
	if len(parts) != 4 || parts[0] != "enc" || parts[1] != "v1" {
		return false
	}
	return parts[2] == current.ID
}

// encryptWithKey 使用指定密钥加密明文；空字符串保持为空（不含敏感数据）。
func encryptWithKey(k Key, plaintext, aad string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(k.Bytes[:])
	if err != nil {
		return "", fmt.Errorf("初始化加密算法失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 失败: %w", err)
	}
	nonce := make([]byte, NonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("生成随机 nonce 失败: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	payload := make([]byte, 0, len(nonce)+len(sealed))
	payload = append(payload, nonce...)
	payload = append(payload, sealed...)
	return Algorithm + k.ID + ":" + base64.StdEncoding.EncodeToString(payload), nil
}

// decryptWithKey 使用指定密钥解密；失败时返回不含密钥与明文的错误。
func decryptWithKey(k Key, ciphertext, aad string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, "enc:") {
		return "", errors.New("不是受支持的密文格式")
	}
	parts := strings.SplitN(ciphertext, ":", 4)
	if len(parts) != 4 || parts[0] != "enc" || parts[1] != "v1" {
		return "", errors.New("密文版本或格式非法")
	}
	if parts[2] != k.ID {
		return "", errors.New("密文 keyId 与密钥不匹配")
	}
	payload, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		payload, err = base64.RawStdEncoding.DecodeString(parts[3])
	}
	if err != nil {
		return "", errors.New("密文 base64 解码失败")
	}
	// 至少需要 nonce + GCM tag（16 字节）。
	if len(payload) < NonceSize+16 {
		return "", errors.New("密文长度非法")
	}
	block, err := aes.NewCipher(k.Bytes[:])
	if err != nil {
		return "", fmt.Errorf("初始化加密算法失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 失败: %w", err)
	}
	nonce := payload[:NonceSize]
	body := payload[NonceSize:]
	plain, err := gcm.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return "", errors.New("密文认证失败（密钥不匹配、密文被篡改或 AAD 不匹配）")
	}
	return string(plain), nil
}

// Keyring 持有当前主密钥与可选的旧密钥集合，用于加解密与轮换。
type Keyring struct {
	current  Key
	previous []Key
	byID     map[string]Key
}

// NewKeyring 根据当前主密钥与旧主密钥原始字符串构建密钥环。
func NewKeyring(masterRaw string, previousRaw []string) (*Keyring, error) {
	currentRaw := strings.TrimSpace(masterRaw)
	if currentRaw == "" {
		return nil, errors.New("缺少主密钥 " + EnvMasterKey + "（或 config.json 中的 masterKey）")
	}
	current, err := ParseKey(currentRaw)
	if err != nil {
		return nil, fmt.Errorf("%s 或 config.json masterKey 非法: %w", EnvMasterKey, err)
	}
	r := &Keyring{current: current, byID: map[string]Key{current.ID: current}}
	for i, raw := range previousRaw {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		k, err := ParseKey(s)
		if err != nil {
			return nil, fmt.Errorf("%s 或 config.json masterKeyPrevious 第 %d 个旧密钥非法: %w", EnvPreviousMasterKeys, i+1, err)
		}
		if _, exists := r.byID[k.ID]; exists {
			continue
		}
		r.previous = append(r.previous, k)
		r.byID[k.ID] = k
	}
	return r, nil
}

// KeyringFromEnv 从环境变量读取当前与旧主密钥并构建密钥环。
func KeyringFromEnv() (*Keyring, error) {
	masterRaw := os.Getenv(EnvMasterKey)
	prevRaw := os.Getenv(EnvPreviousMasterKeys)
	var prev []string
	if strings.TrimSpace(prevRaw) != "" {
		prev = strings.Split(prevRaw, ",")
	}
	return NewKeyring(masterRaw, prev)
}

// CurrentKeyID 返回当前主密钥的短标识。
func (r *Keyring) CurrentKeyID() string {
	if r == nil {
		return ""
	}
	return r.current.ID
}

// Encrypt 使用当前主密钥加密明文。
func (r *Keyring) Encrypt(plaintext, aad string) (string, error) {
	if r == nil {
		return "", errors.New("加密密钥环未初始化")
	}
	return encryptWithKey(r.current, plaintext, aad)
}

// Decrypt 使用当前或旧密钥解密密文。
func (r *Keyring) Decrypt(ciphertext, aad string) (string, error) {
	if r == nil {
		return "", errors.New("加密密钥环未初始化")
	}
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, "enc:") {
		return "", errors.New("不是受支持的密文格式")
	}
	parts := strings.SplitN(ciphertext, ":", 4)
	if len(parts) != 4 || parts[0] != "enc" || parts[1] != "v1" {
		return "", errors.New("密文版本或格式非法")
	}
	k, ok := r.byID[parts[2]]
	if !ok {
		return "", errors.New("密文 keyId 不在当前或旧主密钥集合中")
	}
	return decryptWithKey(k, ciphertext, aad)
}

// Reencrypt 校验密文并返回使用当前主密钥重新加密的结果。
// 第二个返回值 changed 表示密文原先并非当前密钥或已发生重写；若已使用当前密钥且校验通过则原样返回。
func (r *Keyring) Reencrypt(ciphertext, aad string) (string, bool, error) {
	if r == nil {
		return "", false, errors.New("加密密钥环未初始化")
	}
	plain, err := r.Decrypt(ciphertext, aad)
	if err != nil {
		return "", false, err
	}
	if IsCurrentKey(ciphertext, r.current) {
		return ciphertext, false, nil
	}
	next, err := r.Encrypt(plain, aad)
	if err != nil {
		return "", false, err
	}
	return next, true, nil
}
