package visit

import (
	"context"
	"log/slog"
	"time"

	"github.com/cobight/CobShortLink/internal/store"
)

// RunRetention 在启动时以及之后每天删除超过
// 保留期的访问记录。非正的保留天数表示关闭清理。
func RunRetention(ctx context.Context, st *store.Store, days int, log *slog.Logger) {
	if days <= 0 {
		return
	}
	tick := func() {
		cutoff := time.Now().AddDate(0, 0, -days).Unix()
		n, err := st.DeleteVisitsBefore(ctx, cutoff)
		if err != nil {
			log.Error("清理过期访问日志失败", "error", err)
			return
		}
		if n > 0 {
			log.Info("已清理过期访问日志", "rows", n, "days", days)
		}
	}
	tick()
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tick()
			}
		}
	}()
}
