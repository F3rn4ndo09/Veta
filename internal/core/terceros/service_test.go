package terceros_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/core/terceros"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func juridica(doc string) terceros.Input {
	return terceros.Input{
		DocType: terceros.DocNIT, DocNumber: doc, PersonType: "juridica",
		BusinessName: "Muebles de Prueba SAS", MunicipioDane: "08001", IsCustomer: true,
	}
}

func natural(doc, first, last string) terceros.Input {
	return terceros.Input{
		DocType: terceros.DocCedulaCiudadania, DocNumber: doc, PersonType: "natural",
		FirstName: first, LastName: last, MunicipioDane: "11001",
	}
}

func newSvc(t *testing.T) *terceros.Service {
	t.Helper()
	return terceros.NewService(testdb.New(t))
}

func isField(err error, field string) bool {
	var ve *terceros.ValidationError
	return errors.As(err, &ve) && ve.Field == field
}

func TestCreate_DuplicateAcrossFormats(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	first, err := svc.Create(ctx, juridica("800.197.268-4"))
	if err != nil {
		t.Fatal(err)
	}
	if first.DocNumber != "800197268" || first.DV == nil || *first.DV != 4 {
		t.Fatalf("stored %q dv=%v", first.DocNumber, first.DV)
	}
	for _, form := range []string{"800197268", "NIT 800197268", "800.197.268-4"} {
		if _, err := svc.Create(ctx, juridica(form)); !errors.Is(err, terceros.ErrDuplicate) {
			t.Errorf("%q: err = %v, want ErrDuplicate", form, err)
		}
	}
}

func TestCreate_NumberGarbageAndZeros(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	if _, err := svc.Create(ctx, juridica("800197268")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, juridica("0800197268")); !errors.Is(err, terceros.ErrDuplicate) {
		t.Fatalf("leading zero duplicate: %v", err)
	}
	if _, err := svc.Create(ctx, juridica("N.I.T. 800.197.268-4")); !errors.Is(err, terceros.ErrDuplicate) {
		t.Fatalf("labelled duplicate: %v", err)
	}
	for _, doc := range []string{"0", "000", "ABC123", "12abc34", "1e5", "CC 800197268"} {
		if _, err := svc.Create(ctx, juridica(doc)); !isField(err, "doc_number") {
			t.Errorf("%q: %v", doc, err)
		}
	}
	p := natural("AB=1", "Bob", "Smith")
	p.DocType = terceros.DocPasaporte
	if _, err := svc.Create(ctx, p); !isField(err, "doc_number") {
		t.Errorf("passport with '=': %v", err)
	}
}

func TestCreate_DVMismatch(t *testing.T) {
	svc := newSvc(t)
	if _, err := svc.Create(context.Background(), juridica("800197268-5")); !errors.Is(err, terceros.ErrDVMismatch) {
		t.Fatalf("err = %v, want ErrDVMismatch", err)
	}
	in := juridica("800197268")
	five := 5
	in.DV = &five
	if _, err := svc.Create(context.Background(), in); !errors.Is(err, terceros.ErrDVMismatch) {
		t.Fatalf("dv field: err = %v", err)
	}
}

func TestCreate_DVRules(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	in := natural("1.234.567", "Ana", "Pérez")
	four := 4
	in.DV = &four
	if _, err := svc.Create(ctx, in); !isField(err, "dv") {
		t.Fatalf("dv on cédula: %v", err)
	}
	if _, err := svc.Create(ctx, natural("1234567-8", "Ana", "Pérez")); !isField(err, "dv") {
		t.Fatalf("embedded dv on cédula: %v", err)
	}
	c, err := svc.Create(ctx, natural("1.234.567", "Ana", "Pérez"))
	if err != nil || c.DV != nil || c.DocNumber != "1234567" {
		t.Fatalf("cédula: %+v %v", c, err)
	}
	p := natural("ab-12.3 4", "Bob", "Smith")
	p.DocType = terceros.DocPasaporte
	pc, err := svc.Create(ctx, p)
	if err != nil || pc.DocNumber != "AB1234" || pc.DV != nil {
		t.Fatalf("pasaporte: %+v %v", pc, err)
	}
	// Computed DV is stored when none is written.
	n, err := svc.Create(ctx, juridica("900000002"))
	if err != nil || n.DV == nil || *n.DV != 1 {
		t.Fatalf("computed dv: %+v %v", n, err)
	}
	if _, err := svc.Create(ctx, juridica("NIT")); !isField(err, "doc_number") {
		t.Fatalf("empty number: %v", err)
	}
}

func TestCreate_Validation(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	cases := map[string]func(*terceros.Input){
		"doc_type":             func(in *terceros.Input) { in.DocType = "99" },
		"person_type":          func(in *terceros.Input) { in.PersonType = "otra" },
		"business_name":        func(in *terceros.Input) { in.BusinessName = "  " },
		"municipio_dane":       func(in *terceros.Input) { in.MunicipioDane = "8001" },
		"email":                func(in *terceros.Input) { in.Email = "no-es-correo" },
		"invoice_email":        func(in *terceros.Input) { in.InvoiceEmail = "Ana <a@b.co>" },
		"tax_responsibilities": func(in *terceros.Input) { in.TaxResponsibilities = []string{"O-99"} },
		"address":              func(in *terceros.Input) { in.Address = strings.Repeat("x", 201) },
		"trade_name":           func(in *terceros.Input) { in.TradeName = strings.Repeat("x", 121) },
		"doc_number":           func(in *terceros.Input) { in.DocNumber = "1234567890123456" },
	}
	for field, mut := range cases {
		in := juridica("800197268")
		mut(&in)
		if _, err := svc.Create(ctx, in); !isField(err, field) {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	for field, in := range map[string]terceros.Input{
		"first_name": natural("1", "", "Pérez"),
		"last_name":  natural("2", "Ana", " "),
	} {
		if _, err := svc.Create(ctx, in); !isField(err, field) {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	long := natural("3", strings.Repeat("a", 121), "Pérez")
	if _, err := svc.Create(ctx, long); !isField(err, "first_name") {
		t.Errorf("long first name: %v", err)
	}
	ok := juridica("800197268")
	ok.TaxResponsibilities = []string{"O-13", "O-15", "O-13"}
	ok.Email = "Ventas@Muebles.co"
	got, err := svc.Create(ctx, ok)
	if err != nil || len(got.TaxResponsibilities) != 2 || got.DisplayName() != "Muebles de Prueba SAS" {
		t.Fatalf("valid: %+v %v", got, err)
	}
	// No role flag is required.
	bare := natural("4", "Luz", "Mora")
	if _, err := svc.Create(ctx, bare); err != nil {
		t.Fatalf("no roles: %v", err)
	}
}

func TestDisplayName(t *testing.T) {
	svc := newSvc(t)
	in := natural("55", "Ana", "Pérez")
	in.MiddleName, in.SecondLastName = "María", "Gómez"
	got, err := svc.Create(context.Background(), in)
	if err != nil || got.DisplayName() != "Ana María Pérez Gómez" {
		t.Fatalf("%q %v", got.DisplayName(), err)
	}
}

func TestSearch_ByNameAndNumber(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	if _, err := svc.Create(ctx, juridica("800197268")); err != nil {
		t.Fatal(err)
	}
	other := natural("1234567", "Ana", "Pérez")
	other.IsSupplier = true
	if _, err := svc.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	search := func(q string, f terceros.Filter) []terceros.Tercero {
		t.Helper()
		items, _, err := svc.Search(ctx, q, f, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	if got := search("Mueb", terceros.Filter{}); len(got) != 1 || got[0].BusinessName != "Muebles de Prueba SAS" {
		t.Fatalf("by name: %+v", got)
	}
	if got := search("80019", terceros.Filter{}); len(got) != 1 {
		t.Fatalf("by number: %+v", got)
	}
	if got := search("800.197", terceros.Filter{}); len(got) != 1 {
		t.Fatalf("by formatted number: %+v", got)
	}
	if got := search("ana p", terceros.Filter{}); len(got) != 1 {
		t.Fatalf("by person name: %+v", got)
	}
	if got := search("", terceros.Filter{}); len(got) != 2 {
		t.Fatalf("all: %d", len(got))
	}
	// LIKE wildcards are literals.
	for _, q := range []string{"%", "_", `\`, "M%s"} {
		if got := search(q, terceros.Filter{}); len(got) != 0 {
			t.Errorf("q=%q matched %d rows", q, len(got))
		}
	}
	yes := true
	if got := search("", terceros.Filter{Supplier: &yes}); len(got) != 1 || got[0].DocNumber != "1234567" {
		t.Fatalf("supplier filter: %+v", got)
	}
	if got := search("", terceros.Filter{Customer: &yes}); len(got) != 1 || got[0].DocNumber != "800197268" {
		t.Fatalf("customer filter: %+v", got)
	}
}

func TestSearch_InactiveLimitOffset(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	var ids []uuid.UUID
	for _, d := range []string{"11", "12", "13"} {
		c, err := svc.Create(ctx, natural(d, "Nombre"+d, "Apellido"))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	off := false
	if _, err := svc.Update(ctx, ids[0], terceros.UpdateInput{Active: &off}); err != nil {
		t.Fatal(err)
	}
	items, total, err := svc.Search(ctx, "", terceros.Filter{}, 50, 0)
	if err != nil || len(items) != 2 || total != 2 {
		t.Fatalf("active only: %d/%d %v", len(items), total, err)
	}
	items, total, _ = svc.Search(ctx, "", terceros.Filter{IncludeInactive: true}, 2, 1)
	if len(items) != 2 || total != 3 {
		t.Fatalf("paged: %d/%d", len(items), total)
	}
	for _, c := range []struct{ limit, offset int }{{50, -1}, {50, 1_000_001}} {
		if _, _, err := svc.Search(ctx, "", terceros.Filter{}, c.limit, c.offset); !isField(err, "offset") {
			t.Errorf("offset %d: %v", c.offset, err)
		}
	}
	if items, _, err = svc.Search(ctx, "", terceros.Filter{}, 0, 0); err != nil || len(items) != 2 {
		t.Fatalf("default limit: %v", err)
	}
	if _, _, err = svc.Search(ctx, "", terceros.Filter{}, 100000, 0); err != nil {
		t.Fatalf("limit is clamped: %v", err)
	}
}

func TestUpdate_AuditedAndRenormalizes(t *testing.T) {
	pool := testdb.New(t)
	svc := terceros.NewService(pool)
	ctx := context.Background()
	a, err := svc.Create(ctx, juridica("800197268"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Create(ctx, juridica("900000002"))
	if err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='tercero.create' AND before IS NULL`).Scan(&n)
	if n != 2 {
		t.Fatalf("create audit rows = %d", n)
	}
	trade := "Muebles"
	got, err := svc.Update(ctx, a.ID, terceros.UpdateInput{TradeName: &trade})
	if err != nil || got.TradeName != trade {
		t.Fatalf("update: %+v %v", got, err)
	}
	var before, after []byte
	if err := pool.QueryRow(ctx, `SELECT before, after FROM audit_log WHERE action='tercero.update' AND entity_id=$1`, a.ID.String()).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var bm, am map[string]any
	_ = json.Unmarshal(before, &bm)
	_ = json.Unmarshal(after, &am)
	if bm["trade_name"] != "" || am["trade_name"] != trade {
		t.Fatalf("before/after: %s / %s", before, after)
	}
	// No-op is not audited.
	if _, err := svc.Update(ctx, a.ID, terceros.UpdateInput{TradeName: &trade}); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='tercero.update'`).Scan(&n)
	if n != 1 {
		t.Fatalf("update audit rows = %d, want 1", n)
	}
	// Changing the number recomputes the DV.
	num := "900.000.009"
	got, err = svc.Update(ctx, b.ID, terceros.UpdateInput{DocNumber: &num})
	if err != nil || got.DocNumber != "900000009" || got.DV == nil || *got.DV != 0 {
		t.Fatalf("renumber: %+v %v", got, err)
	}
	// Duplicate target.
	dup := "800197268"
	if _, err := svc.Update(ctx, b.ID, terceros.UpdateInput{DocNumber: &dup}); !errors.Is(err, terceros.ErrDuplicate) {
		t.Fatalf("dup update: %v", err)
	}
	bad := "800197268-9"
	if _, err := svc.Update(ctx, b.ID, terceros.UpdateInput{DocNumber: &bad}); !errors.Is(err, terceros.ErrDVMismatch) {
		t.Fatalf("mismatch update: %v", err)
	}
	// Changing to a non-NIT type drops the DV.
	cc := terceros.DocCedulaCiudadania
	got, err = svc.Update(ctx, b.ID, terceros.UpdateInput{DocType: &cc})
	if err != nil || got.DV != nil || got.DocType != cc {
		t.Fatalf("retype: %+v %v", got, err)
	}
	if _, err := svc.Update(ctx, uuid.New(), terceros.UpdateInput{TradeName: &trade}); !errors.Is(err, terceros.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := svc.Get(ctx, uuid.New()); !errors.Is(err, terceros.ErrNotFound) {
		t.Fatalf("get unknown: %v", err)
	}
}

func TestCreate_ConcurrentDuplicates(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, juridica("800.197.268-4"))
		}()
	}
	close(start)
	wg.Wait()
	ok, dup := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, terceros.ErrDuplicate):
			dup++
		default:
			t.Errorf("unexpected: %v", err)
		}
	}
	if ok != 1 || dup != workers-1 {
		t.Fatalf("ok=%d dup=%d", ok, dup)
	}
}

func TestExportCSV(t *testing.T) {
	pool := testdb.New(t)
	svc := terceros.NewService(pool)
	ctx := context.Background()
	evil := natural("77", "=cmd|' /C calc'!A0", "Pérez")
	evil.Phone = "+573001234567"
	evil.IsCustomer = true
	if _, err := svc.Create(ctx, evil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, juridica("800197268")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	yes := true
	if err := svc.ExportCSV(ctx, &buf, "", terceros.Filter{Customer: &yes}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if !bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")) {
		t.Fatal("missing UTF-8 BOM")
	}
	rows, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows: %d %v", len(rows), err)
	}
	if rows[0][0] != "Tipo de documento" || rows[0][1] != "Número de documento" {
		t.Fatalf("header: %v", rows[0])
	}
	var found bool
	for _, r := range rows[1:] {
		for _, cell := range r {
			if cell != "" && strings.ContainsAny(cell[:1], "=+-@\t\r") {
				t.Errorf("unneutralized cell %q", cell)
			}
			if strings.HasPrefix(cell, "'=cmd") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("formula cell not neutralized: %v", rows)
	}
	var n int
	var after []byte
	if err := pool.QueryRow(ctx, `SELECT count(*), max(after::text)::bytea FROM audit_log WHERE action='tercero.export'`).Scan(&n, &after); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !strings.Contains(string(after), `"rows": 2`) || strings.Contains(string(after), "calc") || strings.Contains(string(after), "800197268") {
		t.Fatalf("export audit: %d %s", n, after)
	}
}

func passthrough(string) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler { return h }
}

func TestHTTP(t *testing.T) {
	svc := terceros.NewService(testdb.New(t))
	mux := http.NewServeMux()
	terceros.NewHandler(svc).Register(mux, passthrough)
	do := func(method, path, body string) (int, map[string]any, *httptest.ResponseRecorder) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m, rec
	}
	errCode := func(m map[string]any) any { e, _ := m["error"].(map[string]any); return e["code"] }
	const body = `{"doc_type":"31","doc_number":"800.197.268-4","person_type":"juridica","business_name":"Muebles de Prueba SAS","municipio_dane":"08001","is_customer":true}`

	code, m, _ := do("POST", "/api/v1/terceros", body)
	if code != 201 || m["doc_number"] != "800197268" || m["dv"] != float64(4) || m["display_name"] != "Muebles de Prueba SAS" {
		t.Fatalf("create: %d %v", code, m)
	}
	id := m["id"].(string)
	if code, m, _ = do("POST", "/api/v1/terceros", body); code != 409 || errCode(m) != "conflict" {
		t.Fatalf("duplicate: %d %v", code, m)
	}
	if code, m, _ = do("POST", "/api/v1/terceros", strings.Replace(body, "268-4", "268-5", 1)); code != 422 || errCode(m) != "dv_mismatch" {
		t.Fatalf("dv mismatch: %d %v", code, m)
	}
	if code, m, _ = do("POST", "/api/v1/terceros", `{"doc_type":"13","doc_number":"5","dv":3,"person_type":"natural","first_name":"A","last_name":"B","municipio_dane":"08001"}`); code != 400 || errCode(m) != "dv" {
		t.Fatalf("dv on cédula: %d %v", code, m)
	}
	if code, m, _ = do("POST", "/api/v1/terceros", `{"doc_type":"13","doc_number":"5","person_type":"natural","first_name":"A","municipio_dane":"08001"}`); code != 400 || errCode(m) != "last_name" {
		t.Fatalf("field code: %d %v", code, m)
	}
	if code, _, _ = do("POST", "/api/v1/terceros", `{"bogus":1}`); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
	if code, _, _ = do("POST", "/api/v1/terceros", body+` {}`); code != 400 {
		t.Fatalf("trailing json: %d", code)
	}
	if code, _, _ = do("PATCH", "/api/v1/terceros/"+id, `{}`); code != 400 {
		t.Fatalf("empty patch: %d", code)
	}
	if code, m, _ = do("PATCH", "/api/v1/terceros/"+id, `{"trade_name":"Muebles","active":true}`); code != 200 || m["trade_name"] != "Muebles" {
		t.Fatalf("patch: %d %v", code, m)
	}
	if code, _, _ = do("GET", "/api/v1/terceros/"+id, ""); code != 200 {
		t.Fatalf("get: %d", code)
	}
	if code, _, _ = do("GET", "/api/v1/terceros/"+uuid.NewString(), ""); code != 404 {
		t.Fatalf("get unknown: %d", code)
	}
	if code, m, _ = do("GET", "/api/v1/terceros?q=Mueb&is_customer=true", ""); code != 200 || len(m["items"].([]any)) != 1 || m["total"] != float64(1) {
		t.Fatalf("search: %d %v", code, m)
	}
	for _, q := range []string{"limit=0", "limit=x", "offset=-1", "offset=1000001", "is_customer=maybe", "include_inactive=maybe"} {
		if code, _, _ = do("GET", "/api/v1/terceros?"+q, ""); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
	if code, _, _ = do("GET", "/api/v1/terceros?limit=100000", ""); code != 200 {
		t.Fatalf("limit clamp: %d", code)
	}
	code, _, rec := do("GET", "/api/v1/terceros/export.csv?is_customer=true", "")
	if code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") || !strings.HasPrefix(rec.Body.String(), "\xef\xbb\xbf") {
		t.Fatalf("export: %d %v", code, rec.Header())
	}
	if code, _, _ = do("DELETE", "/api/v1/terceros/"+id, ""); code != 405 {
		t.Fatalf("delete must not exist: %d", code)
	}
}
