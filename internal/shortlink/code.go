package shortlink

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

const codeCharset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

var customCodeRe = regexp.MustCompile(`^[0-9A-Za-z_-]{3,32}$`)

var reservedCodes = map[string]bool{
	"_media": true, "healthz": true, "readyz": true, "api": true,
	"assets": true, "auth": true, "favicon.ico": true, "robots.txt": true,
}

// GenerateCode 返回随机 base62 短码；调用方通过
// 有限次重试处理冲突。
func GenerateCode(length int) (string, error) {
	if length < 4 {
		length = 7
	}
	max := big.NewInt(int64(len(codeCharset)))
	var sb strings.Builder
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(codeCharset[n.Int64()])
	}
	return sb.String(), nil
}

// ValidateCustomCode 校验语法与保留字。
func ValidateCustomCode(code string) error {
	if !customCodeRe.MatchString(code) {
		return model.NewError("invalid_code", "短码需为 3-32 位字母、数字、下划线或连字符")
	}
	if reservedCodes[strings.ToLower(code)] {
		return model.NewError("invalid_code", "该短码为系统保留字")
	}
	return nil
}

// ValidateCode 在提供自定义短码时校验它，否则生成新短码。
func ValidateCode(code string, length int) (string, error) {
	if strings.TrimSpace(code) == "" {
		return GenerateCode(length)
	}
	code = strings.TrimSpace(code)
	if err := ValidateCustomCode(code); err != nil {
		return "", err
	}
	return code, nil
}
