package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatChannel is the Postgres NOTIFY channel new messages are announced on.
const ChatChannel = "talad_chat"

type Message struct {
	ID         int64     `json:"id"`
	OrderID    int64     `json:"orderId"`
	SenderID   int64     `json:"senderId"`
	SenderName string    `json:"senderName"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Messages returns up to `limit` messages of an order with an ID above afterID,
// oldest first. Callers check that the viewer is part of the order.
func (s *Store) Messages(ctx context.Context, orderID, afterID int64, limit int) ([]Message, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT m.id, m.order_id, m.sender_id, u.display_name, m.body, m.created_at
		 FROM messages m JOIN users u ON u.id = m.sender_id
		 WHERE m.order_id = $1 AND m.id > $2
		 ORDER BY m.id LIMIT $3`, orderID, afterID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Message, error) {
		var m Message
		err := row.Scan(&m.ID, &m.OrderID, &m.SenderID, &m.SenderName, &m.Body, &m.CreatedAt)
		return m, err
	})
}

// SendMessage saves a message and announces it on ChatChannel. Both happen in one
// transaction: Postgres delivers a NOTIFY only when its transaction commits, so a
// listener never hears about a message it can't read yet.
func (s *Store) SendMessage(ctx context.Context, orderID, senderID int64, body string) (Message, error) {
	m := Message{OrderID: orderID, SenderID: senderID, Body: body}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO messages (order_id, sender_id, body) VALUES ($1, $2, $3)
			 RETURNING id, created_at, (SELECT display_name FROM users WHERE id = $2)`,
			orderID, senderID, body).Scan(&m.ID, &m.CreatedAt, &m.SenderName); err != nil {
			return err
		}
		payload, err := json.Marshal(m) // at most ~4 KB: well under NOTIFY's 8000-byte limit
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `SELECT pg_notify($1, $2)`, ChatChannel, string(payload))
		return err
	})
	return m, err
}
