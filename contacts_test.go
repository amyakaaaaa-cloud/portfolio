package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var contactTexts = map[string]string{
	"ru": "Напишите, что у вас повторяется.",
	"en": "Tell me what repeats in your work.",
	"uz": "Ishingizda nima takrorlanişini yozing.",
}

// publishContacts saves the Contacts on RU, EN and UZ and publishes them.
func publishContacts(t *testing.T, base string, session *http.Cookie, csrf string) {
	t.Helper()
	for lang, text := range contactTexts {
		res, body := send(t, "POST", base+"/admin/contacts/"+lang, session, url.Values{"csrf": {csrf}, "text": {text},
			"telegram": {"https://t.me/amiryusupov"}, "email": {"hi@amiryusupov.uz"}, "phone": {"+998 90 123-45-67"},
			"linkedin": {"https://hh.uz/resume/123"}, "github": {"github.com/amiryusupov"}}) // typed without https://
		if res.StatusCode != http.StatusSeeOther {
			t.Fatalf("save contacts %s = %d, want 303:\n%s", lang, res.StatusCode, body)
		}
	}
	if got := postForm(t, base, session, csrf, "/admin/contacts/publish", nil); got != http.StatusSeeOther {
		t.Fatalf("publish contacts = %d, want 303", got)
	}
}

// publishHeroAndContacts puts the Hero and the Contacts on the site.
func publishHeroAndContacts(t *testing.T, base string, session *http.Cookie, csrf string) {
	t.Helper()
	for lang, h := range heroes {
		saveHero(t, base, session, csrf, lang, h)
	}
	publishHero(t, base, session, csrf)
	publishContacts(t, base, session, csrf)
}

func TestContactsShowOnHomeInThreeLanguages(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	if strings.Contains(homeHTML(t, base, "ru"), `id="contacts"`) {
		t.Fatal("unpublished Contacts are on the site")
	}
	publishContacts(t, base, session, csrf)

	headings := map[string]string{"ru": "Контакты", "en": "Contacts", "uz": "Kontaktlar"}
	for lang, text := range contactTexts {
		page := homeHTML(t, base, lang)
		for _, want := range []string{`id="contacts"`, headings[lang], text, `href="https://t.me/amiryusupov"`,
			`href="mailto:hi@amiryusupov.uz"`, `href="tel:&#43;998901234567"`, "&#43;998 90 123-45-67", // html/template writes + as &#43;
			`href="https://hh.uz/resume/123"`, ">hh<", `href="https://github.com/amiryusupov"`} {
			if !strings.Contains(page, want) {
				t.Errorf("/%s/ lacks %q", lang, want)
			}
		}
	}
}

func TestPlashkaShowsInHeroAndContactsOnlyWhenOn(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)

	plashkas := map[string]string{"ru": "Открыт к предложениям", "en": "Open to offers", "uz": "Takliflarga oçiq"}
	count := func(want int) {
		t.Helper()
		for lang, plashka := range plashkas {
			if got := strings.Count(homeHTML(t, base, lang), plashka); got != want {
				t.Errorf("/%s/ shows the Плашка %d times, want %d", lang, got, want)
			}
		}
	}
	count(0)
	if got := postForm(t, base, session, csrf, "/admin/offers", url.Values{"open": {"1"}}); got != http.StatusSeeOther {
		t.Fatalf("turn the Плашка on = %d, want 303", got)
	}
	if _, page := send(t, "GET", base+"/admin/", session, nil); !strings.Contains(page, `role="switch" aria-checked="true"`) {
		t.Error("the admin does not show the Плашка as on")
	}
	count(2) // the Hero and the Contacts
	if got := postForm(t, base, session, csrf, "/admin/offers", nil); got != http.StatusSeeOther {
		t.Fatalf("turn the Плашка off = %d, want 303", got)
	}
	count(0)
	if res, _ := send(t, "POST", base+"/admin/offers", session, url.Values{"open": {"1"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("Плашка change without CSRF = %d, want 403", res.StatusCode)
	}
}

var anchorMenu = regexp.MustCompile(`<nav class="menu"[^>]*>(.*?)</nav>`)

func TestAnchorMenuLeadsToHomeSections(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)

	page := homeHTML(t, base, "en")
	m := anchorMenu.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no anchor menu on the Home page:\n%s", page)
	}
	if !strings.Contains(m[1], `href="#contacts"`) {
		t.Errorf("the menu does not lead to the Contacts: %s", m[1])
	}
	if strings.Contains(m[1], `href="#principles"`) {
		t.Error("the menu leads to Principles, which are not published")
	}
	for _, href := range regexp.MustCompile(`href="#([a-z]+)"`).FindAllStringSubmatch(m[1], -1) {
		if !strings.Contains(page, `id="`+href[1]+`"`) {
			t.Errorf("the menu leads to #%s, which is not on the page", href[1])
		}
	}
}

func TestThemeFollowsSystemUntilChosen(t *testing.T) {
	base, _ := ownerApp(t)
	page := homeHTML(t, base, "ru")
	// The server never fixes a theme: the system one applies until the switcher stores a choice in the browser.
	if !strings.Contains(page, `<button id="theme"`) {
		t.Error("/ru/ has no theme switcher")
	}
	if strings.Contains(page, `<html lang="ru" data-theme`) {
		t.Error("the server fixes a theme instead of following the system")
	}
}
