package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// publishedHero saves and publishes the Hero on all three languages.
func publishedHero(t *testing.T, base string) (*http.Cookie, string) {
	t.Helper()
	session, csrf := editor(t, base)
	for lang, h := range heroes {
		saveHero(t, base, session, csrf, lang, h)
	}
	if got := publishHero(t, base, session, csrf); got != http.StatusSeeOther {
		t.Fatalf("publish = %d, want 303", got)
	}
	return session, csrf
}

// reviewAction finds the queue's publish or reject form for a Hero Translation and returns its action.
func reviewAction(t *testing.T, base string, session *http.Cookie, lang, action string) string {
	t.Helper()
	_, page := send(t, "GET", base+"/admin/review", session, nil)
	m := regexp.MustCompile(`/admin/review/hero/` + lang + `/\d+/` + action).FindString(page)
	if m == "" {
		t.Fatalf("no %s button for hero %s in the queue:\n%s", action, lang, page)
	}
	return m
}

// post sends a form with only the CSRF token, as the queue and history buttons do.
func post(t *testing.T, base, action string, session *http.Cookie, csrf string) (*http.Response, string) {
	t.Helper()
	return send(t, "POST", base+action, session, map[string][]string{"csrf": {csrf}})
}

func TestQueueShowsOnSiteNextToDraftAndPublishes(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	edited := heroes["ru"]
	edited.title = "Новый заголовок Героя"
	saveHero(t, base, session, csrf, "ru", edited)

	_, page := send(t, "GET", base+"/admin/review", session, nil)
	for _, want := range []string{"Сейчас на сайте", "Станет", heroes["ru"].title, edited.title, "Опубликовать", "Править", "Отклонить", `href="/admin/hero/ru"`} {
		if !strings.Contains(page, want) {
			t.Errorf("queue lacks %q", want)
		}
	}
	if !strings.Contains(homeHTML(t, base, "ru"), heroes["ru"].title) {
		t.Fatal("the edit reached the site before publishing")
	}

	if res, _ := post(t, base, reviewAction(t, base, session, "ru", "publish"), session, csrf); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("publish from the queue = %d, want 303", res.StatusCode)
	}
	if page := homeHTML(t, base, "ru"); !strings.Contains(page, edited.title) {
		t.Fatal("publishing from the queue did not change the site")
	}
	if _, page := send(t, "GET", base+"/admin/review", session, nil); strings.Contains(page, edited.title) {
		t.Error("the published draft is still in the queue")
	}
}

func TestQueueRejectsDraftAndSiteStays(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	edited := heroes["en"]
	edited.title = "A rejected title"
	saveHero(t, base, session, csrf, "en", edited)

	if res, _ := post(t, base, reviewAction(t, base, session, "en", "reject"), session, csrf); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("reject = %d, want 303", res.StatusCode)
	}
	if page := homeHTML(t, base, "en"); !strings.Contains(page, heroes["en"].title) || strings.Contains(page, edited.title) {
		t.Fatal("rejecting changed the site")
	}
	_, page := send(t, "GET", base+"/admin/hero/en", session, nil)
	if !strings.Contains(page, "На сайте.") || !strings.Contains(page, `value="`+heroes["en"].title+`"`) {
		t.Error("after rejecting, the editor does not show the published text")
	}
	if _, page := send(t, "GET", base+"/admin/review", session, nil); strings.Contains(page, edited.title) {
		t.Error("the rejected draft is still in the queue")
	}
}

func TestQueueRefusesDraftChangedMeanwhile(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	first := heroes["ru"]
	first.title = "Первая правка"
	saveHero(t, base, session, csrf, "ru", first)
	seen := reviewAction(t, base, session, "ru", "publish")
	second := heroes["ru"]
	second.title = "Вторая правка, не проверена"
	saveHero(t, base, session, csrf, "ru", second)

	if res, _ := post(t, base, seen, session, csrf); res.StatusCode != http.StatusConflict {
		t.Fatalf("publishing a draft that changed since = %d, want 409", res.StatusCode)
	}
	if page := homeHTML(t, base, "ru"); strings.Contains(page, second.title) {
		t.Fatal("an unreviewed draft reached the site")
	}
}

func TestQueueShowsSourceRUForNewTranslation(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	saveHero(t, base, session, csrf, "ru", heroes["ru"])
	saveHero(t, base, session, csrf, "en", heroes["en"])

	_, page := send(t, "GET", base+"/admin/review", session, nil)
	_, en, found := strings.Cut(page, "Герой — EN")
	if !found || !strings.Contains(en, "исходный RU") || !strings.Contains(en, heroes["ru"].subtitle) || !strings.Contains(en, heroes["en"].subtitle) {
		t.Errorf("a new EN Translation does not show the source RU next to it:\n%s", page)
	}
	// The Hero first goes on the site in all three languages at once, from the editor.
	if res, _ := post(t, base, reviewAction(t, base, session, "en", "publish"), session, csrf); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("publishing one language of an unpublished Hero = %d, want 422", res.StatusCode)
	}
	if strings.Contains(homeHTML(t, base, "en"), heroes["en"].title) {
		t.Fatal("one language of the Hero went on the site alone")
	}
}

func TestRestoringOldVersionMakesDraftWithItsText(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	second := heroes["ru"]
	second.title = "Второй заголовок"
	saveHero(t, base, session, csrf, "ru", second)
	if got := publishHero(t, base, session, csrf); got != http.StatusSeeOther {
		t.Fatalf("publish = %d, want 303", got)
	}

	_, page := send(t, "GET", base+"/admin/hero/ru", session, nil)
	restores := regexp.MustCompile(`/admin/hero/ru/versions/\d+/restore`).FindAllString(page, -1)
	if len(restores) != 2 {
		t.Fatalf("history has %d versions with «Вернуть», want 2:\n%s", len(restores), page)
	}
	oldest := restores[len(restores)-1] // the history lists the newest first
	if res, _ := post(t, base, oldest, session, csrf); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("restore = %d, want 303", res.StatusCode)
	}
	_, page = send(t, "GET", base+"/admin/hero/ru", session, nil)
	if !strings.Contains(page, `value="`+heroes["ru"].title+`"`) || !strings.Contains(page, "На сайте, есть неопубликованная правка.") {
		t.Error("restoring did not make a draft with the old text")
	}
	if n := len(regexp.MustCompile(`/admin/hero/ru/versions/\d+/restore`).FindAllString(page, -1)); n != 3 {
		t.Errorf("history has %d versions after restoring, want 3: the copy is added, nothing is overwritten", n)
	}
	if !strings.Contains(homeHTML(t, base, "ru"), second.title) {
		t.Fatal("restoring changed the site before publishing")
	}
}

func TestPreviewShowsDraftInSiteDesignWithNoindex(t *testing.T) {
	base, _ := ownerApp(t)
	if res, _ := send(t, "GET", base+"/admin/hero/ru/preview", nil, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("preview without login = %d, want 303 to login", res.StatusCode)
	}
	session, csrf := publishedHero(t, base)
	edited := heroes["uz"]
	edited.title = "Yangi sarlavha"
	saveHero(t, base, session, csrf, "uz", edited)

	res, page := send(t, "GET", base+"/admin/hero/uz/preview", session, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("preview = %d, want 200", res.StatusCode)
	}
	for _, want := range []string{edited.title, `class="portrait"`, "Rezyume PDF", `<html lang="uz">`, `<meta name="robots" content="noindex">`} {
		if !strings.Contains(page, want) {
			t.Errorf("preview lacks %q", want)
		}
	}
	if strings.Contains(homeHTML(t, base, "uz"), "noindex") {
		t.Error("the public page carries noindex")
	}
}
