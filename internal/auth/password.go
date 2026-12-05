package auth

import (
	"crypto/rand"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
	"golang.org/x/crypto/bcrypt"
)

// BcryptCost 按安全基线固定为 12。
const BcryptCost = 12

const tempPasswordCharset = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// HashPassword 使用 bcrypt 对明文密码进行哈希。
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword 报告密码是否与哈希匹配。
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// ValidatePassword 校验密码长度与用户名规则。bcrypt 会静默
// 截断超过 72 字节的内容，因此这里将其视为硬错误。
func ValidatePassword(username, password string) error {
	n := utf8.RuneCountInString(password)
	if n < 10 {
		return model.NewError("weak_password", "密码至少需要 10 位")
	}
	if len(password) > 72 {
		return model.NewError("weak_password", "密码不能超过 72 字节")
	}
	if username != "" && strings.EqualFold(password, username) {
		return model.NewError("weak_password", "密码不能与用户名相同")
	}
	return nil
}

// GenerateTempPassword 生成 16 位随机临时密码。
func GenerateTempPassword() (string, error) {
	var sb strings.Builder
	max := big.NewInt(int64(len(tempPasswordCharset)))
	for i := 0; i < 16; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(tempPasswordCharset[n.Int64()])
	}
	return sb.String(), nil
}
