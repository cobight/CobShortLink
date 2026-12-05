package model

// Session 只存储 Cookie token 的 SHA-256；明文 token
// 从不落库。
type Session struct {
	TokenHash  string `json:"-"`
	UserID     int64  `json:"userId"`
	IP         string `json:"ip"`
	UA         string `json:"ua"`
	CreatedAt  int64  `json:"createdAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	ExpiresAt  int64  `json:"expiresAt"`
}
