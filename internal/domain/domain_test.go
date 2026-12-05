package domain

import "testing"

func TestNormalizeDomain(t *testing.T) {
	host, base, err := normalizeDomain(" S1.Example.COM ", "https://s1.example.com/")
	if err != nil || host != "s1.example.com" || base != "https://s1.example.com" {
		t.Fatalf("got %q %q err=%v", host, base, err)
	}
	bad := []struct{ host, base string }{
		{"", "https://a.com"},
		{"a.com", ""},
		{"a.com", "ftp://a.com"},
		{"a.com", "https://b.com"},
		{"a.com/x", "https://a.com"},
		{"a.com", "https://a.com/path"},
		{"例子.com", "https://xn--fsqu00a.com"},
		{"a.com", "https://a.com?x=1"},
		{"a.com", "https://user:pass@a.com"},
		{"a.com@evil.com", "https://a.com@evil.com"},
		{"a.com", "https://a.com\r\nX-Test: 1"},
	}
	for _, c := range bad {
		if _, _, err := normalizeDomain(c.host, c.base); err == nil {
			t.Fatalf("%+v should be rejected", c)
		}
	}
}

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"S1.Example.com:8081": "s1.example.com",
		"s1.example.com":      "s1.example.com",
		"[::1]:8081":          "::1",
		"::1":                 "::1",
	}
	for in, want := range cases {
		if got := normalizeHost(in); got != want {
			t.Fatalf("normalizeHost(%q)=%q want %q", in, got, want)
		}
	}
}
