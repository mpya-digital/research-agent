package postgres

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/services"
)

// StatusListener keeps one database connection on LISTEN question_status and
// hands each status change to the subscribers of that question set (RA-63).
// This works across processes: whoever changes a status, every API instance
// listening hears it.
type StatusListener struct {
	pool *pgxpool.Pool

	mu          sync.Mutex
	subscribers map[string]map[chan services.QuestionStatus]struct{} // by set id
}

func NewStatusListener(pool *pgxpool.Pool) *StatusListener {
	return &StatusListener{pool: pool, subscribers: map[string]map[chan services.QuestionStatus]struct{}{}}
}

// subscriberBuffer is how many changes a slow subscriber may fall behind
// before it is dropped. A dropped subscriber's channel is closed; the browser
// reconnects and starts again from a fresh snapshot.
const subscriberBuffer = 64

// Subscribe returns status changes for one set until stop is called or the
// channel is closed.
func (l *StatusListener) Subscribe(setID string) (changes <-chan services.QuestionStatus, stop func()) {
	ch := make(chan services.QuestionStatus, subscriberBuffer)
	l.mu.Lock()
	if l.subscribers[setID] == nil {
		l.subscribers[setID] = map[chan services.QuestionStatus]struct{}{}
	}
	l.subscribers[setID][ch] = struct{}{}
	l.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if _, ok := l.subscribers[setID][ch]; ok {
				delete(l.subscribers[setID], ch)
				close(ch)
			}
			if len(l.subscribers[setID]) == 0 {
				delete(l.subscribers, setID)
			}
		})
	}
}

// Run listens until ctx is done, reconnecting with a growing pause when the
// connection is lost.
func (l *StatusListener) Run(ctx context.Context) {
	pause := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := l.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			pause = time.Second // it had been working; start over
		}
		slog.Warn("status listener lost its connection; reconnecting", "error", err, "in", pause)
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 30*time.Second)
	}
}

func (l *StatusListener) listen(ctx context.Context) error {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// LISTEN belongs to this connection, so take it out of the pool for good.
	c := conn.Hijack()
	defer c.Close(context.Background())

	if _, err := c.Exec(ctx, "listen "+StatusChannel); err != nil {
		return err
	}
	for {
		n, err := c.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		status, err := ParseStatusNotice(n.Payload)
		if err != nil {
			slog.Warn("ignoring bad status notice", "payload", n.Payload, "error", err)
			continue
		}
		l.publish(status)
	}
}

func (l *StatusListener) publish(status services.QuestionStatus) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ch := range l.subscribers[status.SetID] {
		select {
		case ch <- status:
		default: // too far behind: drop it rather than block everyone else
			delete(l.subscribers[status.SetID], ch)
			close(ch)
		}
	}
}
