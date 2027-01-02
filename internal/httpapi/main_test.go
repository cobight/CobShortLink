package httpapi_test

import (
	"os"
	"testing"

	"github.com/cobight/CobShortLink/internal/auth"
	"golang.org/x/crypto/bcrypt"
)

func TestMain(m *testing.M) {
	if os.Getenv("COB_SHORT_LINK_MASTER_KEY") == "" {
		_ = os.Setenv("COB_SHORT_LINK_MASTER_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	}
	_ = os.Unsetenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS")
	// 测试进程统一使用最低 bcrypt 成本，密码策略与校验逻辑保持不变。
	auth.SetBcryptCostForTest(bcrypt.MinCost)
	os.Exit(m.Run())
}
