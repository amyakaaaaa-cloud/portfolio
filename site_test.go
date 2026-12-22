package main

import (
	"net/http"
	"strings"
	"testing"
)

// visit sends a GET with the given cookies and Accept-Language, without following redirects.
func visit(t *testing.T, target, acceptLanguage string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func TestRootChoosesLanguageByCookieThenBrowserThenRU(t *testing.T) {
	base, _, _ := startApp(t)
	for _, tc := range []struct {
		name, cookie, accept, want string
	}{
		{"nothing", "", "", "/ru/"},
		{"browser en", "", "en-US,en;q=0.9", "/en/"},
		{"browser best supported by q", "", "de, uz;q=0.5, en;q=0.4", "/uz/"},
		{"browser unsupported", "", "fr-FR, de;q=0.8", "/ru/"},
		{"q=0 is refused", "", "en;q=0, uz;q=0.1", "/uz/"},
		{"cookie beats browser", "uz", "en", "/uz/"},
		{"unknown cookie is ignored", "xx", "en", "/en/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cookies []*http.Cookie
			if tc.cookie != "" {
				cookies = append(cookies, &http.Cookie{Name: "lang", Value: tc.cookie})
			}
			res := visit(t, base+"/", tc.accept, cookies...)
			if res.StatusCode != http.StatusFound || res.Header.Get("Location") != tc.want {
				t.Fatalf("GET / = %d to %q, want 302 to %q", res.StatusCode, res.Header.Get("Location"), tc.want)
			}
		})
	}
}

func TestSwitcherRemembersLanguage(t *testing.T) {
	base, _, _ := startApp(t)
	_, page := send(t, "GET", base+"/ru/", nil, nil)
	if !strings.Contains(page, `href="/lang/uz"`) {
		t.Fatalf("no UZ link in the switcher:\n%s", page)
	}

	res := visit(t, base+"/lang/uz", "")
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/uz/" {
		t.Fatalf("GET /lang/uz = %d to %q, want 302 to /uz/", res.StatusCode, res.Header.Get("Location"))
	}
	var chosen *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "lang" {
			chosen = c
		}
	}
	if chosen == nil || chosen.Value != "uz" || chosen.MaxAge <= 0 || chosen.Path != "/" {
		t.Fatalf("lang cookie = %+v, want a lasting uz on /", chosen)
	}
	if res := visit(t, base+"/", "en", chosen); res.Header.Get("Location") != "/uz/" {
		t.Fatalf("GET / after choosing UZ goes to %q, want /uz/", res.Header.Get("Location"))
	}
	if res := visit(t, base+"/lang/de", ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /lang/de = %d, want 404", res.StatusCode)
	}
}

func TestLanguagePagesNeverRedirect(t *testing.T) {
	base, _, _ := startApp(t)
	for _, lang := range []string{"ru", "en", "uz"} {
		other := &http.Cookie{Name: "lang", Value: map[string]string{"ru": "en", "en": "uz", "uz": "ru"}[lang]}
		if res := visit(t, base+"/"+lang+"/", "de, "+other.Value, other); res.StatusCode != http.StatusOK {
			t.Errorf("GET /%s/ = %d, want 200", lang, res.StatusCode)
		}
	}
	if res := visit(t, base+"/de/", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("GET /de/ = %d, want 404", res.StatusCode)
	}
}

func TestFontsAndPortraitReachTheBrowser(t *testing.T) {
	base, _ := ownerApp(t)
	for path, want := range map[string]string{"/fonts/sofia.ttf": "font/ttf", "/fonts/golos.ttf": "font/ttf", "/portrait.webp": "image/webp"} {
		res, _ := send(t, "GET", base+path, nil, nil)
		if got := res.Header.Get("Content-Type"); res.StatusCode != http.StatusOK || got != want {
			t.Errorf("GET %s = %d %q, want 200 %q", path, res.StatusCode, got, want)
		}
	}
	for _, page := range []string{"/ru/", "/admin/login"} {
		if _, body := send(t, "GET", base+page, nil, nil); !strings.Contains(body, "src:url(/fonts/golos.ttf)") {
			t.Errorf("%s does not load the fonts", page)
		}
	}
}
