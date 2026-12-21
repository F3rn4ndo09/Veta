package helpdesk_test

import (
	"errors"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
)

func TestTransitions(t *testing.T) {
	type step struct {
		who  string // "req" or "att"
		in   helpdesk.StatusInput
		want error // nil, ErrForbidden, ErrConflict or errValidation
	}
	errValidation := errors.New("validation")
	cases := map[string][]step{
		"requester cancels open":       {{"req", helpdesk.StatusInput{Status: "cancelado", Reason: "ya funcionó"}, nil}},
		"requester cannot start":       {{"req", helpdesk.StatusInput{Status: "en_proceso"}, helpdesk.ErrForbidden}},
		"requester cannot cancel busy": {{"att", helpdesk.StatusInput{Status: "en_proceso"}, nil}, {"req", helpdesk.StatusInput{Status: "cancelado", Reason: "x"}, helpdesk.ErrForbidden}},
		"cancel needs reason":          {{"att", helpdesk.StatusInput{Status: "cancelado"}, errValidation}},
		"resolve needs solution":       {{"att", helpdesk.StatusInput{Status: "resuelto"}, errValidation}},
		"resolve then close":           {{"att", helpdesk.StatusInput{Status: "resuelto", Solution: "Cambio de tóner"}, nil}, {"req", helpdesk.StatusInput{Status: "cerrado"}, nil}},
		"closed is final":              {{"att", helpdesk.StatusInput{Status: "resuelto", Solution: "s"}, nil}, {"req", helpdesk.StatusInput{Status: "cerrado"}, nil}, {"att", helpdesk.StatusInput{Status: "en_proceso"}, helpdesk.ErrConflict}},
		"cannot close open":            {{"req", helpdesk.StatusInput{Status: "cerrado"}, helpdesk.ErrConflict}},
		"unknown status":               {{"att", helpdesk.StatusInput{Status: "vencido"}, errValidation}},
		"reopen within 7 days":         {{"att", helpdesk.StatusInput{Status: "resuelto", Solution: "s"}, nil}, {"req", helpdesk.StatusInput{Status: "en_proceso"}, nil}},
	}
	for name, steps := range cases {
		e := newEnv(t)
		tk := e.create(e.requester, "media")
		for i, s := range steps {
			v := e.requester
			if s.who == "att" {
				v = e.attender
			}
			err := e.svc.SetStatus(e.ctx(v), v, tk.Code, s.in)
			var ve *helpdesk.ValidationError
			switch {
			case s.want == errValidation && errors.As(err, &ve):
			case s.want == nil && err == nil:
			case s.want != nil && s.want != errValidation && errors.Is(err, s.want):
			default:
				t.Errorf("%s step %d: err = %v, want %v", name, i, err, s.want)
			}
		}
	}
}

func TestReopen_AfterSevenDaysConflict(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	if err := e.svc.SetStatus(e.ctx(e.attender), e.attender, tk.Code, helpdesk.StatusInput{Status: "resuelto", Solution: "s"}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(8 * 24 * time.Hour)
	if err := e.svc.SetStatus(e.ctx(e.requester), e.requester, tk.Code, helpdesk.StatusInput{Status: "en_proceso"}); !errors.Is(err, helpdesk.ErrConflict) {
		t.Fatalf("late reopen err = %v", err)
	}
}

func TestComment_InternalForbiddenForRequester(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	if err := e.svc.Comment(e.ctx(e.requester), e.requester, tk.Code, "x", true, nil); !errors.Is(err, helpdesk.ErrForbidden) {
		t.Fatalf("err = %v", err)
	}
	if err := e.svc.Comment(e.ctx(e.other), e.other, tk.Code, "x", false, nil); !errors.Is(err, helpdesk.ErrNotFound) {
		t.Fatalf("stranger comment err = %v", err)
	}
	_ = e.svc.SetStatus(e.ctx(e.requester), e.requester, tk.Code, helpdesk.StatusInput{Status: "cancelado", Reason: "r"})
	if err := e.svc.Comment(e.ctx(e.requester), e.requester, tk.Code, "x", false, nil); !errors.Is(err, helpdesk.ErrConflict) {
		t.Fatalf("comment on canceled err = %v", err)
	}
}
