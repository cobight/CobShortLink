package model

// 链接操作动作，用于操作记录展示与筛选。
const (
	LinkOpCreate  = "create"
	LinkOpUpdate  = "update"
	LinkOpDelete  = "delete"
	LinkOpRestore = "restore"
)

// LinkSnapshot 是链接在某一时刻的可恢复快照。
// 删除链接后原始行已不存在，恢复与审计展示都依赖该快照。
type LinkSnapshot struct {
	ID           int64    `json:"id"`
	DomainID     int64    `json:"domainId"`
	DomainHost   string   `json:"domainHost"`
	Code         string   `json:"code"`
	ShortURL     string   `json:"shortUrl"`
	Mode         string   `json:"mode"`
	TargetURL    string   `json:"targetUrl"`
	MediaID      *int64   `json:"mediaId,omitempty"`
	Title        string   `json:"title"`
	Status       int      `json:"status"`
	ExpiresAt    *int64   `json:"expiresAt,omitempty"`
	CountryAllow []string `json:"countryAllow"`
}

// Snapshot 生成链接快照；Domain 缺失时保留空域名。
func (l *Link) Snapshot() *LinkSnapshot {
	if l == nil {
		return nil
	}
	host := ""
	if l.Domain != nil {
		host = l.Domain.Host
	}
	short := l.ShortURL
	if short == "" && l.Domain != nil {
		short = trimRightSlash(l.Domain.BaseURL) + "/" + l.Code
	}
	countries := make([]string, len(l.CountryAllow))
	copy(countries, l.CountryAllow)
	return &LinkSnapshot{
		ID:           l.ID,
		DomainID:     l.DomainID,
		DomainHost:   host,
		Code:         l.Code,
		ShortURL:     short,
		Mode:         l.Mode,
		TargetURL:    l.TargetURL,
		MediaID:      l.MediaID,
		Title:        l.Title,
		Status:       l.Status,
		ExpiresAt:    l.ExpiresAt,
		CountryAllow: countries,
	}
}

// LinkOperation 记录一次链接增删改操作。
// 批量创建合并为一条记录，明细保存在 Items。
type LinkOperation struct {
	ID          int64          `json:"id"`
	BatchID     string         `json:"batchId,omitempty"`
	Action      string         `json:"action"`
	ActorID     *int64         `json:"actorId,omitempty"`
	ActorName   string         `json:"actorName"`
	LinkID      *int64         `json:"linkId,omitempty"`
	DomainID    int64          `json:"domainId"`
	DomainHost  string         `json:"domainHost"`
	Code        string         `json:"code,omitempty"`
	Mode        string         `json:"mode,omitempty"`
	Title       string         `json:"title,omitempty"`
	TargetURL   string         `json:"targetUrl,omitempty"`
	Status      int            `json:"status"`
	ItemCount   int            `json:"itemCount"`
	Items       []LinkSnapshot `json:"items,omitempty"`
	Before      *LinkSnapshot  `json:"before,omitempty"`
	After       *LinkSnapshot  `json:"after,omitempty"`
	SourceID    *int64         `json:"sourceId,omitempty"`
	RestoredAt  *int64         `json:"restoredAt,omitempty"`
	RestoreOpID *int64         `json:"restoreOpId,omitempty"`
	CanRestore  bool           `json:"canRestore"`
	CreatedAt   int64          `json:"createdAt"`
}

func trimRightSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
