package httpapi_test

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("COB_SHORT_LINK_MASTER_KEY") == "" {
		_ = os.Setenv("COB_SHORT_LINK_MASTER_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	}
	_ = os.Unsetenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS")
	os.Exit(m.Run())
}
