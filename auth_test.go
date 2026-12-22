package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	testLogin    = "owner"
	testPassword = "correct horse battery"
)

// noRedirect shows each redirect as it is, so tests can check where it points.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func setPassword(dbURL, login, password string) error {
	return setPasswordCmd(context.Background(), dbURL, []string{login}, strings.NewReader(password+"\n"))
}

// ownerApp starts the app with the owner's password already set by the command.
func ownerApp(t *testing.T) (base, dbURL string) {
	t.Helper()
	base, dbURL, _ = startApp(t)
	if err := setPassword(dbURL, testLogin, testPassword); err != nil {
		t.Fatal(err)
	}
	return base, dbURL
}

// advance moves the app's clock forward for the rest of the test.
func advance(t *testing.T, d time.Duration) {
	clockSkew.Add(int64(d))
	t.Cleanup(func() { clockSkew.Store(0) })
}

// send makes one request, carrying the session cookie if given, and returns the response with its body.
func send(t *testing.T, method, target string, session *http.Cookie, form url.Values) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if session != nil {
		req.AddCookie(session)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

func login(t *testing.T, base, user, password string) *http.Response {
	t.Helper()
	res, _ := send(t, "POST", base+"/admin/login", nil, url.Values{"login": {user}, "password": {password}})
	return res
}

// loginOK logs in and returns the session cookie.
func loginOK(t *testing.T, base string) *http.Cookie {
	t.Helper()
	res := login(t, base, testLogin, testPassword)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin/" {
		t.Fatalf("login = %d to %q, want 303 to /admin/", res.StatusCode, res.Header.Get("Location"))
	}
	for _, c := range res.Cookies() {
		if c.Name == "session" {
			return c
		}
	}
	t.Fatal("login set no session cookie")
	return nil
}

// wantAdmin checks the cookie opens the admin home page.
func wantAdmin(t *testing.T, base string, session *http.Cookie) {
	t.Helper()
	if res, _ := send(t, "GET", base+"/admin/", session, nil); res.StatusCode != http.StatusOK {
		t.Fatalf("GET /admin/ = %d, want 200", res.StatusCode)
	}
}

// wantLoginPage checks the cookie no longer opens the admin: it is sent to the login page.
func wantLoginPage(t *testing.T, base string, session *http.Cookie) {
	t.Helper()
	res, _ := send(t, "GET", base+"/admin/", session, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/admin/login" {
		t.Fatalf("GET /admin/ = %d to %q, want 303 to /admin/login", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestPasswordShorterThan12IsRefused(t *testing.T) {
	base, dbURL, _ := startApp(t)
	// 11 characters; the Cyrillic one is 22 bytes, so length counts characters.
	for _, short := range []string{"eleven-char", "пароль-коро"} {
		if err := setPassword(dbURL, testLogin, short); err == nil {
			t.Fatalf("password %q was accepted", short)
		}
		if res := login(t, base, testLogin, short); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("login with refused password = %d, want 401", res.StatusCode)
		}
	}
	if err := setPassword(dbURL, testLogin, "twelve-chars"); err != nil {
		t.Fatalf("12-character password refused: %v", err)
	}
	if res := login(t, base, testLogin, "twelve-chars"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login = %d, want 303", res.StatusCode)
	}
}

func TestOwnerLogsIn(t *testing.T) {
	base, _ := ownerApp(t)
	wantLoginPage(t, base, nil)

	if res := login(t, base, testLogin, "wrong password!"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d, want 401", res.StatusCode)
	}
	if res := login(t, base, "someone", testPassword); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong login = %d, want 401", res.StatusCode)
	}
	if res, _ := send(t, "GET", base+"/admin/", &http.Cookie{Name: "session", Value: "made-up"}, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("made-up session = %d, want 303 to login", res.StatusCode)
	}

	session := loginOK(t, base)
	if !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie Secure=%v HttpOnly=%v, want both", session.Secure, session.HttpOnly)
	}
	wantAdmin(t, base, session)
}

func TestNewPasswordClosesSessions(t *testing.T) {
	base, dbURL := ownerApp(t)
	session := loginOK(t, base)
	if err := setPassword(dbURL, testLogin, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	wantLoginPage(t, base, session)
	if res := login(t, base, testLogin, testPassword); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old password = %d, want 401", res.StatusCode)
	}
}

func TestLoginPausesAfterFiveFailuresIn15Minutes(t *testing.T) {
	base, _ := ownerApp(t)

	// Failures older than 15 minutes do not count.
	for range 4 {
		login(t, base, testLogin, "wrong password!")
	}
	advance(t, 15*time.Minute+time.Second)
	for range 4 {
		login(t, base, testLogin, "wrong password!")
	}
	loginOK(t, base)

	for i := range 5 {
		if res := login(t, base, testLogin, "wrong password!"); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d, want 401", i+1, res.StatusCode)
		}
	}
	if res := login(t, base, testLogin, testPassword); res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("right password during pause = %d, want 429", res.StatusCode)
	}
	advance(t, 15*time.Minute+time.Second)
	loginOK(t, base)
}

func TestSessionClosesAfter30MinutesIdle(t *testing.T) {
	base, _ := ownerApp(t)
	session := loginOK(t, base)
	advance(t, 29*time.Minute)
	wantAdmin(t, base, session) // activity restarts the 30 minutes
	advance(t, 29*time.Minute)
	wantAdmin(t, base, session)
	advance(t, 31*time.Minute)
	wantLoginPage(t, base, session)
}

func TestSessionClosesAfter12HoursEvenWhenActive(t *testing.T) {
	base, _ := ownerApp(t)
	session := loginOK(t, base)
	for range 24 { // 24 × 29 min = 11 h 36 min
		advance(t, 29*time.Minute)
		wantAdmin(t, base, session)
	}
	advance(t, 29*time.Minute) // 12 h 05 min
	wantLoginPage(t, base, session)
}

var csrfField = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func TestLogoutNeedsCSRFTokenAndClosesSession(t *testing.T) {
	base, _ := ownerApp(t)
	session := loginOK(t, base)
	_, page := send(t, "GET", base+"/admin/", session, nil)
	m := csrfField.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no CSRF token on the admin page:\n%s", page)
	}

	for _, form := range []url.Values{{}, {"csrf": {"wrong"}}} {
		if res, _ := send(t, "POST", base+"/admin/logout", session, form); res.StatusCode != http.StatusForbidden {
			t.Fatalf("logout with csrf=%q = %d, want 403", form.Get("csrf"), res.StatusCode)
		}
	}
	wantAdmin(t, base, session)

	res, _ := send(t, "POST", base+"/admin/logout", session, url.Values{"csrf": {m[1]}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout = %d, want 303", res.StatusCode)
	}
	wantLoginPage(t, base, session)
}

func TestAdminIsNoindex(t *testing.T) {
	base, _ := ownerApp(t)
	session := loginOK(t, base)
	for _, path := range []string{"/admin/login", "/admin/"} {
		res, body := send(t, "GET", base+path, session, nil)
		if got := res.Header.Get("X-Robots-Tag"); got != "noindex" {
			t.Errorf("%s X-Robots-Tag = %q, want noindex", path, got)
		}
		if !strings.Contains(body, `<meta name="robots" content="noindex">`) {
			t.Errorf("%s has no robots noindex meta", path)
		}
	}
}
