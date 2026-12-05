package visit

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// Recorder 批量写入访问记录，使高频跳转无需等待 SQLite。
// 队列有界：队列满时丢弃并计数，而不是
// 阻塞请求路径。
type Recorder struct {
	store    *store.Store
	log      *slog.Logger
	ch       chan *model.Visit
	batch    int
	interval time.Duration

	wg     sync.WaitGroup
	mu     sync.Mutex
	drops  int64
	closed bool
}

func NewRecorder(st *store.Store, log *slog.Logger) *Recorder {
	return &Recorder{store: st, log: log, ch: make(chan *model.Visit, 4096), batch: 100, interval: 200 * time.Millisecond}
}

// Record 非阻塞地将访问记录入队。
func (r *Recorder) Record(v *model.Visit) {
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return
	}
	select {
	case r.ch <- v:
	default:
		r.mu.Lock()
		r.drops++
		drops := r.drops
		r.mu.Unlock()
		if drops%100 == 1 {
			r.log.Warn("访问日志队列已满，丢弃记录", "dropped", drops)
		}
	}
}

// Start 启动批量写入器。
func (r *Recorder) Start(ctx context.Context) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		batch := make([]*model.Visit, 0, r.batch)
		flush := func() {
			if len(batch) == 0 {
				return
			}
			writeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := r.store.InsertVisits(writeCtx, batch); err != nil {
				r.log.Error("写入访问日志失败", "count", len(batch), "error", err)
			}
			cancel()
			batch = batch[:0]
		}
		for {
			select {
			case v := <-r.ch:
				batch = append(batch, v)
				if len(batch) >= r.batch {
					flush()
				}
			case <-ticker.C:
				flush()
			case <-ctx.Done():
				for {
					select {
					case v := <-r.ch:
						batch = append(batch, v)
					default:
						flush()
						return
					}
				}
			}
		}
	}()
}

// Close 停止接收记录并刷新队列。请在取消
// 传给 Start 的 context 后调用。
func (r *Recorder) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *Recorder) Drops() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.drops
}
