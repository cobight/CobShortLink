package store

import (
	"os"
	"testing"
)

// testMasterKey 是测试环境默认使用的合法 32 字节 base64 主密钥（非生产密钥）。
const testMasterKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func TestMain(m *testing.M) {
	if os.Getenv("COB_SHORT_LINK_MASTER_KEY") == "" {
		_ = os.Setenv("COB_SHORT_LINK_MASTER_KEY", testMasterKey)
	}
	_ = os.Unsetenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS")
	os.Exit(m.Run())
}
