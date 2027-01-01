package form

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/auth"
)

const (
	publicIDCharset      = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	publicIDLength       = 16
	editTokenBytes       = 32
	MinFormPasswordRunes = 6
	MaxFormPasswordBytes = 72
)

var publicIDRe = regexp.MustCompile(`^[A-Za-z0-9]{8,32}$`)

// GeneratePublicID 生成 16 位随机 base62 公开标识。
func GeneratePublicID() (string, error) {
	max := big.NewInt(int64(len(publicIDCharset)))
	var sb strings.Builder
	sb.Grow(publicIDLength)
	for i := 0; i < publicIDLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(publicIDCharset[n.Int64()])
	}
	return sb.String(), nil
}

// ValidatePublicID 校验外部测试/迁移场景下传入的 public_id 格式。
func ValidatePublicID(id string) error {
	if !publicIDRe.MatchString(id) {
		return invalidf("publicId 必须为 8-32 位字母或数字")
	}
	return nil
}

// GenerateEditToken 生成 32 字节随机编辑凭证并向调用方返回十六进制明文一次。
func GenerateEditToken() (string, error) {
	buf := make([]byte, editTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// HashEditToken 计算编辑凭证的 SHA-256 十六进制哈希，数据库只保存该哈希。
func HashEditToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// VerifyEditToken 使用常量时间比较校验编辑凭证与其哈希。
func VerifyEditToken(token, hash string) bool {
	if token == "" || hash == "" {
		return false
	}
	expected := HashEditToken(token)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(hash)) == 1
}

// ValidateFormPassword 校验表单填写密码策略：6-72 字节（bcrypt 上限）。
func ValidateFormPassword(password string) error {
	if utf8.RuneCountInString(password) < MinFormPasswordRunes {
		return invalidf("表单密码至少需要 %d 位", MinFormPasswordRunes)
	}
	if len(password) > MaxFormPasswordBytes {
		return invalidf("表单密码不能超过 %d 字节", MaxFormPasswordBytes)
	}
	return nil
}

// HashFormPassword 校验策略后使用 bcrypt 哈希表单密码（复用 auth 工具）。
func HashFormPassword(password string) (string, error) {
	if err := ValidateFormPassword(password); err != nil {
		return "", err
	}
	return auth.HashPassword(password)
}

// CheckFormPassword 使用 bcrypt 校验表单密码；未设置哈希时返回 false。
func CheckFormPassword(hash, password string) bool {
	if hash == "" {
		return false
	}
	return auth.CheckPassword(hash, password)
}
