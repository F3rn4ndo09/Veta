package helpdesk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/platform/notify"
)

// Ticket is a help desk ticket as its viewers see it.
type Ticket struct {
	ID              uuid.UUID  `json:"id"`
	Code            string     `json:"code"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Asset           string     `json:"asset"`
	Priority        string     `json:"priority"`
	Status          string     `json:"status"`
	Requester       Person     `json:"requester"`
	Assignee        *Person    `json:"assignee"`
	Category        Ref        `json:"category"`
	Sede            *Ref       `json:"sede"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	FirstResponseAt *time.Time `json:"first_response_at"`
	ResolvedAt      *time.Time `json:"resolved_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	CanceledAt      *time.Time `json:"canceled_at"`
	ResponseDueAt   time.Time  `json:"response_due_at"`
	ResolutionDueAt time.Time  `json:"resolution_due_at"`
	Paused          bool       `json:"paused"`
	Solution        string     `json:"solution"`
	CancelReason    string     `json:"cancel_reason"`
	ReopenCount     int        `json:"reopen_count"`
	Overdue         bool       `json:"overdue"`
}

// TicketRow is a ticket in a list (the same fields; descriptions included
// for simplicity, lists are paginated).
type TicketRow = Ticket

// Entry is one item of a ticket's timeline: a comment or an event.
type Entry struct {
	Type        string    `json:"type"` // "comment" or "event"
	At          time.Time `json:"at"`
	Author      *Person   `json:"author"`
	Body        string    `json:"body,omitempty"`
	Internal    bool      `json:"internal,omitempty"`
	Kind        string    `json:"kind,omitempty"`
	From        string    `json:"from,omitempty"`
	To          string    `json:"to,omitempty"`
	Note        string    `json:"note,omitempty"`
	Attachments []string  `json:"attachments,omitempty"`
}

// Actions says what the viewer may do with the ticket now.
type Actions struct {
	Comment  bool     `json:"comment"`
	Internal bool     `json:"internal"`
	Assign   bool     `json:"assign"`
	Edit     bool     `json:"edit"`
	Statuses []string `json:"statuses"`
}

// Detail is a ticket with its timeline and the viewer's actions.
type Detail struct {
	Ticket
	Attachments []string `json:"attachments"`
	Timeline    []Entry  `json:"timeline"`
	Can         Actions  `json:"can"`
}

// CreateInput is a new ticket.
type CreateInput struct {
	CategoryID  uuid.UUID  `json:"category_id"`
	Priority    string     `json:"priority"`
	SedeID      *uuid.UUID `json:"sede_id"`
	Asset       string     `json:"asset"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Attachments []string   `json:"attachments"`
}

// Filter narrows a ticket list. Scope "mine" lists the viewer's own
// tickets; "all" lists everything the viewer may see.
type Filter struct {
	Scope      string
	Status     string // a status, "activos" (not final) or ""
	Priority   string
	CategoryID *uuid.UUID
	SedeID     *uuid.UUID
	Assignee   string // "", "me", "none" or a user id
	Overdue    bool
	Q          string
	Limit      int
	Offset     int
}

// Summary counts the attender's queue.
type Summary struct {
	Open       int `json:"open"`
	Unassigned int `json:"unassigned"`
	Overdue    int `json:"overdue"`
	Mine       int `json:"mine"`
}

const overdueSQL = `(t.status IN ('abierto','en_proceso') AND (t.resolution_due_at < $1 OR (t.first_response_at IS NULL AND t.response_due_at < $1)))`

const ticketSelect = `
	SELECT t.id, t.code, t.title, t.description, t.asset, t.priority, t.status,
	       rq.id, rq.full_name, asg.id, asg.full_name, c.id, c.name, sd.id, sd.name,
	       t.created_at, t.updated_at, t.first_response_at, t.resolved_at, t.closed_at, t.canceled_at,
	       t.response_due_at, t.resolution_due_at, t.paused_since IS NOT NULL, t.solution, t.cancel_reason,
	       t.reopen_count, ` + overdueSQL + `
	FROM helpdesk_tickets t
	JOIN users rq ON rq.id = t.requester_id
	LEFT JOIN users asg ON asg.id = t.assignee_id
	JOIN helpdesk_categories c ON c.id = t.category_id
	LEFT JOIN sedes sd ON sd.id = t.sede_id`

func scanTicket(r pgx.Row) (Ticket, error) {
	var t Ticket
	var asgID, sedeID *uuid.UUID
	var asgName, sedeName *string
	err := r.Scan(&t.ID, &t.Code, &t.Title, &t.Description, &t.Asset, &t.Priority, &t.Status,
		&t.Requester.ID, &t.Requester.Name, &asgID, &asgName, &t.Category.ID, &t.Category.Name, &sedeID, &sedeName,
		&t.CreatedAt, &t.UpdatedAt, &t.FirstResponseAt, &t.ResolvedAt, &t.ClosedAt, &t.CanceledAt,
		&t.ResponseDueAt, &t.ResolutionDueAt, &t.Paused, &t.Solution, &t.CancelReason, &t.ReopenCount, &t.Overdue)
	if asgID != nil {
		t.Assignee = &Person{ID: *asgID, Name: *asgName}
	}
	if sedeID != nil {
		t.Sede = &Ref{ID: *sedeID, Name: *sedeName}
	}
	return t, err
}

func link(code string) string { return "/mesa-de-ayuda/" + code }

func validAttachments(shas []string) error {
	if len(shas) > MaxAttachments {
		return bad("attachments", fmt.Sprintf("Máximo %d imágenes", MaxAttachments))
	}
	for _, s := range shas {
		if !files.ValidSHA(s) {
			return bad("attachments", "Adjunto inválido")
		}
	}
	return nil
}

func attach(ctx context.Context, tx pgx.Tx, ticket uuid.UUID, comment *uuid.UUID, user uuid.UUID, shas []string) error {
	for _, sha := range slices.Compact(slices.Sorted(slices.Values(shas))) {
		_, err := tx.Exec(ctx, `INSERT INTO helpdesk_attachments (ticket_id, comment_id, file_sha256, uploaded_by) VALUES ($1, $2, $3, $4)`,
			ticket, comment, sha, user)
		if isFK(err) {
			return bad("attachments", "Un adjunto no existe; súbalo de nuevo")
		} else if err != nil {
			return fmt.Errorf("helpdesk: attach: %w", err)
		}
	}
	return nil
}

func event(ctx context.Context, tx pgx.Tx, ticket uuid.UUID, actor *uuid.UUID, at time.Time, kind, from, to, note string) error {
	_, err := tx.Exec(ctx, `INSERT INTO helpdesk_events (ticket_id, actor_id, kind, from_value, to_value, note, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, ticket, actor, kind, from, to, note, at)
	if err != nil {
		return fmt.Errorf("helpdesk: event: %w", err)
	}
	return nil
}

// Create opens a ticket for the viewer.
func (s *Service) Create(ctx context.Context, v Viewer, in CreateInput) (Ticket, error) {
	in.Title, in.Description, in.Asset = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), strings.TrimSpace(in.Asset)
	switch {
	case in.CategoryID == uuid.Nil:
		return Ticket{}, bad("category_id", "Elija una categoría")
	case !validPriority(in.Priority):
		return Ticket{}, bad("priority", "Prioridad inválida")
	case in.Title == "" || len([]rune(in.Title)) > 150:
		return Ticket{}, bad("title", "El título es obligatorio (máximo 150 caracteres)")
	case in.Description == "" || len([]rune(in.Description)) > 5000:
		return Ticket{}, bad("description", "La descripción es obligatoria (máximo 5000 caracteres)")
	case len([]rune(in.Asset)) > 150:
		return Ticket{}, bad("asset", "Máximo 150 caracteres")
	}
	if err := validAttachments(in.Attachments); err != nil {
		return Ticket{}, err
	}
	now := s.now()
	sched, err := s.settings.Schedule(ctx)
	if err != nil {
		return Ticket{}, err
	}
	var code string
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(ctx, `SELECT active FROM helpdesk_categories WHERE id = $1`, in.CategoryID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return bad("category_id", "Categoría inválida")
		} else if err != nil {
			return fmt.Errorf("helpdesk: category: %w", err)
		}
		respDue, resDue, err := s.dues(ctx, tx, in.Priority, now, sched)
		if err != nil {
			return err
		}
		year := now.In(sched.Location()).Year()
		var seq int
		if err := tx.QueryRow(ctx, `INSERT INTO helpdesk_counters (year, last) VALUES ($1, 1)
			ON CONFLICT (year) DO UPDATE SET last = helpdesk_counters.last + 1 RETURNING last`, year).Scan(&seq); err != nil {
			return fmt.Errorf("helpdesk: counter: %w", err)
		}
		code = fmt.Sprintf("TIC-%d-%04d", year, seq)
		var id uuid.UUID
		err = tx.QueryRow(ctx, `INSERT INTO helpdesk_tickets
			(code, requester_id, created_by, category_id, sede_id, asset, title, description, priority,
			 response_due_at, resolution_due_at, created_at, updated_at)
			VALUES ($1, $2, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11) RETURNING id`,
			code, v.ID, in.CategoryID, in.SedeID, in.Asset, in.Title, in.Description, in.Priority, respDue, resDue, now).Scan(&id)
		if isFK(err) {
			return bad("sede_id", "Sede inválida")
		} else if err != nil {
			return fmt.Errorf("helpdesk: insert: %w", err)
		}
		if err := attach(ctx, tx, id, nil, v.ID, in.Attachments); err != nil {
			return err
		}
		if err := event(ctx, tx, id, &v.ID, now, "created", "", StatusOpen, ""); err != nil {
			return err
		}
		to, err := attenderIDs(ctx, tx)
		if err != nil {
			return err
		}
		if err := notify.Send(ctx, tx, v.ID, to, notify.Notice{Kind: "helpdesk.created", Title: "Nuevo ticket " + code, Body: in.Title, Link: link(code)}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.created", Entity: "helpdesk_ticket", EntityID: code,
			After: map[string]any{"title": in.Title, "priority": in.Priority, "category_id": in.CategoryID, "sede_id": in.SedeID, "attachments": in.Attachments}})
	})
	if err != nil {
		return Ticket{}, err
	}
	return s.ticket(ctx, s.pool, code)
}

func (s *Service) ticket(ctx context.Context, q db.Conn, code string) (Ticket, error) {
	t, err := scanTicket(q.QueryRow(ctx, ticketSelect+` WHERE t.code = $2`, s.now(), code))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, fmt.Errorf("helpdesk: get %s: %w", code, err)
	}
	return t, nil
}

// visible loads a ticket the viewer may see.
func (s *Service) visible(ctx context.Context, q db.Conn, v Viewer, code string) (Ticket, error) {
	t, err := s.ticket(ctx, q, code)
	if err != nil {
		return t, err
	}
	if !v.Attender && t.Requester.ID != v.ID {
		return Ticket{}, ErrNotFound
	}
	return t, nil
}

// List returns one page of the tickets the viewer may see and the total.
func (s *Service) List(ctx context.Context, v Viewer, f Filter) ([]TicketRow, int, error) {
	args := []any{s.now()}
	arg := func(x any) string { args = append(args, x); return "$" + strconv.Itoa(len(args)) }
	where := []string{"$1::timestamptz IS NOT NULL"}
	if f.Scope != "all" || !v.Attender {
		where = append(where, "t.requester_id = "+arg(v.ID))
	}
	switch f.Status {
	case "":
	case "activos":
		where = append(where, "t.status IN ('abierto','en_proceso','en_espera')")
	default:
		where = append(where, "t.status = "+arg(f.Status))
	}
	if f.Priority != "" {
		where = append(where, "t.priority = "+arg(f.Priority))
	}
	if f.CategoryID != nil {
		where = append(where, "t.category_id = "+arg(*f.CategoryID))
	}
	if f.SedeID != nil {
		where = append(where, "t.sede_id = "+arg(*f.SedeID))
	}
	switch f.Assignee {
	case "":
	case "me":
		where = append(where, "t.assignee_id = "+arg(v.ID))
	case "none":
		where = append(where, "t.assignee_id IS NULL")
	default:
		id, err := uuid.Parse(f.Assignee)
		if err != nil {
			return nil, 0, bad("assignee", "Asignado inválido")
		}
		where = append(where, "t.assignee_id = "+arg(id))
	}
	if f.Overdue {
		where = append(where, overdueSQL)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		p := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		where = append(where, "(t.code ILIKE "+arg(p)+" OR t.title ILIKE $"+strconv.Itoa(len(args))+")")
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM helpdesk_tickets t WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("helpdesk: count: %w", err)
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	sql := ticketSelect + ` WHERE ` + cond + ` ORDER BY ` +
		`CASE WHEN t.status IN ('abierto','en_proceso','en_espera') THEN 0 ELSE 1 END, t.created_at DESC LIMIT ` +
		arg(limit) + ` OFFSET ` + arg(max(f.Offset, 0))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("helpdesk: list: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ticket, error) { return scanTicket(r) })
	if err != nil {
		return nil, 0, fmt.Errorf("helpdesk: list scan: %w", err)
	}
	return out, total, nil
}

// Get returns the ticket with its timeline, filtered for the viewer.
func (s *Service) Get(ctx context.Context, v Viewer, code string) (Detail, error) {
	t, err := s.visible(ctx, s.pool, v, code)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Ticket: t, Attachments: []string{}, Timeline: []Entry{}}
	rows, err := s.pool.Query(ctx, `
		SELECT a.file_sha256, a.comment_id FROM helpdesk_attachments a
		LEFT JOIN helpdesk_comments c ON c.id = a.comment_id
		WHERE a.ticket_id = $1 AND (c.id IS NULL OR NOT c.internal OR $2) ORDER BY a.created_at`, t.ID, v.Attender)
	if err != nil {
		return d, fmt.Errorf("helpdesk: attachments: %w", err)
	}
	byComment := map[uuid.UUID][]string{}
	for rows.Next() {
		var sha string
		var cid *uuid.UUID
		if err := rows.Scan(&sha, &cid); err != nil {
			return d, err
		}
		if cid == nil {
			d.Attachments = append(d.Attachments, sha)
		} else {
			byComment[*cid] = append(byComment[*cid], sha)
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	rows, err = s.pool.Query(ctx, `
		SELECT 'comment', c.created_at, u.id, u.full_name, c.body, c.internal, '', '', '', '', c.id
		FROM helpdesk_comments c JOIN users u ON u.id = c.author_id
		WHERE c.ticket_id = $1 AND (NOT c.internal OR $2)
		UNION ALL
		SELECT 'event', e.created_at, u.id, coalesce(u.full_name, ''), '', false, e.kind, e.from_value, e.to_value, e.note, NULL
		FROM helpdesk_events e LEFT JOIN users u ON u.id = e.actor_id
		WHERE e.ticket_id = $1
		ORDER BY 2, 1 DESC`, t.ID, v.Attender)
	if err != nil {
		return d, fmt.Errorf("helpdesk: timeline: %w", err)
	}
	for rows.Next() {
		var en Entry
		var uid *uuid.UUID
		var uname string
		var cid *uuid.UUID
		if err := rows.Scan(&en.Type, &en.At, &uid, &uname, &en.Body, &en.Internal, &en.Kind, &en.From, &en.To, &en.Note, &cid); err != nil {
			return d, err
		}
		if uid != nil {
			en.Author = &Person{ID: *uid, Name: uname}
		}
		if cid != nil {
			en.Attachments = byComment[*cid]
		}
		d.Timeline = append(d.Timeline, en)
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	d.Can = s.actions(v, t)
	return d, nil
}

func (s *Service) actions(v Viewer, t Ticket) Actions {
	final := t.Status == StatusClosed || t.Status == StatusCanceled
	a := Actions{Statuses: []string{}}
	a.Comment = !final
	a.Internal = v.Attender && !final
	a.Assign = v.Attender && !final
	a.Edit = v.Attender && !final
	for _, to := range []string{StatusWorking, StatusWaiting, StatusResolved, StatusClosed, StatusCanceled} {
		if s.allowed(v, t, to) == nil {
			a.Statuses = append(a.Statuses, to)
		}
	}
	return a
}

// lock loads a visible ticket FOR UPDATE inside tx.
func (s *Service) lock(ctx context.Context, tx pgx.Tx, v Viewer, code string) (Ticket, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM helpdesk_tickets WHERE code = $1 FOR UPDATE`, code); err != nil {
		return Ticket{}, fmt.Errorf("helpdesk: lock: %w", err)
	}
	return s.visible(ctx, tx, v, code)
}

// firstResponse sets first_response_at when someone other than the
// requester answers for the first time.
func firstResponse(ctx context.Context, tx pgx.Tx, t Ticket, actor uuid.UUID, now time.Time) error {
	if t.FirstResponseAt != nil || actor == t.Requester.ID {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET first_response_at = $2 WHERE id = $1 AND first_response_at IS NULL`, t.ID, now)
	return err
}

// Comment adds a public comment or (attenders only) an internal note.
func (s *Service) Comment(ctx context.Context, v Viewer, code, body string, internal bool, attachments []string) error {
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 5000 {
		return bad("body", "El comentario es obligatorio (máximo 5000 caracteres)")
	}
	if err := validAttachments(attachments); err != nil {
		return err
	}
	now := s.now()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lock(ctx, tx, v, code)
		if err != nil {
			return err
		}
		if internal && !v.Attender {
			return ErrForbidden
		}
		if t.Status == StatusClosed || t.Status == StatusCanceled {
			return ErrConflict
		}
		var cid uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO helpdesk_comments (ticket_id, author_id, body, internal, created_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, t.ID, v.ID, body, internal, now).Scan(&cid); err != nil {
			return fmt.Errorf("helpdesk: comment: %w", err)
		}
		if err := attach(ctx, tx, t.ID, &cid, v.ID, attachments); err != nil {
			return err
		}
		if !internal {
			if err := firstResponse(ctx, tx, t, v.ID, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET updated_at = $2 WHERE id = $1`, t.ID, now); err != nil {
			return err
		}
		var to []uuid.UUID
		switch {
		case internal && t.Assignee != nil:
			to = []uuid.UUID{t.Assignee.ID}
		case internal:
		case t.Assignee != nil:
			to = []uuid.UUID{t.Requester.ID, t.Assignee.ID}
		default:
			if to, err = attenderIDs(ctx, tx); err != nil {
				return err
			}
			to = append(to, t.Requester.ID)
		}
		title := "Nuevo comentario en " + code
		if internal {
			title = "Nota interna en " + code
		}
		if err := notify.Send(ctx, tx, v.ID, to, notify.Notice{Kind: "helpdesk.comment", Title: title, Body: t.Title, Link: link(code)}); err != nil {
			return err
		}
		after := map[string]any{"comment_id": cid, "internal": internal, "attachments": attachments}
		if !internal {
			after["body"] = body
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.comment", Entity: "helpdesk_ticket", EntityID: code, After: after})
	})
}

// Assign sets (or clears, with nil) the ticket's assignee.
func (s *Service) Assign(ctx context.Context, v Viewer, code string, assignee *uuid.UUID) error {
	if !v.Attender {
		return ErrForbidden
	}
	if assignee != nil {
		ok, err := s.IsAttender(ctx, *assignee)
		if err != nil {
			return err
		}
		if !ok {
			return bad("assignee_id", "La persona no atiende la mesa de ayuda")
		}
	}
	now := s.now()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lock(ctx, tx, v, code)
		if err != nil {
			return err
		}
		if t.Status == StatusClosed || t.Status == StatusCanceled {
			return ErrConflict
		}
		var from, to string
		if t.Assignee != nil {
			from = t.Assignee.Name
		}
		if (t.Assignee == nil && assignee == nil) || (t.Assignee != nil && assignee != nil && t.Assignee.ID == *assignee) {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET assignee_id = $2, updated_at = $3 WHERE id = $1`, t.ID, assignee, now); err != nil {
			return fmt.Errorf("helpdesk: assign: %w", err)
		}
		if assignee != nil {
			if err := tx.QueryRow(ctx, `SELECT full_name FROM users WHERE id = $1`, *assignee).Scan(&to); err != nil {
				return err
			}
			if err := notify.Send(ctx, tx, v.ID, []uuid.UUID{*assignee}, notify.Notice{Kind: "helpdesk.assigned", Title: "Le asignaron " + code, Body: t.Title, Link: link(code)}); err != nil {
				return err
			}
		}
		if err := event(ctx, tx, t.ID, &v.ID, now, "assigned", from, to, ""); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.assigned", Entity: "helpdesk_ticket", EntityID: code,
			Before: map[string]any{"assignee": from}, After: map[string]any{"assignee_id": assignee}})
	})
}

// Update changes the priority (recomputing due dates) or the category.
func (s *Service) Update(ctx context.Context, v Viewer, code string, priority *string, category *uuid.UUID) error {
	if !v.Attender {
		return ErrForbidden
	}
	if priority != nil && !validPriority(*priority) {
		return bad("priority", "Prioridad inválida")
	}
	sched, err := s.settings.Schedule(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lock(ctx, tx, v, code)
		if err != nil {
			return err
		}
		if t.Status == StatusClosed || t.Status == StatusCanceled {
			return ErrConflict
		}
		if priority != nil && *priority != t.Priority {
			respDue, resDue, err := s.dues(ctx, tx, *priority, t.CreatedAt, sched)
			if err != nil {
				return err
			}
			var paused int
			if err := tx.QueryRow(ctx, `SELECT paused_seconds FROM helpdesk_tickets WHERE id = $1`, t.ID).Scan(&paused); err != nil {
				return err
			}
			shift := time.Duration(paused) * time.Second
			if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET priority = $2, response_due_at = $3, resolution_due_at = $4,
				overdue_notified_at = NULL, updated_at = $5 WHERE id = $1`, t.ID, *priority, respDue.Add(shift), resDue.Add(shift), now); err != nil {
				return fmt.Errorf("helpdesk: priority: %w", err)
			}
			if err := event(ctx, tx, t.ID, &v.ID, now, "priority", t.Priority, *priority, ""); err != nil {
				return err
			}
		}
		if category != nil && *category != t.Category.ID {
			var name string
			err := tx.QueryRow(ctx, `SELECT name FROM helpdesk_categories WHERE id = $1 AND active`, *category).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				return bad("category_id", "Categoría inválida")
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE helpdesk_tickets SET category_id = $2, updated_at = $3 WHERE id = $1`, t.ID, *category, now); err != nil {
				return err
			}
			if err := event(ctx, tx, t.ID, &v.ID, now, "category", t.Category.Name, name, ""); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "helpdesk.ticket.updated", Entity: "helpdesk_ticket", EntityID: code,
			Before: map[string]any{"priority": t.Priority, "category_id": t.Category.ID}, After: map[string]any{"priority": priority, "category_id": category}})
	})
}

// Summary counts the queue for an attender (zeros for others).
func (s *Service) Summary(ctx context.Context, v Viewer) (Summary, error) {
	var out Summary
	if !v.Attender {
		return out, nil
	}
	err := s.pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE t.status IN ('abierto','en_proceso','en_espera')),
		count(*) FILTER (WHERE t.status IN ('abierto','en_proceso','en_espera') AND t.assignee_id IS NULL),
		count(*) FILTER (WHERE `+overdueSQL+`),
		count(*) FILTER (WHERE t.status IN ('abierto','en_proceso','en_espera') AND t.assignee_id = $2)
		FROM helpdesk_tickets t`, s.now(), v.ID).Scan(&out.Open, &out.Unassigned, &out.Overdue, &out.Mine)
	if err != nil {
		return out, fmt.Errorf("helpdesk: summary: %w", err)
	}
	return out, nil
}

// AttachmentVisible reports whether the viewer may download sha from the
// ticket: the ticket is visible and the file is not on an internal note
// the viewer cannot see.
func (s *Service) AttachmentVisible(ctx context.Context, v Viewer, code, sha string) (bool, error) {
	t, err := s.visible(ctx, s.pool, v, code)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var ok bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM helpdesk_attachments a LEFT JOIN helpdesk_comments c ON c.id = a.comment_id
		WHERE a.ticket_id = $1 AND a.file_sha256 = $2 AND (c.id IS NULL OR NOT c.internal OR $3))`, t.ID, sha, v.Attender).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("helpdesk: attachment visible: %w", err)
	}
	return ok, nil
}
