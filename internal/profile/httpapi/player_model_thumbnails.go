package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime/multipart"
	"os"
	"strings"

	"ourtaiko.dev/net/internal/kit/cover"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/web"
)

// The picture of a model's file (0064_player_model_thumbnails) is drawn by the browser that
// uploads it, as this server cannot, and comes in the same form. It may be missing: a browser
// without WebGL draws none.

// thumbnailBytes is the most a picture may have as it is sent.
const thumbnailBytes = 1024 * 1024

// modelThumbnail is a picture of a model's file, ready to be stored; the zero value is none.
type modelThumbnail struct {
	// name is its key in the store (player_model_versions.thumbnail).
	name, digest string
	data         []byte
}

// column is the picture's name for the database, nil for none.
func (t modelThumbnail) column() *string {
	if t.name == "" {
		return nil
	}
	return &t.name
}

// thumbnailColumn is the path of the picture that the column names, "" for none.
func thumbnailColumn(column string) string {
	return `COALESCE('` + PlayerModelFolder + `'||` + column + `,'')`
}

// readThumbnail reads the picture of the file hash from a form's file field `thumbnail`, if there
// is one.
func readThumbnail(ctx context.Context, form *multipart.Form, hash string) (t modelThumbnail, err error) {
	invalid := web.NewProblem(422, "THUMBNAIL_INVALID", "缩略图必须是有效的 JPG、PNG 或 WebP，最大 1 MiB")
	sent := form.File["thumbnail"]
	switch {
	case len(sent) == 0:
		return t, nil
	case len(sent) > 1 || sent[0].Size > thumbnailBytes:
		return t, invalid
	}
	data, err := readUpload(sent[0])
	if err != nil {
		return t, err
	}
	if t.data, err = cover.EncodeThumbnail(ctx, data); err != nil {
		if errors.Is(err, cover.ErrInvalid) {
			err = invalid
		}
		return modelThumbnail{}, err
	}
	sum := sha256.Sum256(t.data)
	t.digest = hex.EncodeToString(sum[:])
	t.name = hash + "-" + t.digest[:16] + ".webp"
	return t, nil
}

// storeThumbnail writes a picture, unless there is none or it is there already.
func (s *Server) storeThumbnail(ctx context.Context, t modelThumbnail) error {
	if t.name == "" {
		return nil
	}
	err := s.Config.Models.Put(ctx, t.name, bytes.NewReader(t.data), int64(len(t.data)), "image/webp", t.digest)
	if err != nil && !objectstore.AlreadyStored(err) && !errors.Is(err, os.ErrExist) {
		return modelStorage(err)
	}
	return nil
}

// thumbnailName is the name of the picture at path, "" for none.
func thumbnailName(path string) string { return strings.TrimPrefix(path, PlayerModelFolder) }
