package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// wantStatuses fails unless the list page shows the entry's languages with these statuses, "нет" and so on.
func wantStatuses(t *testing.T, base string, session *http.Cookie, list, entry, ru, en, uz string) {
	t.Helper()
	_, body := send(t, "GET", base+"/admin/"+list, session, nil)
	for lang, want := range map[string]string{"ru": ru, "en": en, "uz": uz} {
		if link := `<a href="/admin/` + entry + `/` + lang + `">` + strings.ToUpper(lang) + `: ` + want + `</a>`; !strings.Contains(body, link) {
			t.Errorf("/admin/%s lacks %s:\n%s", list, link, body)
		}
	}
}

// chip returns the number of drafts on the «Проверить» chip of the admin's main screen.
func chip(t *testing.T, base string, session *http.Cookie) string {
	t.Helper()
	_, body := send(t, "GET", base+"/admin/", session, nil)
	return first(regexp.MustCompile(`href="/admin/review" aria-label="Проверить, (\d+) `), body)
}

func TestListShowsFiveStatusesOfEachLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "five")
	want := func(ru, en, uz string) {
		t.Helper()
		wantStatuses(t, base, session, "works", entry, ru, en, uz)
	}
	unpublish := func(lang string) {
		t.Helper()
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/unpublish", url.Values{"lang": {lang}}); got != http.StatusSeeOther {
			t.Fatalf("unpublish %s = %d, want 303", lang, got)
		}
	}
	want("нет", "нет", "нет")

	writeWork(t, base, session, csrf, entry, "ru", "Пять")
	writeWork(t, base, session, csrf, entry, "en", "Five")
	want("черновик", "черновик", "нет")
	publishWork(t, base, session, csrf, entry, "ru")
	publishWork(t, base, session, csrf, entry, "en")
	writeWork(t, base, session, csrf, entry, "en", "Five, edited")
	want("на сайте", "есть правка", "нет")

	unpublish("ru")
	unpublish("ru") // a second click changes nothing
	want("снят", "есть правка", "нет")
	unpublish("en") // the edit was never on the site, so it is still a draft
	want("снят", "черновик", "нет")

	writeWork(t, base, session, csrf, entry, "ru", "Пять, заново")
	want("черновик", "черновик", "нет")
	publishWork(t, base, session, csrf, entry, "ru")
	want("на сайте", "черновик", "нет")
}

func TestWithdrawnTextIsNoDraftAndSurvivesReject(t *testing.T) {
	base, key := agentApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "withdrawn")
	writeWork(t, base, session, csrf, entry, "ru", "Снятый текст")
	publishWork(t, base, session, csrf, entry, "ru")
	postForm(t, base, session, csrf, "/admin/"+entry+"/unpublish", url.Values{"lang": {"ru"}})

	if _, queue := send(t, "GET", base+"/admin/review", session, nil); strings.Contains(queue, "Снятый текст") {
		t.Error("the text the owner took off the site waits in the queue")
	}
	if _, body := api(t, "GET", base+"/api/agent/"+entry+"/ru", key, nil); !strings.Contains(body, "Снятый текст") {
		t.Errorf("the agent cannot read the withdrawn text:\n%s", body)
	}

	writeWork(t, base, session, csrf, entry, "ru", "Новая правка")
	_, queue := send(t, "GET", base+"/admin/review", session, nil)
	reject := regexp.MustCompile(`/admin/review/` + entry + `/ru/\d+/reject`).FindString(queue)
	if reject == "" {
		t.Fatalf("a new draft over the withdrawn text is not in the queue:\n%s", queue)
	}
	post(t, base, reject, session, csrf)
	wantStatuses(t, base, session, "works", entry, "снят", "нет", "нет")
	if _, body := send(t, "GET", base+"/admin/"+entry+"/ru", session, nil); !strings.Contains(body, `value="Снятый текст"`) {
		t.Error("rejecting the new draft lost the withdrawn text")
	}
	// Deleting still works with a withdrawn version in the record.
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(entry)+"/delete", url.Values{"confirm": {"1"}}); got != http.StatusSeeOther {
		t.Errorf("delete the record = %d, want 303", got)
	}
}

func TestEveryListShowsStatuses(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	exp, skill := addRecord(t, base, session, csrf), addSkill(t, base, session, csrf)
	note := addNote(t, base, session, csrf, "listed", "2026-12-01", "a, b, c")
	writeRecord(t, base, session, csrf, exp, "Работа", "ru")
	writeSkill(t, base, session, csrf, skill, "Навык", "ru")
	publishNote(t, base, session, csrf, note, "ru", "Заметка", "Текст")

	wantStatuses(t, base, session, "experience", exp, "черновик", "нет", "нет")
	wantStatuses(t, base, session, "skills", skill, "черновик", "нет", "нет")
	wantStatuses(t, base, session, "notes", note, "на сайте", "нет", "нет")
	// The Hero, Principles and Contacts have no list: their editor shows every language.
	saveHero(t, base, session, csrf, "en", heroes["en"])
	_, body := send(t, "GET", base+"/admin/hero/ru", session, nil)
	for _, want := range []string{`<a href="/admin/hero/ru" aria-current="page">RU: нет</a>`, `<a href="/admin/hero/en">EN: черновик</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("the Hero editor lacks %s", want)
		}
	}
}

func TestMainScreenCountsDraftsAndMarksTheirSections(t *testing.T) {
	base, key := agentApp(t)
	session, csrf := editor(t, base)
	if got := chip(t, base, session); got != "0" {
		t.Errorf("the chip of an empty site shows %q drafts, want 0", got)
	}
	kase := addWork(t, base, session, csrf, "case", "counted")
	writeWork(t, base, session, csrf, kase, "ru", "Кейс на карте")
	writeWork(t, base, session, csrf, kase, "en", "Case on the map")
	addWork(t, base, session, csrf, "project", "no-drafts")
	if res, _ := api(t, "PUT", base+"/api/agent/hero/uz", key, heroFields(heroes["uz"])); res.StatusCode != http.StatusNoContent {
		t.Fatalf("agent draft = %d, want 204", res.StatusCode)
	}
	if got := chip(t, base, session); got != "3" {
		t.Errorf("the chip shows %q drafts, want 3: two of the owner and one of the agent", got)
	}

	_, body := send(t, "GET", base+"/admin/", session, nil)
	for section, label := range map[string]string{"/admin/works": "Кейсы, 2 черновика",
		"/admin/hero/ru": "Герой, 1 черновик", "/admin/experience": "Путь и Опыт, 0 записей", "/admin/notes": "Заметки, 0 записей",
		"/admin/principles/ru": "Принципы, 1 запись", "/admin/skills": "Навыки, 0 записей", "/admin/contacts/ru": "Контакты, 1 запись",
		"/admin/stats": "Статистика, 3 ссылки"} {
		// Once in the wide drawing, once in the phone one.
		if got := strings.Count(body, `href="`+section+`" aria-label="`+label+`"`); got != 2 {
			t.Errorf("the map has %d links %s «%s», want 2", got, section, label)
		}
	}
	if got := strings.Count(body, `class="wire hot"`); got != 4 {
		t.Errorf("the two drawings have %d red lines, want 4: to the Cases and to the Hero in each", got)
	}
	inOrder(t, body, `id="drafts"`, "Case on the map", `id="map"`, `id="published"`) // the phone's order

	publishWork(t, base, session, csrf, kase, "ru")
	if got := chip(t, base, session); got != "2" {
		t.Errorf("after a publish the chip shows %q drafts, want 2", got)
	}
}

func TestMainScreenCountsPublishedPerLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	kase := addWork(t, base, session, csrf, "case", "ru-only")
	writeWork(t, base, session, csrf, kase, "ru", "Только RU")
	writeWork(t, base, session, csrf, kase, "en", "A draft")
	publishWork(t, base, session, csrf, kase, "ru")
	want := func(ru, en, uz string) {
		t.Helper()
		_, body := send(t, "GET", base+"/admin/", session, nil)
		for lang, n := range map[string]string{"RU": ru, "EN": en, "UZ": uz} {
			// The Hero, Principles, Contacts and the Case.
			if text := `<span>` + lang + `</span> <span>` + n + ` из 4</span>`; !strings.Contains(body, text) {
				t.Errorf("the main screen lacks %s", text)
			}
		}
	}
	want("2", "1", "1")
	saveHero(t, base, session, csrf, "ru", heroes["en"]) // an edit leaves the published text on the site
	want("2", "1", "1")
	postForm(t, base, session, csrf, "/admin/"+kase+"/unpublish", url.Values{"lang": {"ru"}})
	want("1", "1", "1")
}

func TestMainScreenLeadsToSiteAndStatistics(t *testing.T) {
	base, _ := ownerApp(t)
	session, _ := editor(t, base)
	if _, body := send(t, "GET", base+"/admin/", session, nil); !strings.Contains(body, `<a class="btn" href="/">Открыть сайт</a>`) {
		t.Error("no «Открыть сайт» on the main screen")
	}
	_, body := send(t, "GET", base+"/admin/stats", session, nil)
	for _, href := range []string{"https://stats.amiryusupov.uz/", "https://search.google.com/search-console", "https://webmaster.yandex.ru/"} {
		if !strings.Contains(body, `href="`+href+`"`) {
			t.Errorf("«Статистика» lacks %s", href)
		}
	}
	if res, _ := send(t, "GET", base+"/admin/stats", nil, nil); res.StatusCode != http.StatusSeeOther {
		t.Errorf("«Статистика» without login = %d, want 303 to the login page", res.StatusCode)
	}
}
