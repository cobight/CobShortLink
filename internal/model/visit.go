package model

const (
	VisitResultHit      = "hit"
	VisitResultBlocked  = "blocked"
	VisitResultDisabled = "disabled"
	VisitResultExpired  = "expired"
	VisitResultError    = "error"
)

// Visit 是对短链端口的一次已处理请求记录。
type Visit struct {
	ID          int64  `json:"id"`
	LinkID      int64  `json:"linkId"`
	DomainID    int64  `json:"domainId"`
	DomainHost  string `json:"domainHost,omitempty"`
	LinkCode    string `json:"linkCode,omitempty"`
	VisitedAt   int64  `json:"visitedAt"`
	Result      string `json:"result"`
	StatusCode  int    `json:"statusCode"`
	IP          string `json:"ip"`
	IPSource    string `json:"ipSource"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	UA          string `json:"ua"`
	Referer     string `json:"referer"`
}
