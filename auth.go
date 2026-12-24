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
{{define "theme"}}` + fontFaces + `:root{--bg:#dededb;--card:#f6f6f3;--ink:#0b0b0b;--muted:#565654;--rule:#cbcbc7;--accent:#b8123a;--on:#fff;--f1:#fff;--f2:#cfcfcb;--f3:#a9a9a5;--edge:#85857f;--floor:#dcdcd8;color-scheme:light}
@media (prefers-color-scheme:dark){:root{--bg:#050505;--card:#141414;--ink:#fff;--muted:#a3a3a3;--rule:#292929;--accent:#f5304f;--on:#0b0b0b;--f1:#2b3138;--f2:#171b20;--f3:#0d1013;--edge:#454d56;--floor:#1c2126;color-scheme:dark}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.5 "Golos Text",system-ui,sans-serif}
a{color:inherit}:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
{{end}}

{{define "head"}}<!DOCTYPE html>
<html lang="ru"><head><meta charset="utf-8"><meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.}}</title>
<style>
{{template "theme"}}body{max-width:900px;margin:0 auto;padding:16px 16px 64px;overflow-wrap:anywhere}
h1{margin:8px 0 16px;font-size:clamp(24px,4vw,32px);line-height:1.2}h2{font-size:19px}h3{margin:0 0 8px;color:var(--muted);font-size:14px;font-weight:400}
p{margin:0 0 14px}ol,ul{list-style:none;margin:16px 0;padding:0}
body>ol>li,body>ul>li,section{margin:0 0 14px;padding:18px;background:var(--card);border:1px solid var(--rule);border-radius:20px}
section h2{margin:0 0 12px}section li{padding:14px 0;border-top:1px solid var(--rule)}section p{white-space:pre-line}
section:has(>div){display:grid;grid-template-columns:1fr 1fr;gap:0 28px}section:has(>div)>:not(div){grid-column:1/-1}
nav,p:has(>a+a){display:flex;flex-wrap:wrap;gap:8px}
nav a{padding:9px 16px;border:1px solid var(--rule);border-radius:12px;text-decoration:none}nav a[aria-current]{background:var(--ink);border-color:var(--ink);color:var(--bg)}
nav+p{margin-top:14px}form{margin:0 0 12px}
label{display:block;margin:0 0 12px;color:var(--muted);font-size:14px}label:has([type=checkbox]){color:var(--ink);font-size:16px}
input,textarea,select{display:block;width:100%;min-height:44px;margin-top:5px;padding:9px 12px;border:1px solid var(--rule);border-radius:12px;background:var(--card);color:var(--ink);font:inherit;font-size:16px}
textarea{resize:vertical;field-sizing:content;min-height:112px}
[type=checkbox]{display:inline-block;width:22px;height:22px;min-height:0;margin:0 8px 0 0;accent-color:var(--accent);vertical-align:-5px}
fieldset{margin:0 0 12px;padding:14px 14px 2px;border:1px solid var(--rule);border-radius:12px}
button{min-height:44px;min-width:44px;padding:9px 18px;border:1px solid var(--rule);border-radius:12px;background:var(--card);color:inherit;font:inherit;cursor:pointer}
button:hover{border-color:var(--ink)}button:disabled{opacity:.4;cursor:default}
form[action$="/publish"] button,.login button{background:var(--accent);border-color:var(--accent);color:var(--on)}
form[action$="/up"],form[action$="/down"]{display:inline-block}
[role=alert]{padding:12px 16px;border:1px solid var(--accent);border-radius:12px;color:var(--accent)}
.login{max-width:380px;margin:12vh auto 0;padding:24px;background:var(--card);border:1px solid var(--rule);border-radius:20px}.login button{width:100%}
@media (max-width:700px){section:has(>div){grid-template-columns:1fr}}
` + coverCSS + `.cover{width:min(100%,320px);border-radius:14px}
</style></head><body>{{end}}

{{define "login"}}{{template "head" "Вход"}}
<main class="login">
<h1>Вход</h1>
{{with .}}<p role="alert">{{.}}</p>{{end}}
<form method="post" action="/admin/login">
<p><label>Логин <input name="login" autocomplete="username" required></label></p>
<p><label>Пароль <input type="password" name="password" autocomplete="current-password" required></label></p>
<p><button>Войти</button></p>
</form></main></body></html>{{end}}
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
	editorRoutes(mux, a, c, agentEnv())
	dashboardRoutes(mux, a, c)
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
