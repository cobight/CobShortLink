package media

import (
	"sync"
	"time"
)

// uploadLimiter 按用户维护最近一小时的成功上传时间窗口。
// 只保留最多 limit 个时间点，内存占用很小。
type uploadLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	hits   map[int64][]time.Time
}

func newUploadLimiter(limit int) *uploadLimiter {
	if limit < 0 {
		limit = 0
	}
	return &uploadLimiter{
		limit:  limit,
		window: time.Hour,
		now:    time.Now,
		hits:   map[int64][]time.Time{},
	}
}

// allow 预占一次配额；达到上限时返回 false。
func (l *uploadLimiter) allow(userID int64) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	now := l.now()
	cutoff := now.Add(-l.window)
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.hits[userID][:0]
	for _, t := range l.hits[userID] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.hits[userID] = kept
		return false
	}
	l.hits[userID] = append(kept, now)
	return true
}

// refund 在上传失败时归还最近一次预占的配额。
func (l *uploadLimiter) refund(userID int64) {
	if l == nil || l.limit <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	hits := l.hits[userID]
	if len(hits) > 0 {
		l.hits[userID] = hits[:len(hits)-1]
	}
}
