package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/f3rn4ndo09/veta/internal/platform/apitokens"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const adminUsage = `usage:
  veta admin create-user --email E --name N --role admin_sistema
  veta admin reset-password --email E   (new password from the terminal or stdin)
  veta admin reset-mfa --email E
  veta admin issue-token --name N --scope catalog:read   (prints the token once, on stdout)`

// cliActor is the audit actor of every CLI action. Only the CLI can produce
// it: the HTTP layer refuses "cli" as a client request ID.
var cliActor = audit.Actor{UserAgent: "cli", RequestID: "cli"}

func runAdmin(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, adminUsage)
		return 2
	}
	if args[0] == "issue-token" {
		return runIssueToken(args[1:])
	}
	fs := flag.NewFlagSet("admin "+args[0], flag.ContinueOnError)
	email := fs.String("email", "", "user email")
	var name, role *string
	switch args[0] {
	case "create-user":
		name = fs.String("name", "", "full name")
		role = fs.String("role", "admin_sistema", "role key")
	case "reset-password", "reset-mfa":
	default:
		fmt.Fprintln(os.Stderr, adminUsage)
		return 2
	}
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *email == "" || (name != nil && *name == "") {
		fmt.Fprintln(os.Stderr, adminUsage)
		return 2
	}
	url := os.Getenv("VETA_DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "config error: VETA_DATABASE_URL is required")
		return 1
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database error:", err)
		return 1
	}
	defer pool.Close()
	switch args[0] {
	case "reset-password":
		return adminResetPassword(ctx, pool, *email, os.Stdin, os.Stdout, os.Stderr)
	case "reset-mfa":
		return adminResetMFA(ctx, pool, *email, os.Stdout, os.Stderr)
	}
	return adminCreateUser(ctx, pool, *email, *name, *role, os.Stdin, os.Stdout, os.Stderr)
}

func runIssueToken(args []string) int {
	fs := flag.NewFlagSet("admin issue-token", flag.ContinueOnError)
	name := fs.String("name", "", "token name, e.g. veta-public")
	scope := fs.String("scope", "", "comma-separated scopes, e.g. catalog:read")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*name) == "" || strings.TrimSpace(*scope) == "" {
		fmt.Fprintln(os.Stderr, adminUsage)
		return 2
	}
	url := os.Getenv("VETA_DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "config error: VETA_DATABASE_URL is required")
		return 1
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database error:", err)
		return 1
	}
	defer pool.Close()
	return adminIssueToken(ctx, pool, *name, strings.Split(*scope, ","), os.Stdout, os.Stderr)
}

// adminIssueToken issues a service token and writes its text, and nothing
// else, to stdout: it is the only time the text exists outside the
// caller's secret store. Audited with the CLI actor.
func adminIssueToken(ctx context.Context, pool *pgxpool.Pool, name string, scopes []string, stdout, stderr io.Writer) int {
	ctx = audit.WithActor(ctx, cliActor)
	for i := range scopes {
		scopes[i] = strings.TrimSpace(scopes[i])
	}
	plain, tok, err := apitokens.NewService(pool).Issue(ctx, name, scopes)
	var ve *apitokens.ValidationError
	switch {
	case errors.As(err, &ve):
		fmt.Fprintln(stderr, "error:", ve.Message)
		return 1
	case err != nil:
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	fmt.Fprintln(stdout, plain)
	fmt.Fprintf(stderr, "token %q issued (prefix %s, scopes %s); it will not be shown again\n", tok.Name, tok.Prefix, strings.Join(tok.Scopes, ","))
	return 0
}

// adminResetPassword sets a new password for email (read like create-user),
// clears its lockout and ends all its sessions. Audited with the CLI actor.
// It is the recovery path when no administrator can sign in.
func adminResetPassword(ctx context.Context, pool *pgxpool.Pool, email string, stdin io.Reader, stdout, stderr io.Writer) int {
	us := users.NewService(pool)
	u, err := us.GetByEmail(ctx, email)
	if err != nil {
		return userLookupFailed(stderr, email, err)
	}
	pw, err := readPassword(stdin, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ctx = audit.WithActor(ctx, cliActor)
	if err := us.ResetPassword(ctx, nil, u.ID, pw); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if err := cliSessions(pool).RevokeAllForUser(ctx, u.ID); err != nil {
		fmt.Fprintln(stderr, "error: contraseña cambiada, pero no se pudieron cerrar las sesiones:", err)
		return 1
	}
	fmt.Fprintf(stdout, "contraseña restablecida: %s; sesiones cerradas\n", u.Email)
	return 0
}

// adminResetMFA turns 2FA off for email and ends all its sessions, so the
// user enrols again at the next login. Audited with the CLI actor.
func adminResetMFA(ctx context.Context, pool *pgxpool.Pool, email string, stdout, stderr io.Writer) int {
	us := users.NewService(pool)
	u, err := us.GetByEmail(ctx, email)
	if err != nil {
		return userLookupFailed(stderr, email, err)
	}
	ctx = audit.WithActor(ctx, cliActor)
	sessions := cliSessions(pool)
	// Disable needs neither the encryption key nor the clock-sensitive TOTP
	// code paths, so no AEAD is configured here.
	if err := auth.NewMFA(pool, us, sessions, nil, nil).Disable(ctx, u.ID); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if err := sessions.RevokeAllForUser(ctx, u.ID); err != nil {
		fmt.Fprintln(stderr, "error: 2FA desactivada, pero no se pudieron cerrar las sesiones:", err)
		return 1
	}
	fmt.Fprintf(stdout, "verificación en dos pasos desactivada: %s; sesiones cerradas\n", u.Email)
	return 0
}

// cliSessions is only used to revoke sessions; the lifetimes do not matter.
func cliSessions(pool *pgxpool.Pool) *auth.Sessions {
	return auth.NewSessions(pool, time.Minute, time.Minute, nil)
}

func userLookupFailed(stderr io.Writer, email string, err error) int {
	if errors.Is(err, users.ErrNotFound) {
		fmt.Fprintf(stderr, "error: no existe un usuario con el correo %s\n", users.NormalizeEmail(email))
	} else {
		fmt.Fprintln(stderr, "error:", err)
	}
	return 1
}

// adminCreateUser reads the password (without echo from a terminal, as one
// line otherwise), creates the user with the role and audits it as actor
// "cli". An existing email is an error, never an update.
func adminCreateUser(ctx context.Context, pool *pgxpool.Pool, email, name, role string, stdin io.Reader, stdout, stderr io.Writer) int {
	pw, err := readPassword(stdin, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ctx = audit.WithActor(ctx, cliActor)
	u, err := users.NewService(pool).Create(ctx, users.CreateInput{
		Email: email, FullName: name, Password: pw, RoleKeys: []string{role},
	})
	switch {
	case errors.Is(err, users.ErrEmailTaken):
		fmt.Fprintf(stderr, "error: ya existe un usuario con el correo %s\n", users.NormalizeEmail(email))
		return 1
	case errors.Is(err, users.ErrUnknownRole):
		fmt.Fprintf(stderr, "error: rol desconocido %q\n", role)
		return 1
	case err != nil:
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	fmt.Fprintf(stdout, "usuario creado: %s (%s) con rol %s\n", u.Email, u.ID, role)
	return 0
}

// readPassword prompts twice without echo when stdin is a terminal; otherwise
// it reads a single line (scripts and tests).
func readPassword(stdin io.Reader, prompt io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(prompt, "Contraseña: ")
		a, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(prompt)
		if err != nil {
			return "", err
		}
		fmt.Fprint(prompt, "Repita la contraseña: ")
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(prompt)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("las contraseñas no coinciden")
		}
		return string(a), nil
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", errors.New("no se pudo leer la contraseña de la entrada estándar")
	}
	return strings.TrimRight(line, "\r\n"), nil
}
