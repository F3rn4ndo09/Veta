package files_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 119, G: 97, B: 79, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func put(t *testing.T, st *files.Store, data []byte, name string) (files.File, error) {
	t.Helper()
	pool := st.Pool()
	var f files.File
	err := db.InTx(context.Background(), pool, func(tx pgx.Tx) error {
		var err error
		f, err = st.Put(context.Background(), tx, bytes.NewReader(data), name)
		return err
	})
	return f, err
}

func newStore(t *testing.T) (*files.Store, string) {
	dir := t.TempDir()
	return files.NewStore(testdb.New(t), dir), dir
}

func TestPut_Dedup(t *testing.T) {
	st, _ := newStore(t)
	data := pngBytes(t)
	a, err := put(t, st, data, "a.png")
	if err != nil {
		t.Fatal(err)
	}
	b, err := put(t, st, data, "b.png")
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 || len(a.SHA256) != 64 || a.ContentType != "image/png" || a.Width != 3 || a.Height != 2 {
		t.Fatalf("got %+v / %+v", a, b)
	}
	var n int
	if err := st.Pool().QueryRow(context.Background(), "SELECT count(*) FROM files").Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows: %d %v", n, err)
	}
}

func TestPut_RejectsByContent(t *testing.T) {
	st, _ := newStore(t)
	if _, err := put(t, st, []byte("%PDF-1.7\n%âãÏÓ\n1 0 obj\n"), "foto.jpg"); !errors.Is(err, files.ErrUnsupportedType) {
		t.Fatalf("got %v", err)
	}
}

func TestPut_TooLarge(t *testing.T) {
	st, dir := newStore(t)
	data := append(pngBytes(t), make([]byte, files.MaxSize)...)
	if _, err := put(t, st, data, "big.png"); !errors.Is(err, files.ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		sub, _ := os.ReadDir(dir + "/" + e.Name())
		if !e.IsDir() || len(sub) > 0 {
			t.Fatalf("leftover file: %s", e.Name())
		}
	}
}

func TestServe_ETag(t *testing.T) {
	st, _ := newStore(t)
	f, err := put(t, st, pngBytes(t), "a.png")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	files.NewHandler(st).Register(mux, func(string) func(http.Handler) http.Handler {
		return func(h http.Handler) http.Handler { return h }
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/files/"+f.SHA256, nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("ETag") != `"`+f.SHA256+`"` {
		t.Fatalf("get: %d %v", rec.Code, rec.Header())
	}
	req := httptest.NewRequest("GET", "/api/v1/files/"+f.SHA256, nil)
	req.Header.Set("If-None-Match", `"`+f.SHA256+`"`)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("conditional: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/files/"+string(bytes.Repeat([]byte("a"), 64)), nil))
	if rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
}
