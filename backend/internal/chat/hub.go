// Package chat delivers chat messages to the people watching a conversation.
//
// Vercel may run several copies of the server, and the buyer and the seller can
// be connected to different ones. So a message is not handed straight from one
// WebSocket to the other. It is saved in Postgres, which announces it with
// NOTIFY; every server copy that has someone connected LISTENs, and passes the
// message to its own connections for that order.
//
//	sender ─▶ server A ─▶ INSERT + NOTIFY ─▶ Postgres ─▶ LISTEN on A and B ─▶ hub ─▶ WebSockets
package chat

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KittiphongDev/talad/backend/internal/store"
)

// Resync is sent to every subscriber after the listener lost its connection and
// came back: messages may have been missed in between, so the reader should reload.
var Resync = store.Message{}

// Subscription receives the messages of one order. Read from C; call Close when done.
type Subscription struct {
	C       chan store.Message
	orderID int64
	hub     *Hub
	once    sync.Once
}

// Hub keeps track of who is watching which order and runs the Postgres listener.
type Hub struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	mu    sync.Mutex
	rooms map[int64]map[*Subscription]struct{}
	count int                // subscriptions across all rooms
	stop  context.CancelFunc // stops the listener; nil when it isn't running
	ready chan struct{}      // closed once the listener is LISTENing
}

func NewHub(pool *pgxpool.Pool, log *slog.Logger) *Hub {
	return &Hub{pool: pool, log: log, rooms: map[int64]map[*Subscription]struct{}{}, ready: make(chan struct{})}
}

// Subscribe starts receiving an order's new messages. The listener starts with the
// first subscription and stops after the last one closes, so an idle server holds
// no database connection open (and Neon can let the database sleep).
func (h *Hub) Subscribe(orderID int64) *Subscription {
	sub := &Subscription{C: make(chan store.Message, 32), orderID: orderID, hub: h}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[orderID] == nil {
		h.rooms[orderID] = map[*Subscription]struct{}{}
	}
	h.rooms[orderID][sub] = struct{}{}
	h.count++
	if h.count == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		h.stop = cancel
		go h.listen(ctx, h.ready)
	}
	return sub
}

// Ready is closed once messages sent from now on will reach the subscription.
func (s *Subscription) Ready() <-chan struct{} {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.hub.ready
}

func (s *Subscription) Close() {
	s.once.Do(func() {
		h := s.hub
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.rooms[s.orderID], s)
		if len(h.rooms[s.orderID]) == 0 {
			delete(h.rooms, s.orderID)
		}
		h.count--
		if h.count == 0 && h.stop != nil {
			h.stop()
			h.stop = nil
			h.ready = make(chan struct{}) // the next listener signals afresh
		}
	})
}

// deliver hands a message to everyone watching its order. A subscriber whose
// buffer is full is skipped rather than allowed to hold up the rest; it will
// catch up from the database when it reconnects.
func (h *Hub) deliver(m store.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.rooms[m.OrderID] {
		select {
		case sub.C <- m:
		default:
			h.log.Warn("chat subscriber too slow, dropped a message", "order_id", m.OrderID)
		}
	}
}

func (h *Hub) resyncAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, room := range h.rooms {
		for sub := range room {
			select {
			case sub.C <- Resync:
			default:
			}
		}
	}
}

// listen keeps a LISTEN connection open until ctx ends, reconnecting with a
// growing pause if it drops.
func (h *Hub) listen(ctx context.Context, ready chan struct{}) {
	backoff := 500 * time.Millisecond
	first := true
	for {
		err := h.listenOnce(ctx, func() {
			if first {
				close(ready)
				first = false
			} else {
				h.resyncAll()
			}
			backoff = 500 * time.Millisecond
		})
		if ctx.Err() != nil {
			return
		}
		h.log.Warn("chat listener lost its connection", "err", err, "retry_in", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 15*time.Second)
	}
}

func (h *Hub) listenOnce(ctx context.Context, onListening func()) error {
	conn, err := h.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// Take the connection out of the pool: a pooled connection still LISTENing
	// would later be handed to an ordinary query and keep collecting notifications.
	pgConn := conn.Hijack()
	defer pgConn.Close(context.WithoutCancel(ctx))

	if _, err := pgConn.Exec(ctx, "LISTEN "+store.ChatChannel); err != nil {
		return err
	}
	onListening()
	for {
		n, err := pgConn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var m store.Message
		if err := json.Unmarshal([]byte(n.Payload), &m); err != nil {
			h.log.Warn("bad chat notification", "err", err)
			continue
		}
		h.deliver(m)
	}
}
