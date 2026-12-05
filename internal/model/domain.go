package model

// Domain 是一个短链域名。Host 唯一且大小写不敏感；
// 最多只能有一行 IsDefault = true。
type Domain struct {
	ID        int64  `json:"id"`
	Host      string `json:"host"`
	BaseURL   string `json:"baseUrl"`
	Name      string `json:"name"`
	Status    int    `json:"status"`
	IsDefault bool   `json:"isDefault"`
	LinkCount int64  `json:"linkCount"`
	CreatedBy *int64 `json:"createdBy,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}
