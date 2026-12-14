package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SaveImage stores an uploaded photo under its generated file name.
func (s *Store) SaveImage(ctx context.Context, name, contentType string, data []byte, uploaderID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO images (name, content_type, data, uploader_id) VALUES ($1, $2, $3, $4)`,
		name, contentType, data, uploaderID)
	return err
}

// Image returns a stored photo's content type and bytes, or ErrNotFound.
func (s *Store) Image(ctx context.Context, name string) (string, []byte, error) {
	var contentType string
	var data []byte
	err := s.pool.QueryRow(ctx,
		`SELECT content_type, data FROM images WHERE name = $1`, name).Scan(&contentType, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return contentType, data, err
}
