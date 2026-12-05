package geo

import (
	"net"
	"strings"
)

// Decision 是请求针对链接白名单的判定结果。
type Decision struct {
	Allowed bool
	LAN     bool
	Country string
	Code    string
	Reason  string
}

// Evaluate 应用国家/地区白名单规则：
//   - 白名单为空：始终放行，不查询地址库；
//   - 内网：仅当 allowLAN 为 true 时放行；
//   - 已知国家：必须在白名单中；
//   - 未知国家或地址库缺失：按 unknownPolicy（"allow"/"deny"）处理。
func Evaluate(allow []string, ip net.IP, allowLAN bool, unknownPolicy string, loc *Locator) Decision {
	if len(allow) == 0 {
		return Decision{Allowed: true, Reason: "no_allowlist"}
	}
	if ip == nil {
		return Decision{Allowed: strings.EqualFold(unknownPolicy, "allow"), Reason: "no_ip"}
	}
	if IsLAN(ip) {
		return Decision{Allowed: allowLAN, LAN: true, Reason: "lan"}
	}
	name, code := loc.Lookup(ip.String())
	d := Decision{Country: name, Code: code}
	if code == "" {
		d.Allowed = strings.EqualFold(unknownPolicy, "allow")
		d.Reason = "unknown"
		return d
	}
	for _, c := range allow {
		if strings.EqualFold(c, code) {
			d.Allowed = true
			d.Reason = "matched"
			return d
		}
	}
	d.Allowed = false
	d.Reason = "not_allowed"
	return d
}
