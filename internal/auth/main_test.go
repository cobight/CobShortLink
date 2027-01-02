package auth

import (
	"os"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// TestMain 在测试进程中启用最低 bcrypt 成本，避免 -race 下多次哈希拖慢测试。
func TestMain(m *testing.M) {
	SetBcryptCostForTest(bcrypt.MinCost)
	os.Exit(m.Run())
}
