package auth

import (
	"crypto/rand"
	"math/big"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
	"golang.org/x/crypto/bcrypt"
)

// BcryptCost 按安全基线固定为 12。
const BcryptCost = 12

// bcryptCost 保存当前进程的 bcrypt 成本，默认等于 BcryptCost。
// 仅允许测试在 TestMain 中通过 SetBcryptCostForTest 调低，生产代码不得修改。
var bcryptCost atomic.Int32

func init() {
	bcryptCost.Store(BcryptCost)
}

// SetBcryptCostForTest 仅供测试在 TestMain 中调整 bcrypt 成本，返回恢复原值的函数。
// 生产环境密码哈希成本始终为 BcryptCost（12），测试使用低成本哈希生成的密文
// 仍可被 CheckPassword 按密文中记录的成本正常校验。
func SetBcryptCostForTest(cost int) func() {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		panic("SetBcryptCostForTest: bcrypt 成本超出合法范围")
	}
	prev := bcryptCost.Swap(int32(cost))
	return func() {
		bcryptCost.Store(prev)
	}
}

const tempPasswordCharset = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// HashPassword 使用 bcrypt 对明文密码进行哈希。
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), int(bcryptCost.Load()))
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
