// Package assets 内嵌随二进制发布的离线数据文件。
package assets

import _ "embed"

//go:embed ip2region_v4.xdb
var geoV4 []byte

// GeoV4 返回内嵌的 ip2region IPv4 地址库。
func GeoV4() []byte { return geoV4 }
