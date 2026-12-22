package main

import (
	"bufio"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	minPasswordLen   = 12
	pbkdf2Iterations = 600_000
	maxFailures      = 5
	failureWindow    = 15 * time.Minute
	idleTimeout      = 30 * time.Minute
	absoluteTimeout  = 12 * time.Hour
	sessionCookie    = "session"
	loginLockID      = int64(22) // advisory lock key for login checks; any number unique in this database
)

var (
	errBadLogin = errors.New("wrong login or password")
	errLocked   = errors.New("too many failed attempts")
)

// clockSkew shifts the app's clock. Only tests change it, to step over timeouts.
var clockSkew atomic.Int64

func now() time.Time { return time.Now().Add(time.Duration(clockSkew.Load())) }

func hashPassword(password string, salt []byte) []byte {
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, 32)
	if err != nil {
		panic(err) // only fails for an invalid key length or in FIPS mode with a short salt
	}
	return key
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// setPasswordCmd is `site set-password <login>`: it reads the password from the first line of stdin.
// shortcut: the password echoes if typed into a terminal; pipe it in, or add golang.org/x/term if that matters.
func setPasswordCmd(ctx context.Context, dbURL string, args []string, stdin io.Reader) error {
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: site set-password <login>, with the password on stdin")
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	password := strings.TrimRight(line, "\r\n")
	if n := utf8.RuneCountInString(password); n < minPasswordLen {
		return fmt.Errorf("password has %d characters, needs at least %d", n, minPasswordLen)
	}
	pool, err := openDB(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	salt := make([]byte, 16)
	rand.Read(salt)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO owner (id, login, salt, password_hash) VALUES (1, $1, $2, $3)
			ON CONFLICT (id) DO UPDATE SET login = EXCLUDED.login, salt = EXCLUDED.salt, password_hash = EXCLUDED.password_hash`,
			args[0], salt, hashPassword(password, salt)); err != nil {
			return err
		}
		// A new password closes every session and lifts the pause.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM login_failures`)
		return err
	})
}

// setAgentKeyCmd is `site set-agent-key`: it makes a new random key, stores its hash and prints the key once.
// The old key stops working.
func setAgentKeyCmd(ctx context.Context, dbURL string, out io.Writer) error {
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := openDB(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	key := rand.Text() + rand.Text() // 260 random bits: SHA-256 is enough, no slow hash needed
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_key (id, key_hash) VALUES (1, $1)
		ON CONFLICT (id) DO UPDATE SET key_hash = EXCLUDED.key_hash`, tokenHash(key)); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, key)
	return err
}

type auth struct{ pool *pgxpool.Pool }

// agent says whether the key is the agent's current key.
func (a auth) agent(ctx context.Context, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	var ok bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agent_key WHERE key_hash = $1)`, tokenHash(key)).Scan(&ok)
	return ok, err
}

// login checks the credentials and opens a session, returning its cookie value.
func (a auth) login(ctx context.Context, login, password string) (string, error) {
	var token string
	var result error
	err := pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
		// One check at a time, so parallel guesses cannot slip past the limit.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, loginLockID); err != nil {
			return err
		}
		t := now()
		if _, err := tx.Exec(ctx, `DELETE FROM login_failures WHERE at <= $1`, t.Add(-failureWindow)); err != nil {
			return err
		}
		var failures int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM login_failures`).Scan(&failures); err != nil {
			return err
		}
		if failures >= maxFailures {
			result = errLocked
			return nil
		}

		var storedLogin string
		var salt, hash []byte
		err := tx.QueryRow(ctx, `SELECT login, salt, password_hash FROM owner WHERE id = 1`).Scan(&storedLogin, &salt, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			salt = make([]byte, 16) // no password set yet: nothing matches
		} else if err != nil {
			return err
		}
		// The hash always runs, so timing does not tell a wrong login from a wrong password.
		passOK := subtle.ConstantTimeCompare(hashPassword(password, salt), hash) == 1
		loginOK := subtle.ConstantTimeCompare([]byte(login), []byte(storedLogin)) == 1
		if !passOK || !loginOK {
			result = errBadLogin
			_, err := tx.Exec(ctx, `INSERT INTO login_failures (at) VALUES ($1)`, t)
			return err
		}

		token = rand.Text()
		if _, err := tx.Exec(ctx, `DELETE FROM login_failures`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE last_seen_at <= $1 OR created_at <= $2`,
			t.Add(-idleTimeout), t.Add(-absoluteTimeout)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO sessions (token_hash, csrf, created_at, last_seen_at) VALUES ($1, $2, $3, $3)`,
			tokenHash(token), rand.Text(), t)
		return err
	})
	if err != nil {
		return "", err
	}
	return token, result
}

// session touches a live session and returns its CSRF token, or pgx.ErrNoRows if it is closed or expired.
func (a auth) session(ctx context.Context, token string) (string, error) {
	t := now()
	var csrf string
	err := a.pool.QueryRow(ctx, `
		UPDATE sessions SET last_seen_at = $2
		WHERE token_hash = $1 AND last_seen_at > $3 AND created_at > $4
		RETURNING csrf`,
		tokenHash(token), t, t.Add(-idleTimeout), t.Add(-absoluteTimeout)).Scan(&csrf)
	return csrf, err
}

func (a auth) logout(ctx context.Context, token string) error {
	_, err := a.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash(token))
	return err
}

// owner lets only the logged-in owner through, and rejects changing requests without the CSRF token.
func (a auth) owner(next func(w http.ResponseWriter, r *http.Request, csrf string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		var csrf string
		if err == nil {
			csrf, err = a.session(r.Context(), c.Value)
		}
		if errors.Is(err, http.ErrNoCookie) || errors.Is(err, pgx.ErrNoRows) {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			log.Printf("session: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			got := r.Header.Get("X-CSRF-Token")
			if got == "" {
				// Parsed here so a big upload waits on disk, not in memory; other forms parse as usual.
				err := r.ParseMultipartForm(1 << 20)
				if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
					http.Error(w, "Файл слишком большой: сайт принимает до 40 МБ.", http.StatusRequestEntityTooLarge)
					return
				}
				if err != nil && !errors.Is(err, http.ErrNotMultipart) {
					log.Printf("admin form: %v", err)
					http.Error(w, "the form cannot be read", http.StatusBadRequest)
					return
				}
				got = r.PostFormValue("csrf")
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(csrf)) != 1 {
				http.Error(w, "missing or wrong CSRF token", http.StatusForbidden)
				return
			}
		}
		next(w, r, csrf)
	}
}

var adminPages = template.Must(template.New("").Parse(`
{{define "head"}}<!DOCTYPE html>
<html lang="ru"><head><meta charset="utf-8"><meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.}}</title></head><body>{{end}}

{{define "login"}}{{template "head" "Вход"}}
<h1>Вход</h1>
{{with .}}<p role="alert">{{.}}</p>{{end}}
<form method="post" action="/admin/login">
<p><label>Логин <input name="login" autocomplete="username" required></label></p>
<p><label>Пароль <input type="password" name="password" autocomplete="current-password" required></label></p>
<p><button>Войти</button></p>
</form></body></html>{{end}}

{{define "home"}}{{template "head" "Админка"}}
<h1>Админка</h1>
<p><a href="/admin/review">Проверить</a></p>
<p><a href="/admin/hero/ru">Герой</a></p>
<p><a href="/admin/experience">Опыт и Путь</a></p>
<p><a href="/admin/works">Кейсы и Проекты</a></p>
<p><a href="/admin/notes">Заметки</a></p>
<p><a href="/admin/images">Картинки</a></p>
<p><a href="/admin/skills">Навыки</a></p>
<p><a href="/admin/principles/ru">Принципы</a></p>
<p><a href="/admin/contacts/ru">Контакты</a></p>
<form method="post" action="/admin/offers"><input type="hidden" name="csrf" value="{{.CSRF}}">
<p><label><input type="checkbox" name="open" value="1"{{if .Open}} checked{{end}}> Плашка «Открыт к предложениям» в Герое и Контактах</label> <button>Сохранить</button></p></form>
<form method="post" action="/admin/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Выйти</button></form>
</body></html>{{end}}
`))

func render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := adminPages.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// adminHandler serves /admin/. Every response carries noindex.
func adminHandler(a auth, c content, s images) http.Handler {
	mux := http.NewServeMux()
	imageRoutes(mux, a, s)
	editorRoutes(mux, a, c)
	mux.HandleFunc("GET /admin/login", func(w http.ResponseWriter, r *http.Request) {
		render(w, http.StatusOK, "login", "")
	})
	mux.HandleFunc("POST /admin/login", func(w http.ResponseWriter, r *http.Request) {
		token, err := a.login(r.Context(), r.PostFormValue("login"), r.PostFormValue("password"))
		switch {
		case errors.Is(err, errLocked):
			render(w, http.StatusTooManyRequests, "login", "Слишком много неудачных попыток. Вход на паузе, попробуйте позже.")
		case errors.Is(err, errBadLogin):
			render(w, http.StatusUnauthorized, "login", "Неверный логин или пароль.")
		case err != nil:
			log.Printf("login: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/admin",
				Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		}
	})
	mux.HandleFunc("GET /admin/{$}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		open, err := c.openToOffers(r.Context())
		if err != nil {
			log.Printf("admin home: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, http.StatusOK, "home", struct {
			CSRF string
			Open bool
		}{csrf, open})
	}))
	mux.HandleFunc("POST /admin/logout", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		c, _ := r.Cookie(sessionCookie) // owner already checked it is there
		if err := a.logout(r.Context(), c.Value); err != nil {
			log.Printf("logout: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/admin", MaxAge: -1, Secure: true, HttpOnly: true})
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		mux.ServeHTTP(w, r)
	})
}
