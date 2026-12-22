package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type hero struct{ name, title, subtitle string }

var heroes = map[string]hero{
	"ru": {"Амир Юсупов", "Автоматизирую всё, что повторяется дважды", "Руковожу IT-проектами и командами поддержки"},
	"en": {"Amir Yusupov", "I automate everything that happens twice", "I lead IT projects and support teams"},
	"uz": {"Amir Yusupov", "Ikki marta takrorlanadigan hamma narsani avtomatlaştiraman", "IT loyihalar va qöllab-quvvatlaş jamoalariga rahbarlik qilaman"},
}

// editor logs the owner in and returns the session and the CSRF token for changing requests.
func editor(t *testing.T, base string) (*http.Cookie, string) {
	t.Helper()
	session := loginOK(t, base)
	_, page := send(t, "GET", base+"/admin/", session, nil)
	m := csrfField.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no CSRF token on the admin page:\n%s", page)
	}
	return session, m[1]
}

func saveHero(t *testing.T, base string, session *http.Cookie, csrf, lang string, h hero) {
	t.Helper()
	res, body := send(t, "POST", base+"/admin/hero/"+lang, session, url.Values{
		"csrf": {csrf}, "name": {h.name}, "title": {h.title}, "subtitle": {h.subtitle}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save hero %s = %d, want 303:\n%s", lang, res.StatusCode, body)
	}
}

func publishHero(t *testing.T, base string, session *http.Cookie, csrf string) int {
	t.Helper()
	res, _ := send(t, "POST", base+"/admin/hero/publish", session, url.Values{"csrf": {csrf}, "lang": {"ru"}})
	return res.StatusCode
}

func homeHTML(t *testing.T, base, lang string) string {
	t.Helper()
	res, body := send(t, "GET", base+"/"+lang+"/", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /%s/ = %d, want 200", lang, res.StatusCode)
	}
	return body
}

func TestHeroPublishesOnlyWithRUENandUZ(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)

	saveHero(t, base, session, csrf, "ru", heroes["ru"])
	saveHero(t, base, session, csrf, "en", heroes["en"])
	if got := publishHero(t, base, session, csrf); got != http.StatusUnprocessableEntity {
		t.Fatalf("publish without UZ = %d, want 422", got)
	}
	incomplete := heroes["uz"]
	incomplete.subtitle = "  "
	saveHero(t, base, session, csrf, "uz", incomplete)
	if got := publishHero(t, base, session, csrf); got != http.StatusUnprocessableEntity {
		t.Fatalf("publish with an empty UZ subtitle = %d, want 422", got)
	}
	if strings.Contains(homeHTML(t, base, "ru"), heroes["ru"].title) {
		t.Fatal("an unpublished Hero is on the site")
	}

	saveHero(t, base, session, csrf, "uz", heroes["uz"])
	if got := publishHero(t, base, session, csrf); got != http.StatusSeeOther {
		t.Fatalf("publish with all three = %d, want 303", got)
	}
	buttons := map[string][]string{
		"ru": {"Связаться", "Резюме PDF"},
		"en": {"Contact", "Résumé PDF"},
		"uz": {"Boğlanish", "Rezyume PDF"},
	}
	for lang, h := range heroes {
		page := homeHTML(t, base, lang) // server-rendered HTML, no JavaScript involved
		for _, want := range append([]string{h.name, h.title, h.subtitle, `class="portrait"`}, buttons[lang]...) {
			if !strings.Contains(page, want) {
				t.Errorf("/%s/ lacks %q", lang, want)
			}
		}
	}
}

func TestHeroEditStaysDraftUntilPublished(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	for lang, h := range heroes {
		saveHero(t, base, session, csrf, lang, h)
	}
	publishHero(t, base, session, csrf)

	edited := heroes["ru"]
	edited.title = "Новый заголовок Героя"
	saveHero(t, base, session, csrf, "ru", edited)
	if _, page := send(t, "GET", base+"/admin/hero/ru", session, nil); !strings.Contains(page, "На сайте, есть неопубликованная правка.") {
		t.Error("RU editor does not say the edit is unpublished")
	}
	if page := homeHTML(t, base, "ru"); !strings.Contains(page, heroes["ru"].title) || strings.Contains(page, edited.title) {
		t.Fatal("the site shows the draft instead of the published Hero")
	}
	if got := publishHero(t, base, session, csrf); got != http.StatusSeeOther {
		t.Fatalf("publish = %d, want 303", got)
	}
	if page := homeHTML(t, base, "ru"); !strings.Contains(page, edited.title) {
		t.Fatal("the published edit is not on the site")
	}
}

func TestHeroEditorShowsRUWhileEditingENandUZ(t *testing.T) {
	base, _ := ownerApp(t)
	if res, _ := send(t, "GET", base+"/admin/hero/en", nil, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("editor without login = %d, want 303 to login", res.StatusCode)
	}
	session, csrf := editor(t, base)
	saveHero(t, base, session, csrf, "ru", heroes["ru"])
	saveHero(t, base, session, csrf, "en", heroes["en"])
	for _, lang := range []string{"en", "uz"} {
		_, page := send(t, "GET", base+"/admin/hero/"+lang, session, nil)
		if !strings.Contains(page, heroes["ru"].subtitle) {
			t.Errorf("%s editor does not show the RU text", lang)
		}
	}
	_, page := send(t, "GET", base+"/admin/hero/en", session, nil)
	if !strings.Contains(page, `value="`+heroes["en"].title+`"`) {
		t.Error("EN editor does not show the saved EN draft")
	}
	if !strings.Contains(page, "Черновик, ещё не на сайте.") {
		t.Error("EN editor does not say the draft is not on the site")
	}
	_, page = send(t, "GET", base+"/admin/hero/uz", session, nil)
	if !strings.Contains(page, "Ещё нет текста.") {
		t.Error("UZ editor does not say there is no text yet")
	}
	if res, _ := send(t, "GET", base+"/admin/hero/de", session, nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("editor for an unknown language = %d, want 404", res.StatusCode)
	}
}

func TestUzbekTextIsStoredAndServedInNFC(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	saveHero(t, base, session, csrf, "ru", heroes["ru"])
	saveHero(t, base, session, csrf, "en", heroes["en"])
	// Letters typed as base + combining mark, and the tutuq typed as ASCII ' and U+2019.
	saveHero(t, base, session, csrf, "uz", hero{
		name:     "O\u0308zbek G\u0306olib",
		title:    "S\u0327ahar C\u0327iroqlari",
		subtitle: "san'at va ma\u2019lumot, \u2018kitob\u2019",
	})
	if got := publishHero(t, base, session, csrf); got != http.StatusSeeOther {
		t.Fatalf("publish = %d, want 303", got)
	}
	page := homeHTML(t, base, "uz")
	for _, want := range []string{"Özbek Ğolib", "Şahar Çiroqlari", "sanʼat va maʼlumot, \u2018kitob\u2019"} { // quotes stay quotes
		if !strings.Contains(page, want) {
			t.Errorf("/uz/ lacks NFC %q", want)
		}
	}
	for _, bad := range []string{"\u0308", "\u0306", "\u0327", "san'at", "san&#39;at", "ma\u2019lumot"} {
		if strings.Contains(page, bad) {
			t.Errorf("/uz/ still has %q", bad)
		}
	}
	if _, page := send(t, "GET", base+"/admin/hero/uz", session, nil); !strings.Contains(page, "Özbek Ğolib") {
		t.Error("the UZ draft is not stored in NFC")
	}
}
