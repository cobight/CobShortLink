package model

const (
	LinkModeRedirect = "redirect"
	LinkModeImage    = "image"
)

// Link 是限定在某个域名下的短码。唯一键为
// (domain_id, code)，因此同一短码可存在于不同域名。
type Link struct {
	ID           int64    `json:"id"`
	DomainID     int64    `json:"domainId"`
	Domain       *Domain  `json:"domain,omitempty"`
	Code         string   `json:"code"`
	Mode         string   `json:"mode"`
	TargetURL    string   `json:"targetUrl"`
	MediaID      *int64   `json:"mediaId,omitempty"`
	Media        *Media   `json:"media,omitempty"`
	Title        string   `json:"title"`
	Status       int      `json:"status"`
	ExpiresAt    *int64   `json:"expiresAt,omitempty"`
	CountryAllow []string `json:"countryAllow"`
	HitCount     int64    `json:"hitCount"`
	LastHitAt    *int64   `json:"lastHitAt,omitempty"`
	ShortURL     string   `json:"shortUrl"`
	CreatedBy    *int64   `json:"createdBy,omitempty"`
	UpdatedBy    *int64   `json:"updatedBy,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	UpdatedAt    int64    `json:"updatedAt"`
}
