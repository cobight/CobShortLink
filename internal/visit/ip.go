package visit

import (
	"net"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
)

// IPInfo 是解析出的客户端地址及其来源。
type IPInfo struct {
	IP     string
	Source string
	Parsed net.IP
}

// Extractor 仅通过可信代理链解析客户端 IP。
type Extractor struct {
	trustProxy *net.IPNet // 禁用时为 nil
	trustAll   bool
	proxies    []*net.IPNet
	headers    []string

	mu       sync.Mutex
	lastWarn time.Time
}

// NewExtractor 解析 trustedProxies CIDR，非法项会被忽略。
func NewExtractor(cfg *config.Config) *Extractor {
	e := &Extractor{trustAll: cfg.TrustProxy, headers: cfg.ClientIPHeaders}
	for _, raw := range cfg.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "/") {
			if ip := net.ParseIP(raw); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				raw = raw + "/" + itoa(bits)
			}
		}
		if _, n, err := net.ParseCIDR(raw); err == nil {
			e.proxies = append(e.proxies, n)
		}
	}
	return e
}

// Extract 实现：远端地址 -> 信任检查 -> 首个配置头 -> XFF
// 最左段 -> 归一化。空结果以 Source "none" 返回。
func (e *Extractor) Extract(remoteAddr string, header interface{ Get(string) string }) IPInfo {
	remoteIP := normalizeIP(remoteAddr)
	if remoteIP == nil {
		return IPInfo{Source: "none"}
	}
	remote := IPInfo{IP: remoteIP.String(), Source: "remote", Parsed: remoteIP}
	if !e.trusts(remoteIP) {
		return remote
	}
	for _, h := range e.headers {
		raw := strings.TrimSpace(header.Get(h))
		if raw == "" {
			continue
		}
		first := strings.TrimSpace(strings.Split(raw, ",")[0])
		ip := normalizeIP(first)
		if ip != nil {
			return IPInfo{IP: ip.String(), Source: "header:" + h, Parsed: ip}
		}
	}
	return remote
}

func (e *Extractor) trusts(ip net.IP) bool {
	if e == nil || !e.trustAll {
		return false
	}
	for _, n := range e.proxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// normalizeIP 去除端口、方括号与 IPv4 映射前缀。
func normalizeIP(raw string) net.IP {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	if i := strings.IndexByte(raw, '%'); i >= 0 { // 去除 IPv6 zone
		raw = raw[:i]
	}
	raw = strings.TrimPrefix(raw, "::ffff:")
	ip := net.ParseIP(raw)
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip
}

func itoa(n int) string {
	if n == 32 {
		return "32"
	}
	return "128"
}
