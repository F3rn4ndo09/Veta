// Package files stores uploaded images on disk, addressed by the SHA-256 of
// their content, with one metadata row per file. Storing the same bytes twice
// is a no-op that returns the existing row.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // decoders for image.DecodeConfig
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "golang.org/x/image/webp"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/files/dbq"
)

// MaxSize is the largest accepted file (10 MiB).
const MaxSize = 10 << 20

var (
	ErrTooLarge        = errors.New("files: larger than 10 MiB")
	ErrUnsupportedType = errors.New("files: only JPEG, PNG and WebP images are accepted")
	ErrNotFound        = errors.New("files: not found")
)

var allowed = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidSHA reports whether s is a lowercase hex SHA-256.
func ValidSHA(s string) bool { return shaRe.MatchString(s) }

// File is a stored file's metadata.
type File struct {
	SHA256       string    `json:"sha256"`
	ContentType  string    `json:"content_type"`
	Size         int64     `json:"size"`
	OriginalName string    `json:"original_name"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	CreatedAt    time.Time `json:"created_at"`
}

// Store keeps file bytes under dir and their metadata in the database.
type Store struct {
	pool *pgxpool.Pool
	dir  string
}

// NewStore returns a Store writing under dir.
func NewStore(pool *pgxpool.Pool, dir string) *Store { return &Store{pool: pool, dir: dir} }

// Pool returns the store's database pool.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

func (s *Store) path(sha string) string { return filepath.Join(s.dir, sha[:2], sha) }

func toFile(r dbq.File) File {
	f := File{SHA256: r.Sha256, ContentType: r.ContentType, Size: r.Size, OriginalName: r.OriginalName, CreatedAt: r.CreatedAt.Time}
	if r.Width.Valid {
		f.Width = int(r.Width.Int32)
	}
	if r.Height.Valid {
		f.Height = int(r.Height.Int32)
	}
	return f
}

func cleanName(n string) string {
	n = strings.ToValidUTF8(filepath.Base(strings.TrimSpace(n)), "")
	if n == "." || n == "/" {
		return ""
	}
	if utf8.RuneCountInString(n) > 200 {
		n = string([]rune(n)[:200])
	}
	return n
}

// Put reads r (at most MaxSize bytes), checks it is a supported image by its
// content, writes it to disk and records its row in tx.
func (s *Store) Put(ctx context.Context, tx pgx.Tx, r io.Reader, originalName string) (File, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return File{}, fmt.Errorf("files: read: %w", err)
	}
	if len(data) > MaxSize {
		return File{}, ErrTooLarge
	}
	if len(data) == 0 {
		return File{}, ErrUnsupportedType
	}
	ct := http.DetectContentType(data)
	if !allowed[ct] {
		return File{}, ErrUnsupportedType
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return File{}, ErrUnsupportedType
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	if err := s.write(sha, data); err != nil {
		return File{}, err
	}
	a := audit.ActorFrom(ctx)
	row, err := dbq.New(tx).InsertFile(ctx, dbq.InsertFileParams{
		Sha256: sha, ContentType: ct, Size: int64(len(data)), OriginalName: cleanName(originalName),
		Width: pgtype.Int4{Int32: int32(cfg.Width), Valid: true}, Height: pgtype.Int4{Int32: int32(cfg.Height), Valid: true},
		CreatedBy: a.UserID,
	})
	if err != nil {
		return File{}, fmt.Errorf("files: insert: %w", err)
	}
	return toFile(row), nil
}

// write stores data atomically (temp file + rename); an existing file with
// the same hash is left as it is.
func (s *Store) write(sha string, data []byte) error {
	final := s.path(sha)
	if _, err := os.Stat(final); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o750); err != nil {
		return fmt.Errorf("files: mkdir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(final), ".upload-*")
	if err != nil {
		return fmt.Errorf("files: temp: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("files: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("files: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("files: close: %w", err)
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return fmt.Errorf("files: rename: %w", err)
	}
	return nil
}

// Get returns a file's metadata.
func (s *Store) Get(ctx context.Context, sha string) (File, error) {
	if !ValidSHA(sha) {
		return File{}, ErrNotFound
	}
	r, err := dbq.New(s.pool).GetFile(ctx, sha)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("files: get: %w", err)
	}
	return toFile(r), nil
}

// Open returns the file's bytes and metadata.
func (s *Store) Open(ctx context.Context, sha string) (io.ReadSeekCloser, File, error) {
	f, err := s.Get(ctx, sha)
	if err != nil {
		return nil, File{}, err
	}
	fh, err := os.Open(s.path(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil, File{}, ErrNotFound
	}
	if err != nil {
		return nil, File{}, fmt.Errorf("files: open: %w", err)
	}
	return fh, f, nil
}
