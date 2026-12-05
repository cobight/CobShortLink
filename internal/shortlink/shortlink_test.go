package shortlink

import (
	"strings"
	"testing"
)

func TestGenerateCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		code, err := GenerateCode(7)
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != 7 {
			t.Fatalf("length = %d", len(code))
		}
		for _, r := range code {
			if !strings.ContainsRune(codeCharset, r) {
				t.Fatalf("unexpected char %q", r)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %s", code)
		}
		seen[code] = true
	}
}

func TestValidateCustomCode(t *testing.T) {
	valid := []string{"abc", "Abc_123", "a-b-c", strings.Repeat("a", 32)}
	for _, c := range valid {
		if err := ValidateCustomCode(c); err != nil {
			t.Fatalf("%s should be valid: %v", c, err)
		}
	}
	invalid := []string{"ab", strings.Repeat("a", 33), "a b", "中文", "a/b", "healthz", "_media"}
	for _, c := range invalid {
		if err := ValidateCustomCode(c); err == nil {
			t.Fatalf("%s should be invalid", c)
		}
	}
}

func TestValidateCodeAuto(t *testing.T) {
	code, err := ValidateCode("", 7)
	if err != nil || len(code) != 7 {
		t.Fatalf("auto code=%q err=%v", code, err)
	}
	code, err = ValidateCode("my-code", 7)
	if err != nil || code != "my-code" {
		t.Fatalf("custom code=%q err=%v", code, err)
	}
}

func TestValidateTargetURL(t *testing.T) {
	good := []string{"https://example.com/a?b=1", "http://127.0.0.1:8080/x"}
	for _, u := range good {
		if _, err := ValidateTargetURL(u); err != nil {
			t.Fatalf("%s should pass: %v", u, err)
		}
	}
	bad := []string{"", "javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "ftp://example.com", "/relative", "https://", "https://example.com/\r\nX-Test: 1", "https://example.com\\@evil.com"}
	for _, u := range bad {
		if _, err := ValidateTargetURL(u); err == nil {
			t.Fatalf("%s should fail", u)
		}
	}
	if _, err := ValidateTargetURL("https://example.com/" + strings.Repeat("a", 2100)); err == nil {
		t.Fatal("overlong URL should fail")
	}
}

func TestNormalizeCountries(t *testing.T) {
	got, err := NormalizeCountries([]string{" cn ", "CN", "us", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "CN" || got[1] != "US" {
		t.Fatalf("got %v", got)
	}
	if _, err := NormalizeCountries([]string{"CHN"}); err == nil {
		t.Fatal("three-letter code should fail")
	}
	if _, err := NormalizeCountries([]string{"1A"}); err == nil {
		t.Fatal("non-letter code should fail")
	}
}
