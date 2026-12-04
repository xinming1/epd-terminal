package store

import (
	"database/sql"
	"time"
)

// Image 对应 images 表。
type Image struct {
	ID          string
	ContentHash string
	OrigPath    string
	BitmapPath  string
	Width       int64
	Height      int64
	CreatedAt   string
}

// GetImage 按 id 查询；不存在返回 ErrNotFound。
func (s *Store) GetImage(id string) (*Image, error) {
	row := s.db.QueryRow(`SELECT id, content_hash, orig_path, bitmap_path, width, height, created_at FROM images WHERE id = ?`, id)
	im := &Image{}
	var hash, orig, bitmap, createdAt sql.NullString
	var width, height sql.NullInt64
	err := row.Scan(&im.ID, &hash, &orig, &bitmap, &width, &height, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	im.ContentHash = hash.String
	im.OrigPath = orig.String
	im.BitmapPath = bitmap.String
	im.Width = width.Int64
	im.Height = height.Int64
	im.CreatedAt = createdAt.String
	return im, nil
}

// GetImageByHash 按内容 hash 查询（幂等去重）；不存在返回 ErrNotFound。
func (s *Store) GetImageByHash(hash string) (*Image, error) {
	row := s.db.QueryRow(`SELECT id, content_hash, orig_path, bitmap_path, width, height, created_at FROM images WHERE content_hash = ?`, hash)
	im := &Image{}
	var h, orig, bitmap, createdAt sql.NullString
	var width, height sql.NullInt64
	err := row.Scan(&im.ID, &h, &orig, &bitmap, &width, &height, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	im.ContentHash = h.String
	im.OrigPath = orig.String
	im.BitmapPath = bitmap.String
	im.Width = width.Int64
	im.Height = height.Int64
	im.CreatedAt = createdAt.String
	return im, nil
}

// PutImage 写入图片元数据（UPSERT）。
func (s *Store) PutImage(im *Image) error {
	_, err := s.db.Exec(`INSERT INTO images (id, content_hash, orig_path, bitmap_path, width, height, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			content_hash = excluded.content_hash,
			orig_path = excluded.orig_path,
			bitmap_path = excluded.bitmap_path,
			width = excluded.width,
			height = excluded.height`,
		im.ID, im.ContentHash, im.OrigPath, im.BitmapPath, im.Width, im.Height, time.Now().UTC().Format(time.RFC3339))
	return err
}

// DeleteImage 删除图片元数据。
func (s *Store) DeleteImage(id string) error {
	_, err := s.db.Exec(`DELETE FROM images WHERE id = ?`, id)
	return err
}

// ListImages 列出所有图片元数据（按创建时间倒序）。
func (s *Store) ListImages() ([]*Image, error) {
	rows, err := s.db.Query(`SELECT id, content_hash, orig_path, bitmap_path, width, height, created_at FROM images ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Image
	for rows.Next() {
		im := &Image{}
		var hash, orig, bitmap, createdAt sql.NullString
		var width, height sql.NullInt64
		if err := rows.Scan(&im.ID, &hash, &orig, &bitmap, &width, &height, &createdAt); err != nil {
			return nil, err
		}
		im.ContentHash = hash.String
		im.OrigPath = orig.String
		im.BitmapPath = bitmap.String
		im.Width = width.Int64
		im.Height = height.Int64
		im.CreatedAt = createdAt.String
		out = append(out, im)
	}
	return out, rows.Err()
}
