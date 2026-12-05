package geo

import (
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/lionsoul2014/ip2region/binding/golang/service"
)

// Locator 封装离线 ip2region 地址库。文件缺失或
// 损坏时仍可使用，但 Ready() 返回 false。
type Locator struct {
	mu    sync.RWMutex
	svc   *service.Ip2Region
	ready bool
	err   error
}

// Open 加载 IPv4（以及可选的 IPv6）地址库。加载失败不会导致致命错误：
// 服务会降级到未知国家策略。
func Open(v4Path, v6Path string) *Locator {
	l := &Locator{}
	var v4, v6 *service.Config
	if strings.TrimSpace(v4Path) != "" {
		cfg, err := service.NewV4Config(service.BufferCache, v4Path, 10)
		if err != nil {
			l.err = fmt.Errorf("加载 IPv4 地址库失败: %w", err)
			return l
		}
		v4 = cfg
	}
	if strings.TrimSpace(v6Path) != "" {
		cfg, err := service.NewV6Config(service.BufferCache, v6Path, 10)
		if err == nil {
			v6 = cfg
		}
	}
	if v4 == nil && v6 == nil {
		l.err = fmt.Errorf("未配置可用的 IP 地址库")
		return l
	}
	svc, err := service.NewIp2Region(v4, v6)
	if err != nil {
		l.err = err
		return l
	}
	l.svc = svc
	l.ready = true
	return l
}

func (l *Locator) Ready() bool {
	if l == nil {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.ready
}

func (l *Locator) Err() error {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.err
}

// Lookup 返回展示用国家名称与 ISO 代码。ip2region 记录格式为
// “国家|区域|省份|城市|ISP|ISO”。
func (l *Locator) Lookup(ip string) (string, string) {
	if l == nil {
		return "", ""
	}
	l.mu.RLock()
	svc := l.svc
	ready := l.ready
	l.mu.RUnlock()
	if !ready || svc == nil {
		return "", ""
	}
	raw, err := svc.Search(ip)
	if err != nil || raw == "" {
		return "", ""
	}
	return ParseRegion(raw)
}

// ParseRegion 将 ip2region 记录拆分为国家名称与 ISO 代码。
func ParseRegion(raw string) (string, string) {
	parts := strings.Split(raw, "|")
	name := strings.TrimSpace(parts[0])
	code := ""
	if len(parts) >= 6 {
		code = strings.ToUpper(strings.TrimSpace(parts[5]))
	}
	if code == "0" {
		code = ""
	}
	if name == "0" {
		name = ""
	}
	if code != "" && name == "" {
		name = CountryName(code)
	}
	return name, code
}

// IsLAN 报告回环、私有与链路本地地址。
func IsLAN(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

func (l *Locator) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	if l.svc != nil {
		l.svc.Close()
		l.svc = nil
	}
	l.ready = false
	l.mu.Unlock()
}
