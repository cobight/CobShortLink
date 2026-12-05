package visit

import (
	"testing"

	"github.com/cobight/CobShortLink/internal/config"
)

type header map[string]string

func (h header) Get(key string) string { return h[key] }

func newExtractor() *Extractor {
	cfg := config.Default()
	cfg.TrustProxy = true
	cfg.TrustedProxies = []string{"127.0.0.0/8", "10.0.0.0/8", "::1/128", "fc00::/7"}
	cfg.ClientIPHeaders = []string{"X-Real-IP", "X-Forwarded-For"}
	return NewExtractor(cfg)
}

func TestExtract(t *testing.T) {
	e := newExtractor()
	cases := []struct {
		name    string
		remote  string
		header  header
		wantIP  string
		wantSrc string
	}{
		{"untrusted ignores header", "8.8.8.8:1234", header{"X-Real-IP": "1.1.1.1"}, "8.8.8.8", "remote"},
		{"trusted header", "127.0.0.1:9999", header{"X-Real-IP": "1.1.1.1"}, "1.1.1.1", "header:X-Real-IP"},
		{"xff leftmost", "10.0.0.2:80", header{"X-Forwarded-For": "2.2.2.2, 10.0.0.2"}, "2.2.2.2", "header:X-Forwarded-For"},
		{"header priority", "10.0.0.2:80", header{"X-Real-IP": "3.3.3.3", "X-Forwarded-For": "4.4.4.4"}, "3.3.3.3", "header:X-Real-IP"},
		{"ipv4 mapped", "127.0.0.1:1", header{"X-Real-IP": "::ffff:5.5.5.5"}, "5.5.5.5", "header:X-Real-IP"},
		{"invalid header falls back", "127.0.0.1:1", header{"X-Real-IP": "not-an-ip"}, "127.0.0.1", "remote"},
		{"empty remote", "", header{}, "", "none"},
		{"ipv6 header", "127.0.0.1:1", header{"X-Real-IP": "[2001:db8::1]:443"}, "2001:db8::1", "header:X-Real-IP"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.Extract(c.remote, c.header)
			if got.IP != c.wantIP || got.Source != c.wantSrc {
				t.Fatalf("got %q %q, want %q %q", got.IP, got.Source, c.wantIP, c.wantSrc)
			}
		})
	}
}

func TestExtractTrustProxyDisabled(t *testing.T) {
	cfg := config.Default()
	cfg.TrustProxy = false
	e := NewExtractor(cfg)
	got := e.Extract("127.0.0.1:1", header{"X-Real-IP": "1.1.1.1"})
	if got.IP != "127.0.0.1" || got.Source != "remote" {
		t.Fatalf("got %+v", got)
	}
}
