package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SaveImage stores an uploaded photo and its thumbnail under its generated file name.
func (s *Store) SaveImage(ctx context.Context, name, contentType string, data, thumb []byte, uploaderID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO images (name, content_type, data, thumb, uploader_id) VALUES ($1, $2, $3, $4, $5)`,
		name, contentType, data, thumb, uploaderID)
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

// Thumb returns a photo's thumbnail. If the photo has none yet, thumb is nil and
// original holds the full image so the caller can make one.
func (s *Store) Thumb(ctx context.Context, name string) (thumb, original []byte, err error) {
	err = s.pool.QueryRow(ctx,
		`SELECT thumb, CASE WHEN thumb IS NULL THEN data END FROM images WHERE name = $1`, name).Scan(&thumb, &original)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	return thumb, original, err
}

// SetThumb saves a thumbnail made after the upload.
func (s *Store) SetThumb(ctx context.Context, name string, thumb []byte) error {
	_, err := s.pool.Exec(ctx, `UPDATE images SET thumb = $2 WHERE name = $1`, name, thumb)
	return err
}
