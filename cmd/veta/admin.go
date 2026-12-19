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

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

const adminUsage = "usage: veta admin create-user --email E --name N --role admin_sistema"

func runAdmin(args []string) int {
	if len(args) == 0 || args[0] != "create-user" {
		fmt.Fprintln(os.Stderr, adminUsage)
		return 2
	}
	fs := flag.NewFlagSet("admin create-user", flag.ContinueOnError)
	email := fs.String("email", "", "user email")
	name := fs.String("name", "", "full name")
	role := fs.String("role", "admin_sistema", "role key")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *email == "" || *name == "" {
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
	return adminCreateUser(ctx, pool, *email, *name, *role, os.Stdin, os.Stdout, os.Stderr)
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
	ctx = audit.WithActor(ctx, audit.Actor{UserAgent: "cli", RequestID: "cli"})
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
