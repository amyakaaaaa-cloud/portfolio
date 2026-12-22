package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// addRecord adds an Experience record and returns its entry, "exp-<id>".
func addRecord(t *testing.T, base string, session *http.Cookie, csrf string) string {
	t.Helper()
	res, body := send(t, "POST", base+"/admin/experience", session, url.Values{"csrf": {csrf}})
	entry, ok := strings.CutPrefix(res.Header.Get("Location"), "/admin/")
	entry, _, _ = strings.Cut(entry, "/")
	if res.StatusCode != http.StatusSeeOther || !ok {
		t.Fatalf("add record = %d %q, want 303 to its editor:\n%s", res.StatusCode, res.Header.Get("Location"), body)
	}
	return entry
}

// writeRecord saves the record's text in the given languages; the title is name plus the language.
func writeRecord(t *testing.T, base string, session *http.Cookie, csrf, entry, name string, langs ...string) {
	t.Helper()
	for _, lang := range langs {
		res, body := send(t, "POST", base+"/admin/"+entry+"/"+lang, session, url.Values{
			"csrf": {csrf}, "when": {"2020"}, "title": {name + " " + lang}, "text": {"Одна строка."}})
		if res.StatusCode != http.StatusSeeOther {
			t.Fatalf("save %s %s = %d, want 303:\n%s", entry, lang, res.StatusCode, body)
		}
	}
}

func postForm(t *testing.T, base string, session *http.Cookie, csrf, path string, form url.Values) int {
	t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", csrf)
	res, _ := send(t, "POST", base+path, session, form)
	return res.StatusCode
}

// recordID is the id part of "exp-<id>".
func recordID(entry string) string { return strings.TrimPrefix(entry, "exp-") }

func TestPathShowsMarkedRecordsInTheOwnersOrder(t *testing.T) {
	base, _ := ownerApp(t)
	if res, _ := send(t, "GET", base+"/admin/experience", nil, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("Experience without login = %d, want 303 to login", res.StatusCode)
	}
	session, csrf := editor(t, base)

	first, hidden, last := addRecord(t, base, session, csrf), addRecord(t, base, session, csrf), addRecord(t, base, session, csrf)
	for entry, name := range map[string]string{first: "Первая команда", hidden: "Стажировка", last: "Своя экосистема"} {
		writeRecord(t, base, session, csrf, entry, name, "ru", "en", "uz")
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil); got != http.StatusSeeOther {
			t.Fatalf("publish %s = %d, want 303", entry, got)
		}
	}
	for _, entry := range []string{first, last} {
		if got := postForm(t, base, session, csrf, "/admin/experience/"+recordID(entry)+"/path", url.Values{"in_path": {"1"}}); got != http.StatusSeeOther {
			t.Fatalf("mark %s for the Path = %d, want 303", entry, got)
		}
	}

	page := homeHTML(t, base, "ru")
	if strings.Contains(page, "Стажировка ru") {
		t.Error("a record without «показывать в Пути» is in the Path")
	}
	if a, b := strings.Index(page, "Первая команда ru"), strings.Index(page, "Своя экосистема ru"); a < 0 || b < a {
		t.Fatalf("Path does not show the marked records in order (%d, %d):\n%s", a, b, page)
	}
	if !strings.Contains(homeHTML(t, base, "uz"), "Своя экосистема uz") {
		t.Error("the UZ Home page does not show the UZ text of the Path")
	}

	// last is third in the list, behind hidden; two steps up put it first.
	for range 2 {
		if got := postForm(t, base, session, csrf, "/admin/experience/"+recordID(last)+"/up", nil); got != http.StatusSeeOther {
			t.Fatalf("move up = %d, want 303", got)
		}
	}
	page = homeHTML(t, base, "ru")
	if a, b := strings.Index(page, "Своя экосистема ru"), strings.Index(page, "Первая команда ru"); a < 0 || b < a {
		t.Fatalf("the arrows did not change the order on the Home page (%d, %d):\n%s", a, b, page)
	}
	if got := postForm(t, base, session, csrf, "/admin/experience/"+recordID(last)+"/up", nil); got != http.StatusSeeOther {
		t.Fatalf("move up at the top = %d, want 303 and no change", got)
	}

	if got := postForm(t, base, session, csrf, "/admin/experience/"+recordID(first)+"/path", nil); got != http.StatusSeeOther {
		t.Fatalf("unmark = %d, want 303", got)
	}
	if strings.Contains(homeHTML(t, base, "ru"), "Первая команда ru") {
		t.Error("an unmarked record stays in the Path")
	}
	if got := postForm(t, base, session, csrf, "/admin/experience/999999/up", nil); got != http.StatusNotFound {
		t.Errorf("move a missing record = %d, want 404", got)
	}
	if got := postForm(t, base, session, csrf, "/admin/exp-999999/ru", url.Values{"when": {"1"}, "title": {"x"}, "text": {"x"}}); got != http.StatusNotFound {
		t.Errorf("draft for a missing record = %d, want 404", got)
	}
}

func TestPathRecordPublishesOnlyWithAllThreeLanguages(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addRecord(t, base, session, csrf)
	postForm(t, base, session, csrf, "/admin/experience/"+recordID(entry)+"/path", url.Values{"in_path": {"1"}})
	writeRecord(t, base, session, csrf, entry, "Запуск TonyOS", "ru", "en")
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/publish", url.Values{"lang": {"ru"}}); got != http.StatusUnprocessableEntity {
		t.Fatalf("publish without UZ = %d, want 422", got)
	}
	if strings.Contains(homeHTML(t, base, "ru"), "Запуск TonyOS ru") {
		t.Fatal("a record published without UZ is on the site")
	}
}

func TestPrinciplesOnHomeInThreeLanguages(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	save := func(lang string) {
		form := url.Values{}
		for _, n := range []string{"1", "2", "3"} {
			form.Set("title"+n, "Принцип "+n+" "+lang)
			form.Set("text"+n, "Пояснение "+n)
		}
		if got := postForm(t, base, session, csrf, "/admin/principles/"+lang, form); got != http.StatusSeeOther {
			t.Fatalf("save principles %s = %d, want 303", lang, got)
		}
	}
	save("ru")
	save("en")
	if got := postForm(t, base, session, csrf, "/admin/principles/publish", nil); got != http.StatusUnprocessableEntity {
		t.Fatalf("publish Principles without UZ = %d, want 422", got)
	}
	save("uz")
	if got := postForm(t, base, session, csrf, "/admin/principles/publish", nil); got != http.StatusSeeOther {
		t.Fatalf("publish Principles = %d, want 303", got)
	}
	for _, lang := range langs {
		page := homeHTML(t, base, lang)
		for _, n := range []string{"1", "2", "3"} {
			if !strings.Contains(page, "Принцип "+n+" "+lang) {
				t.Errorf("%s Home page has no principle %s", lang, n)
			}
		}
	}
}

func TestHomeTurnsAnimationOffForReducedMotion(t *testing.T) {
	base, _ := ownerApp(t)
	page := homeHTML(t, base, "ru")
	_, rule, ok := strings.Cut(page, "@media (prefers-reduced-motion:reduce)")
	if !ok || !strings.Contains(rule, "animation:none") || !strings.Contains(rule, "scroll-behavior:auto") {
		t.Fatal("the Home page does not turn animation off under prefers-reduced-motion")
	}
}

func TestExperienceID(t *testing.T) {
	for entry, want := range map[string]bool{"exp-1": true, "exp-42": true, "exp-0": false, "exp-01": false, "exp-": false, "exp--1": false, "exp-1x": false, "hero": false} {
		if _, got := experienceID(entry); got != want {
			t.Errorf("experienceID(%q) = %v, want %v", entry, got, want)
		}
	}
}
