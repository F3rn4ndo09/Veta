package helpdesk_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
)

// The handler is tested with a stand-in guard: the caller is X-Test-User and
// its permissions are X-Test-Perms. cmd/veta tests the real chain.
type httpEnv struct {
	*env
	h http.Handler
}

func newHTTP(t *testing.T) *httpEnv {
	t.Helper()
	e := newEnv(t)
	perms := func(r *http.Request) []string { return strings.Split(r.Header.Get("X-Test-Perms"), ",") }
	guard := func(perm string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if perm != "" && !slices.Contains(perms(r), perm) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}
	mux := http.NewServeMux()
	helpdesk.NewHandler(helpdesk.HandlerDeps{
		Service: e.svc,
		Files:   files.NewStore(e.pool, t.TempDir()),
		Caller: func(r *http.Request) (uuid.UUID, bool) {
			id, err := uuid.Parse(r.Header.Get("X-Test-User"))
			return id, err == nil
		},
		Can: func(r *http.Request, p string) (bool, error) { return slices.Contains(perms(r), p), nil },
	}).Register(mux, guard)
	return &httpEnv{env: e, h: mux}
}

func (e *httpEnv) do(v helpdesk.Viewer, method, path string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("X-Test-User", v.ID.String())
	if v.Attender {
		r.Header.Set("X-Test-Perms", "servicio.mesa.atender")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func (e *httpEnv) upload(v helpdesk.Viewer) string {
	e.t.Helper()
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "captura.png")
	_, _ = fw.Write(img.Bytes())
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/helpdesk/uploads", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("X-Test-User", v.ID.String())
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	var f struct{ SHA256 string }
	_ = json.Unmarshal(rec.Body.Bytes(), &f)
	return f.SHA256
}

func TestHTTP_CreateListGet(t *testing.T) {
	e := newHTTP(t)
	sha := e.upload(e.requester)
	rec := e.do(e.requester, "POST", "/api/v1/helpdesk/tickets", map[string]any{
		"category_id": e.category, "priority": "media", "title": "Sin internet", "description": "Caja 2", "attachments": []string{sha},
	})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "TIC-2026-0001") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(e.requester, "GET", "/api/v1/helpdesk/tickets?scope=mine", nil)
	var list struct {
		Items []helpdesk.Ticket
		Total int
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if rec.Code != 200 || list.Total != 1 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(e.requester, "GET", "/api/v1/helpdesk/tickets/TIC-2026-0001", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), sha) || !strings.Contains(rec.Body.String(), `"can"`) {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(e.requester, "GET", "/api/v1/helpdesk/tickets/TIC-2026-0001/attachments/"+sha, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("attachment = %d %s", rec.Code, rec.Header())
	}
	rec = e.do(e.attender, "GET", "/api/v1/helpdesk/summary", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"open":1`) {
		t.Fatalf("summary = %d %s", rec.Code, rec.Body)
	}
}

func TestHTTP_AttachmentOtherUser404(t *testing.T) {
	e := newHTTP(t)
	sha := e.upload(e.requester)
	if rec := e.do(e.requester, "POST", "/api/v1/helpdesk/tickets", map[string]any{
		"category_id": e.category, "priority": "media", "title": "t", "description": "d", "attachments": []string{sha},
	}); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	for _, path := range []string{
		"/api/v1/helpdesk/tickets/TIC-2026-0001",
		"/api/v1/helpdesk/tickets/TIC-2026-0001/attachments/" + sha,
	} {
		if rec := e.do(e.other, "GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
}

func TestHTTP_InternalCommentForbidden(t *testing.T) {
	e := newHTTP(t)
	tk := e.create(e.requester, "media")
	rec := e.do(e.requester, "POST", "/api/v1/helpdesk/tickets/"+tk.Code+"/comments", map[string]any{"body": "x", "internal": true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func TestHTTP_StatusConflict(t *testing.T) {
	e := newHTTP(t)
	tk := e.create(e.requester, "media")
	rec := e.do(e.requester, "POST", "/api/v1/helpdesk/tickets/"+tk.Code+"/status", map[string]any{"status": "cerrado"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	rec = e.do(e.attender, "POST", "/api/v1/helpdesk/tickets/"+tk.Code+"/status", map[string]any{"status": "resuelto"})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "solution") {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func TestHTTP_ConfigRequiresPerm(t *testing.T) {
	e := newHTTP(t)
	rec := e.do(e.attender, "PUT", "/api/v1/helpdesk/sla/alta", map[string]any{"response_minutes": 30, "resolution_minutes": 240, "always": false})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("= %d", rec.Code)
	}
	rec = e.do(e.attender, "POST", "/api/v1/helpdesk/categories", map[string]any{"name": "Cámaras", "active": true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("= %d", rec.Code)
	}
	if rec := e.do(e.requester, "GET", "/api/v1/helpdesk/sla", nil); rec.Code != 200 {
		t.Fatalf("sla read = %d", rec.Code)
	}
	if err := e.svc.PutSLA(context.Background(), helpdesk.SLA{Priority: "alta", ResponseMinutes: 600, ResolutionMinutes: 60}); err == nil {
		t.Fatal("response > resolution accepted")
	}
}
