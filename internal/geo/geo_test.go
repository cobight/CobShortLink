package geo

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/cobight/CobShortLink/assets"
)

func TestParseRegion(t *testing.T) {
	name, code := ParseRegion("中国|0|广东省|深圳市|电信|CN")
	if name != "中国" || code != "CN" {
		t.Fatalf("%q %q", name, code)
	}
	name, code = ParseRegion("0|0|0|0|0|0")
	if name != "" || code != "" {
		t.Fatalf("empty region: %q %q", name, code)
	}
	name, code = ParseRegion("United States|0|0|0|0|US")
	if name != "United States" || code != "US" {
		t.Fatalf("%q %q", name, code)
	}
}

func TestIsLAN(t *testing.T) {
	lan := []string{"127.0.0.1", "10.1.2.3", "172.16.5.4", "192.168.1.2", "::1", "fe80::1", "fc00::1"}
	for _, s := range lan {
		if !IsLAN(net.ParseIP(s)) {
			t.Fatalf("%s should be LAN", s)
		}
	}
	if IsLAN(net.ParseIP("8.8.8.8")) {
		t.Fatal("8.8.8.8 is not LAN")
	}
}

func TestEvaluate(t *testing.T) {
	// 白名单为空：即使没有地址库也始终放行，但仍允许记录局域网信息。
	if d := Evaluate(nil, net.ParseIP("8.8.8.8"), false, "deny", nil); !d.Allowed {
		t.Fatal("empty allowlist must allow")
	}
	if d := Evaluate(nil, net.ParseIP("127.0.0.1"), false, "deny", nil); !d.Allowed || d.Code != "LAN" || d.Country != "局域网" {
		t.Fatalf("empty allowlist should allow and mark LAN: %+v", d)
	}
	if d := Evaluate(nil, nil, false, "deny", nil); !d.Allowed {
		t.Fatal("empty allowlist should allow missing IP")
	}
	// 内网是否放行由 allowLAN 决定。
	if d := Evaluate([]string{"CN"}, net.ParseIP("127.0.0.1"), true, "deny", nil); !d.Allowed || !d.LAN {
		t.Fatalf("LAN should be allowed: %+v", d)
	}
	if d := Evaluate([]string{"CN"}, net.ParseIP("127.0.0.1"), false, "deny", nil); d.Allowed {
		t.Fatal("LAN should be blocked when allowLAN=false")
	}
	// 无地址库时的未知国家遵循 unknownCountryPolicy。
	if d := Evaluate([]string{"CN"}, net.ParseIP("8.8.8.8"), true, "deny", nil); d.Allowed {
		t.Fatal("unknown country should be denied by default")
	}
	if d := Evaluate([]string{"CN"}, net.ParseIP("8.8.8.8"), true, "allow", nil); !d.Allowed {
		t.Fatal("unknown country should follow allow policy")
	}
	if d := Evaluate([]string{"CN"}, nil, true, "deny", nil); d.Allowed {
		t.Fatal("missing IP should deny")
	}
}

// TestEvaluateCountryWithoutAllowlist 验证白名单为空时仍会查询地址库，
// 否则访问日志里的国家会一直是“未知”。
func TestEvaluateCountryWithoutAllowlist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ip2region_v4.xdb")
	if err := os.WriteFile(path, assets.GeoV4(), 0o644); err != nil {
		t.Fatal(err)
	}
	loc := Open(path, "")
	defer loc.Close()
	if !loc.Ready() {
		t.Fatalf("地址库未加载: %v", loc.Err())
	}
	d := Evaluate(nil, net.ParseIP("8.8.8.8"), true, "deny", loc)
	if !d.Allowed {
		t.Fatalf("空白名单应放行: %+v", d)
	}
	if d.Country == "" {
		t.Fatalf("空白名单也应记录国家: %+v", d)
	}
}
