package terceros

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/core/terceros/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
)

var (
	ErrNotFound = errors.New("terceros: not found")
	// ErrDuplicate is returned when (doc_type, doc_number) already exists.
	ErrDuplicate = errors.New("terceros: document already registered")
	// ErrDVMismatch is returned when a written check digit differs from the
	// computed one.
	ErrDVMismatch = errors.New("terceros: check digit mismatch")
)

// ValidationError names the offending field; Message is safe to show (Spanish).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "terceros: invalid " + e.Field + ": " + e.Message }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

const (
	maxName    = 120
	maxAddress = 200
	maxPhone   = 30
	maxEmail   = 254

	defaultLimit = 50
	maxLimit     = 200
	// MaxOffset bounds paging offsets (keeps the value far from int32 overflow).
	MaxOffset = 1_000_000

	exportBatch = 500
)

var (
	daneRe = regexp.MustCompile(`^[0-9]{5}$`)
	// taxResponsibilities is the accepted set of RUT responsibility codes.
	taxResponsibilities = map[string]bool{"O-13": true, "O-15": true, "O-23": true, "O-47": true, "R-99-PN": true}
)

// Tercero is a stored third party.
type Tercero struct {
	ID                  uuid.UUID `json:"id"`
	DocType             DocType   `json:"doc_type"`
	DocNumber           string    `json:"doc_number"`
	DV                  *int      `json:"dv"`
	PersonType          string    `json:"person_type"`
	FirstName           string    `json:"first_name"`
	MiddleName          string    `json:"middle_name"`
	LastName            string    `json:"last_name"`
	SecondLastName      string    `json:"second_last_name"`
	BusinessName        string    `json:"business_name"`
	TradeName           string    `json:"trade_name"`
	DisplayNameValue    string    `json:"display_name"`
	TaxResponsibilities []string  `json:"tax_responsibilities"`
	TaxRegime           string    `json:"tax_regime"`
	MunicipioDane       string    `json:"municipio_dane"`
	Address             string    `json:"address"`
	Email               string    `json:"email"`
	InvoiceEmail        string    `json:"invoice_email"`
	Phone               string    `json:"phone"`
	Mobile              string    `json:"mobile"`
	IsCustomer          bool      `json:"is_customer"`
	IsSupplier          bool      `json:"is_supplier"`
	IsEmployee          bool      `json:"is_employee"`
	Active              bool      `json:"active"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// DisplayName is the business name for a juridica, else the full name.
func (t Tercero) DisplayName() string {
	if t.PersonType == "juridica" {
		return t.BusinessName
	}
	return joinName(t.FirstName, t.MiddleName, t.LastName, t.SecondLastName)
}

func joinName(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

// Input holds the fields of a new tercero.
type Input struct {
	DocType             DocType
	DocNumber           string
	DV                  *int // optional; must match the computed one (NIT only)
	PersonType          string
	FirstName           string
	MiddleName          string
	LastName            string
	SecondLastName      string
	BusinessName        string
	TradeName           string
	TaxResponsibilities []string
	TaxRegime           string
	MunicipioDane       string
	Address             string
	Email               string
	InvoiceEmail        string
	Phone               string
	Mobile              string
	IsCustomer          bool
	IsSupplier          bool
	IsEmployee          bool
}

// UpdateInput holds the fields to change; nil fields stay as they are. A nil
// TaxResponsibilities keeps the list; an empty one clears it.
type UpdateInput struct {
	DocType             *DocType
	DocNumber           *string
	DV                  *int
	PersonType          *string
	FirstName           *string
	MiddleName          *string
	LastName            *string
	SecondLastName      *string
	BusinessName        *string
	TradeName           *string
	TaxResponsibilities []string
	TaxRegime           *string
	MunicipioDane       *string
	Address             *string
	Email               *string
	InvoiceEmail        *string
	Phone               *string
	Mobile              *string
	IsCustomer          *bool
	IsSupplier          *bool
	IsEmployee          *bool
	Active              *bool
}

// Filter narrows searches and exports. Nil role flags do not filter.
type Filter struct {
	Customer, Supplier, Employee *bool
	IncludeInactive              bool
}

// Service reads and writes terceros.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func toTercero(r dbq.Tercero) Tercero {
	t := Tercero{
		ID: r.ID, DocType: DocType(r.DocType), DocNumber: r.DocNumber, PersonType: r.PersonType,
		FirstName: r.FirstName, MiddleName: r.MiddleName, LastName: r.LastName, SecondLastName: r.SecondLastName,
		BusinessName: r.BusinessName, TradeName: r.TradeName, TaxResponsibilities: r.TaxResponsibilities,
		TaxRegime: r.TaxRegime, MunicipioDane: r.MunicipioDane, Address: r.Address, Email: r.Email,
		InvoiceEmail: r.InvoiceEmail, Phone: r.Phone, Mobile: r.Mobile, IsCustomer: r.IsCustomer,
		IsSupplier: r.IsSupplier, IsEmployee: r.IsEmployee, Active: r.Active,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if t.TaxResponsibilities == nil {
		t.TaxResponsibilities = []string{}
	}
	if r.Dv.Valid {
		d := int(r.Dv.Int16)
		t.DV = &d
	}
	t.DisplayNameValue = t.DisplayName()
	return t
}

func one(r dbq.Tercero, err error) (Tercero, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Tercero{}, ErrNotFound
	}
	if err != nil {
		return Tercero{}, fmt.Errorf("terceros: %w", err)
	}
	return toTercero(r), nil
}

// Get returns one tercero, active or not.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Tercero, error) {
	return one(dbq.New(s.pool).GetTercero(ctx, id))
}

// text trims v and enforces a maximum length in characters.
func text(field, label, v string, max int, required bool) (string, error) {
	v = strings.TrimSpace(v)
	if required && v == "" {
		return "", bad(field, label+" es obligatorio")
	}
	if utf8.RuneCountInString(v) > max {
		return "", bad(field, fmt.Sprintf("%s admite máximo %d caracteres", label, max))
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return "", bad(field, label+" contiene caracteres no válidos")
		}
	}
	return v, nil
}

func email(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	msg := "El correo electrónico no es válido"
	if len(v) > maxEmail {
		return "", bad(field, msg)
	}
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || strings.ContainsAny(v, " ,;<>") {
		return "", bad(field, msg)
	}
	return v, nil
}

// document normalizes the document number for the type and resolves the DV.
// supplied is a check digit given by the caller (field), embedded one is read
// from the number text.
func document(t DocType, raw string, supplied *int) (number string, dv *int, err error) {
	if !t.Valid() {
		return "", nil, bad("doc_type", "El tipo de documento no es válido")
	}
	number, embedded, err := ParseNumber(t, raw)
	if errors.Is(err, ErrNumberChars) {
		return "", nil, bad("doc_number", "El número de documento solo admite dígitos")
	}
	if err != nil {
		return "", nil, bad("doc_number", "El número de documento no es válido")
	}
	if !t.Alphanumeric() && len(number) > maxDigits {
		return "", nil, bad("doc_number", "El número de documento admite máximo 15 dígitos")
	}
	given := embedded
	if supplied != nil {
		if *supplied < 0 || *supplied > 9 {
			return "", nil, bad("dv", "El dígito de verificación debe ser un dígito de 0 a 9")
		}
		if given != nil && *given != *supplied {
			return "", nil, ErrDVMismatch
		}
		given = supplied
	}
	if !t.HasDV() {
		if given != nil {
			return "", nil, bad("dv", "Solo el NIT lleva dígito de verificación")
		}
		return number, nil, nil
	}
	c, err := ComputeDV(number)
	if err != nil {
		return "", nil, bad("doc_number", "El número de documento no es válido")
	}
	if given != nil && *given != c {
		return "", nil, ErrDVMismatch
	}
	return number, &c, nil
}

// build validates in and returns the tercero to store (ID and timestamps unset).
func build(in Input) (Tercero, error) {
	var t Tercero
	var err error
	if t.DocNumber, t.DV, err = document(in.DocType, in.DocNumber, in.DV); err != nil {
		return Tercero{}, err
	}
	t.DocType = in.DocType
	switch in.PersonType {
	case "natural":
		if t.FirstName, err = text("first_name", "El primer nombre", in.FirstName, maxName, true); err != nil {
			return Tercero{}, err
		}
		if t.MiddleName, err = text("middle_name", "El segundo nombre", in.MiddleName, maxName, false); err != nil {
			return Tercero{}, err
		}
		if t.LastName, err = text("last_name", "El primer apellido", in.LastName, maxName, true); err != nil {
			return Tercero{}, err
		}
		if t.SecondLastName, err = text("second_last_name", "El segundo apellido", in.SecondLastName, maxName, false); err != nil {
			return Tercero{}, err
		}
	case "juridica":
		// Name fields do not apply to a company and are not stored.
		if t.BusinessName, err = text("business_name", "La razón social", in.BusinessName, maxName, true); err != nil {
			return Tercero{}, err
		}
	default:
		return Tercero{}, bad("person_type", "El tipo de persona debe ser natural o jurídica")
	}
	t.PersonType = in.PersonType
	if t.TradeName, err = text("trade_name", "El nombre comercial", in.TradeName, maxName, false); err != nil {
		return Tercero{}, err
	}
	if t.TaxRegime, err = text("tax_regime", "El régimen tributario", in.TaxRegime, maxName, false); err != nil {
		return Tercero{}, err
	}
	t.TaxResponsibilities = []string{}
	seen := map[string]bool{}
	for _, r := range in.TaxResponsibilities {
		r = strings.TrimSpace(r)
		if !taxResponsibilities[r] {
			return Tercero{}, bad("tax_responsibilities", "Responsabilidad tributaria no válida: "+r)
		}
		if !seen[r] {
			seen[r] = true
			t.TaxResponsibilities = append(t.TaxResponsibilities, r)
		}
	}
	if !daneRe.MatchString(in.MunicipioDane) {
		return Tercero{}, bad("municipio_dane", "El municipio DANE debe tener exactamente 5 dígitos")
	}
	t.MunicipioDane = in.MunicipioDane
	if t.Address, err = text("address", "La dirección", in.Address, maxAddress, false); err != nil {
		return Tercero{}, err
	}
	if t.Email, err = email("email", in.Email); err != nil {
		return Tercero{}, err
	}
	if t.InvoiceEmail, err = email("invoice_email", in.InvoiceEmail); err != nil {
		return Tercero{}, err
	}
	if t.Phone, err = text("phone", "El teléfono", in.Phone, maxPhone, false); err != nil {
		return Tercero{}, err
	}
	if t.Mobile, err = text("mobile", "El celular", in.Mobile, maxPhone, false); err != nil {
		return Tercero{}, err
	}
	t.IsCustomer, t.IsSupplier, t.IsEmployee = in.IsCustomer, in.IsSupplier, in.IsEmployee
	t.Active = true
	t.DisplayNameValue = t.DisplayName()
	return t, nil
}

func dvParam(dv *int) pgtype.Int2 {
	if dv == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*dv), Valid: true}
}

func mapWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "terceros_doc_key" {
		return ErrDuplicate
	}
	return fmt.Errorf("terceros: %s: %w", op, err)
}

// Create validates and stores a tercero. A duplicate (doc_type, doc_number)
// is detected by the unique constraint, so concurrent creates are safe.
func (s *Service) Create(ctx context.Context, in Input) (Tercero, error) {
	t, err := build(in)
	if err != nil {
		return Tercero{}, err
	}
	var out Tercero
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).InsertTercero(ctx, dbq.InsertTerceroParams{
			DocType: string(t.DocType), DocNumber: t.DocNumber, Dv: dvParam(t.DV), PersonType: t.PersonType,
			FirstName: t.FirstName, MiddleName: t.MiddleName, LastName: t.LastName, SecondLastName: t.SecondLastName,
			BusinessName: t.BusinessName, TradeName: t.TradeName, TaxResponsibilities: t.TaxResponsibilities,
			TaxRegime: t.TaxRegime, MunicipioDane: t.MunicipioDane, Address: t.Address, Email: t.Email,
			InvoiceEmail: t.InvoiceEmail, Phone: t.Phone, Mobile: t.Mobile,
			IsCustomer: t.IsCustomer, IsSupplier: t.IsSupplier, IsEmployee: t.IsEmployee,
		})
		if err != nil {
			return mapWriteErr("insert", err)
		}
		out = toTercero(row)
		return audit.Record(ctx, tx, audit.Entry{
			Action: "tercero.create", Entity: "tercero", EntityID: out.ID.String(), After: out,
		})
	})
	if err != nil {
		return Tercero{}, err
	}
	return out, nil
}

func toInput(t Tercero) Input {
	return Input{
		DocType: t.DocType, DocNumber: t.DocNumber, PersonType: t.PersonType, FirstName: t.FirstName,
		MiddleName: t.MiddleName, LastName: t.LastName, SecondLastName: t.SecondLastName,
		BusinessName: t.BusinessName, TradeName: t.TradeName, TaxResponsibilities: t.TaxResponsibilities,
		TaxRegime: t.TaxRegime, MunicipioDane: t.MunicipioDane, Address: t.Address, Email: t.Email,
		InvoiceEmail: t.InvoiceEmail, Phone: t.Phone, Mobile: t.Mobile, IsCustomer: t.IsCustomer,
		IsSupplier: t.IsSupplier, IsEmployee: t.IsEmployee,
	}
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// Update applies the non-nil fields of u, re-normalizing the document and
// recomputing the DV. A change that alters nothing is not written nor audited.
func (s *Service) Update(ctx context.Context, id uuid.UUID, u UpdateInput) (Tercero, error) {
	var out Tercero
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := one(q.GetTerceroForUpdate(ctx, id))
		if err != nil {
			return err
		}
		in := toInput(cur)
		set(&in.DocType, u.DocType)
		set(&in.DocNumber, u.DocNumber)
		in.DV = u.DV
		set(&in.PersonType, u.PersonType)
		set(&in.FirstName, u.FirstName)
		set(&in.MiddleName, u.MiddleName)
		set(&in.LastName, u.LastName)
		set(&in.SecondLastName, u.SecondLastName)
		set(&in.BusinessName, u.BusinessName)
		set(&in.TradeName, u.TradeName)
		if u.TaxResponsibilities != nil {
			in.TaxResponsibilities = u.TaxResponsibilities
		}
		set(&in.TaxRegime, u.TaxRegime)
		set(&in.MunicipioDane, u.MunicipioDane)
		set(&in.Address, u.Address)
		set(&in.Email, u.Email)
		set(&in.InvoiceEmail, u.InvoiceEmail)
		set(&in.Phone, u.Phone)
		set(&in.Mobile, u.Mobile)
		set(&in.IsCustomer, u.IsCustomer)
		set(&in.IsSupplier, u.IsSupplier)
		set(&in.IsEmployee, u.IsEmployee)
		next, err := build(in)
		if err != nil {
			return err
		}
		next.ID, next.CreatedAt, next.UpdatedAt = cur.ID, cur.CreatedAt, cur.UpdatedAt
		next.Active = cur.Active
		set(&next.Active, u.Active)
		if reflectEqual(cur, next) {
			out = cur
			return nil
		}
		row, err := q.UpdateTercero(ctx, dbq.UpdateTerceroParams{
			ID: id, DocType: string(next.DocType), DocNumber: next.DocNumber, Dv: dvParam(next.DV), PersonType: next.PersonType,
			FirstName: next.FirstName, MiddleName: next.MiddleName, LastName: next.LastName, SecondLastName: next.SecondLastName,
			BusinessName: next.BusinessName, TradeName: next.TradeName, TaxResponsibilities: next.TaxResponsibilities,
			TaxRegime: next.TaxRegime, MunicipioDane: next.MunicipioDane, Address: next.Address, Email: next.Email,
			InvoiceEmail: next.InvoiceEmail, Phone: next.Phone, Mobile: next.Mobile,
			IsCustomer: next.IsCustomer, IsSupplier: next.IsSupplier, IsEmployee: next.IsEmployee, Active: next.Active,
		})
		if err != nil {
			return mapWriteErr("update", err)
		}
		out = toTercero(row)
		return audit.Record(ctx, tx, audit.Entry{
			Action: "tercero.update", Entity: "tercero", EntityID: id.String(), Before: cur, After: out,
		})
	})
	if err != nil {
		return Tercero{}, err
	}
	return out, nil
}

// likePattern escapes LIKE wildcards in q and wraps it for a contains match.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// docPrefix is q as a document-number prefix; wildcards cannot appear in it.
func docPrefix(q string) string {
	return NormalizeAlphanumeric(q)
}

type query struct {
	includeInactive bool
	customer        pgtype.Bool
	supplier        pgtype.Bool
	employee        pgtype.Bool
	namePattern     string
	docPrefix       string
}

func newQuery(q string, f Filter) query {
	q = strings.TrimSpace(q)
	out := query{includeInactive: f.IncludeInactive}
	if q != "" {
		out.namePattern = likePattern(q)
		out.docPrefix = escapeDocPrefix(docPrefix(q))
	}
	b := func(v *bool) pgtype.Bool {
		if v == nil {
			return pgtype.Bool{}
		}
		return pgtype.Bool{Bool: *v, Valid: true}
	}
	out.customer, out.supplier, out.employee = b(f.Customer), b(f.Supplier), b(f.Employee)
	return out
}

// escapeDocPrefix makes a prefix safe to place before '%' in LIKE.
func escapeDocPrefix(p string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(p)
}

// Search lists terceros whose display name or trade name contains q, or whose
// document number starts with q, newest filters applied. limit defaults to 50
// and is capped at 200; offset must be within 0..MaxOffset. It also returns the
// total number of matches.
func (s *Service) Search(ctx context.Context, q string, f Filter, limit, offset int) ([]Tercero, int, error) {
	if offset < 0 || offset > MaxOffset {
		return nil, 0, bad("offset", "El desplazamiento está fuera de rango")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	nq := newQuery(q, f)
	qs := dbq.New(s.pool)
	rows, err := qs.SearchTerceros(ctx, dbq.SearchTercerosParams{
		IncludeInactive: nq.includeInactive, IsCustomer: nq.customer, IsSupplier: nq.supplier, IsEmployee: nq.employee,
		NamePattern: nq.namePattern, DocPrefix: nq.docPrefix, Lim: int32(limit), Off: int32(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("terceros: search: %w", err)
	}
	total, err := qs.CountTerceros(ctx, dbq.CountTercerosParams{
		IncludeInactive: nq.includeInactive, IsCustomer: nq.customer, IsSupplier: nq.supplier, IsEmployee: nq.employee,
		NamePattern: nq.namePattern, DocPrefix: nq.docPrefix,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("terceros: count: %w", err)
	}
	out := make([]Tercero, len(rows))
	for i, r := range rows {
		out[i] = toTercero(r)
	}
	return out, int(total), nil
}

var csvHeader = []string{
	"Tipo de documento", "Número de documento", "DV", "Tipo de persona", "Nombre o razón social",
	"Nombre comercial", "Responsabilidades tributarias", "Régimen tributario", "Municipio DANE",
	"Dirección", "Correo electrónico", "Correo de facturación", "Teléfono", "Celular",
	"Cliente", "Proveedor", "Empleado", "Activo",
}

// safeCell neutralizes spreadsheet formula injection.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func yesNo(b bool) string {
	if b {
		return "Sí"
	}
	return "No"
}

func csvRow(t Tercero) []string {
	dv := ""
	if t.DV != nil {
		dv = fmt.Sprint(*t.DV)
	}
	person := "Natural"
	if t.PersonType == "juridica" {
		person = "Jurídica"
	}
	row := []string{
		string(t.DocType), t.DocNumber, dv, person, t.DisplayName(), t.TradeName,
		strings.Join(t.TaxResponsibilities, " "), t.TaxRegime, t.MunicipioDane, t.Address, t.Email,
		t.InvoiceEmail, t.Phone, t.Mobile, yesNo(t.IsCustomer), yesNo(t.IsSupplier), yesNo(t.IsEmployee), yesNo(t.Active),
	}
	for i := range row {
		row[i] = safeCell(row[i])
	}
	return row
}

// ExportCSV streams the terceros matching q and f as UTF-8 CSV with a BOM
// (for Excel). The export is audited (filter and row count, no row data)
// before any row is written, so a failed audit releases no data.
func (s *Service) ExportCSV(ctx context.Context, w io.Writer, q string, f Filter) error {
	nq := newQuery(q, f)
	qs := dbq.New(s.pool)
	total, err := qs.CountTerceros(ctx, dbq.CountTercerosParams{
		IncludeInactive: nq.includeInactive, IsCustomer: nq.customer, IsSupplier: nq.supplier, IsEmployee: nq.employee,
		NamePattern: nq.namePattern, DocPrefix: nq.docPrefix,
	})
	if err != nil {
		return fmt.Errorf("terceros: export count: %w", err)
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{
			Action: "tercero.export", Entity: "tercero", EntityID: "export",
			After: map[string]any{
				"q": strings.TrimSpace(q), "is_customer": f.Customer, "is_supplier": f.Supplier,
				"is_employee": f.Employee, "include_inactive": f.IncludeInactive, "rows": total,
			},
		})
	})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(csvHeader); err != nil {
		return err
	}
	afterName, afterID := "", uuid.Nil
	for {
		rows, err := qs.ExportTerceros(ctx, dbq.ExportTercerosParams{
			IncludeInactive: nq.includeInactive, IsCustomer: nq.customer, IsSupplier: nq.supplier, IsEmployee: nq.employee,
			NamePattern: nq.namePattern, DocPrefix: nq.docPrefix, AfterName: afterName, AfterID: afterID, Lim: exportBatch,
		})
		if err != nil {
			return fmt.Errorf("terceros: export: %w", err)
		}
		for _, r := range rows {
			if err := cw.Write(csvRow(toTercero(r))); err != nil {
				return err
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		if len(rows) < exportBatch {
			return nil
		}
		last := rows[len(rows)-1]
		afterName, afterID = last.DisplayName.String, last.ID
	}
}

func reflectEqual(a, b Tercero) bool { return reflect.DeepEqual(a, b) }
