package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// addWork adds a Case or Project with the address slug and returns its entry, "<kind>-<id>".
func addWork(t *testing.T, base string, session *http.Cookie, csrf, kind, slug string) string {
	t.Helper()
	res, body := send(t, "POST", base+"/admin/works", session, url.Values{"csrf": {csrf}, "kind": {kind}, "slug": {slug}})
	entry, ok := strings.CutPrefix(res.Header.Get("Location"), "/admin/")
	entry, _, _ = strings.Cut(entry, "/")
	if res.StatusCode != http.StatusSeeOther || !ok {
		t.Fatalf("add %s = %d %q, want 303 to its editor:\n%s", kind, res.StatusCode, res.Header.Get("Location"), body)
	}
	return entry
}

// writeWork saves every field of the entry in lang; the title is title, the other fields name themselves; pictures are optional.
func writeWork(t *testing.T, base string, session *http.Cookie, csrf, entry, lang, title string, pictures ...string) {
	t.Helper()
	form := url.Values{"csrf": {csrf}, "title": {title}, "images": pictures}
	for _, name := range []string{"role", "years", "stack", "status", "summary", "task", "actions", "result", "why", "features", "design"} {
		form.Set(name, name+" "+lang)
	}
	res, body := send(t, "POST", base+"/admin/"+entry+"/"+lang, session, form)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save %s %s = %d, want 303:\n%s", entry, lang, res.StatusCode, body)
	}
}

// publishWork publishes one language of the entry and returns the status.
func publishWork(t *testing.T, base string, session *http.Cookie, csrf, entry, lang string) int {
	t.Helper()
	return postForm(t, base, session, csrf, "/admin/"+entry+"/publish", url.Values{"lang": {lang}})
}

// workID is the id part of "<kind>-<id>".
func workID(entry string) string { _, id, _ := strings.Cut(entry, "-"); return id }

func page(t *testing.T, target string) (int, string) {
	t.Helper()
	res, body := send(t, "GET", target, nil, nil)
	return res.StatusCode, body
}

func TestTranslationPublishesAloneAndMissingOneIs404(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "service-intelligence")
	writeWork(t, base, session, csrf, entry, "ru", "Service Intelligence")
	writeWork(t, base, session, csrf, entry, "en", "Service Intelligence EN")
	if got := publishWork(t, base, session, csrf, entry, "ru"); got != http.StatusSeeOther {
		t.Fatalf("publish RU alone = %d, want 303", got)
	}

	code, body := page(t, base+"/ru/cases/service-intelligence")
	if code != http.StatusOK {
		t.Fatalf("GET the published RU Case = %d, want 200", code)
	}
	for _, want := range []string{"Service Intelligence", "role ru", "years ru", "stack ru", "status ru", "task ru", "actions ru", "result ru",
		"Какая была задача?", "Что ты сделал?", "Какой результат?", "нет перевода"} {
		if !strings.Contains(body, want) {
			t.Errorf("the RU Case lacks %q", want)
		}
	}
	for _, lang := range []string{"en", "uz"} { // EN has only a draft
		if strings.Contains(body, `hreflang="`+lang+`"`) {
			t.Errorf("the switcher links to %s, which has no published Translation", lang)
		}
	}
	for _, lang := range []string{"en", "uz"} {
		if code, _ := page(t, base+"/"+lang+"/cases/service-intelligence"); code != http.StatusNotFound {
			t.Errorf("GET /%s/ of an unpublished Translation = %d, want 404", lang, code)
		}
	}
	if code, _ := page(t, base+"/ru/projects/service-intelligence"); code != http.StatusNotFound {
		t.Errorf("a Case under /projects/ = %d, want 404", code)
	}

	project := addWork(t, base, session, csrf, "project", "tonyos")
	writeWork(t, base, session, csrf, project, "uz", "TonyOS uz")
	publishWork(t, base, session, csrf, project, "uz")
	code, body = page(t, base+"/uz/projects/tonyos")
	if code != http.StatusOK || !strings.Contains(body, "why uz") || !strings.Contains(body, "design uz") || strings.Contains(body, "task uz") {
		t.Errorf("the UZ Project = %d, want 200 with why…design and no Case parts:\n%s", code, body)
	}
}

func TestWorkPageHasLaptopOnlyWithPictures(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	bare := addWork(t, base, session, csrf, "project", "bare")
	writeWork(t, base, session, csrf, bare, "en", "Bare")
	publishWork(t, base, session, csrf, bare, "en")
	shown := addWork(t, base, session, csrf, "project", "shown")
	writeWork(t, base, session, csrf, shown, "en", "Shown", "![Tasks](https://img.example/a.png)\n![Money](https://img.example/b.png)")
	publishWork(t, base, session, csrf, shown, "en")

	for slug, laptop := range map[string]bool{"bare": false, "shown": true} {
		code, body := page(t, base+"/en/projects/"+slug)
		if code != http.StatusOK || strings.Contains(body, `<div class="mac"`) != laptop {
			t.Errorf("/%s = %d, want 200 with a laptop: %v", slug, code, laptop)
		}
		// Every answer is in the page itself: search engines and visitors without scripts read all of them.
		for _, want := range []string{"Why did you build it?", "why en", "What can it do?", "features en", "How does it work?", "design en"} {
			if !strings.Contains(body, want) {
				t.Errorf("/%s lacks %q", slug, want)
			}
		}
	}
	if _, body := page(t, base+"/en/projects/shown"); !strings.Contains(body, `alt="Tasks"`) || !strings.Contains(body, `alt="Money"`) {
		t.Error("the laptop lacks a picture")
	}
}

func TestWorkPageHasDemonstration(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	for slug, address := range map[string]string{"y-desk": "/demos/project-y-desk.html", "other": ""} {
		entry := addWork(t, base, session, csrf, "project", slug)
		writeWork(t, base, session, csrf, entry, "en", slug, "![Tasks](https://img.example/a.png)")
		publishWork(t, base, session, csrf, entry, "en")
		_, body := page(t, base+"/en/projects/"+slug)
		if got := strings.Contains(body, `data-demo="`+address+`"`); got != (address != "") {
			t.Errorf("/%s has the Demonstration %q: %v", slug, address, got)
		}
		if !strings.Contains(body, `alt="Tasks"`) {
			t.Errorf("/%s lacks the picture that stands in for the Demonstration", slug)
		}
	}
	for _, name := range []string{"project-y-desk", "case-operator-tools", "case-service-intelligence", "project-tonyos", "project-daraja", "case-el-yor"} {
		res, _ := send(t, "GET", base+"/demos/"+name+".html", nil, nil)
		// Without the sandbox its scripts would run as the site itself, next to the admin session.
		if csp := res.Header.Get("Content-Security-Policy"); res.StatusCode != http.StatusOK || !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") {
			t.Errorf("%s = %d with CSP %q, want 200 in a sandbox", name, res.StatusCode, csp)
		}
	}
	if code := status(t, base+"/demos/none.html"); code != http.StatusNotFound {
		t.Errorf("an unknown Demonstration = %d, want 404", code)
	}
}

func TestSwitcherLeadsToSamePageInAnotherLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "el-yor")
	for _, lang := range []string{"ru", "en"} {
		writeWork(t, base, session, csrf, entry, lang, "El.Yor "+lang)
		publishWork(t, base, session, csrf, entry, lang)
	}
	_, body := page(t, base+"/ru/cases/el-yor")
	if !strings.Contains(body, `href="/lang/en?next=/en/cases/el-yor"`) {
		t.Fatalf("the switcher does not lead to the EN Case:\n%s", body)
	}
	res := visit(t, base+"/lang/en?next=/en/cases/el-yor", "")
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/en/cases/el-yor" {
		t.Errorf("switch = %d to %q, want 302 to /en/cases/el-yor", res.StatusCode, res.Header.Get("Location"))
	}
	if res := visit(t, base+"/lang/en?next=//evil.example/", ""); res.Header.Get("Location") != "/en/" {
		t.Errorf("switch with a foreign next goes to %q, want /en/", res.Header.Get("Location"))
	}
}

func TestAddressChangeOfPublishedRecordRedirects301(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "project", "daraja")
	writeWork(t, base, session, csrf, entry, "en", "Daraja")
	publishWork(t, base, session, csrf, entry, "en")

	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(entry)+"/slug", url.Values{"slug": {"Daraja Bot"}}); got != http.StatusUnprocessableEntity {
		t.Errorf("a non-Latin address = %d, want 422", got)
	}
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(entry)+"/slug", url.Values{"slug": {"daraja-bot"}}); got != http.StatusSeeOther {
		t.Fatalf("change address = %d, want 303", got)
	}
	res, _ := send(t, "GET", base+"/en/projects/daraja", nil, nil)
	if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "/en/projects/daraja-bot" {
		t.Fatalf("old address = %d to %q, want 301 to /en/projects/daraja-bot", res.StatusCode, res.Header.Get("Location"))
	}
	if code, _ := page(t, base+"/en/projects/daraja-bot"); code != http.StatusOK {
		t.Errorf("new address = %d, want 200", code)
	}

	other := addWork(t, base, session, csrf, "project", "y-desk")
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(other)+"/slug", url.Values{"slug": {"daraja-bot"}}); got != http.StatusConflict {
		t.Errorf("a taken address = %d, want 409", got)
	}
	// A record never published leaves no redirect behind.
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(other)+"/slug", url.Values{"slug": {"ydesk"}}); got != http.StatusSeeOther {
		t.Fatalf("change unpublished address = %d, want 303", got)
	}
	if code, _ := page(t, base+"/en/projects/y-desk"); code != http.StatusNotFound {
		t.Errorf("old address of an unpublished record = %d, want 404", code)
	}
}

func TestUnpublishedPageIs404UntilPublishedAgain(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "operator-tools")
	writeWork(t, base, session, csrf, entry, "ru", "Operator Tools")
	publishWork(t, base, session, csrf, entry, "ru")

	if res, _ := send(t, "POST", base+"/admin/"+entry+"/unpublish", session, url.Values{"lang": {"ru"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("unpublish without CSRF = %d, want 403", res.StatusCode)
	}
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/unpublish", url.Values{"lang": {"ru"}}); got != http.StatusSeeOther {
		t.Fatalf("unpublish = %d, want 303", got)
	}
	if code, _ := page(t, base+"/ru/cases/operator-tools"); code != http.StatusNotFound {
		t.Errorf("unpublished page = %d, want 404", code)
	}
	if strings.Contains(homeHTML(t, base, "ru"), "Operator Tools") {
		t.Error("the unpublished Case is still in the panel")
	}
	if _, editorPage := send(t, "GET", base+"/admin/"+entry+"/ru", session, nil); !strings.Contains(editorPage, "Operator Tools") {
		t.Error("unpublishing lost the text")
	}
	if got := publishWork(t, base, session, csrf, entry, "ru"); got != http.StatusSeeOther {
		t.Fatalf("publish again = %d, want 303", got)
	}
	if code, _ := page(t, base+"/ru/cases/operator-tools"); code != http.StatusOK {
		t.Errorf("published again = %d, want 200", code)
	}
	if got := postForm(t, base, session, csrf, "/admin/hero/unpublish", url.Values{"lang": {"ru"}}); got != http.StatusNotFound {
		t.Errorf("unpublish the Hero = %d, want 404: only Cases and Projects come off the site", got)
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "old-job")
	writeWork(t, base, session, csrf, entry, "ru", "Old job")
	publishWork(t, base, session, csrf, entry, "ru")

	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(entry)+"/delete", nil); got != http.StatusUnprocessableEntity {
		t.Errorf("delete without confirmation = %d, want 422", got)
	}
	if code, _ := page(t, base+"/ru/cases/old-job"); code != http.StatusOK {
		t.Fatalf("the Case is gone after an unconfirmed delete: %d", code)
	}
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(entry)+"/delete", url.Values{"confirm": {"1"}}); got != http.StatusSeeOther {
		t.Fatalf("confirmed delete = %d, want 303", got)
	}
	if code, _ := page(t, base+"/ru/cases/old-job"); code != http.StatusNotFound {
		t.Errorf("deleted Case = %d, want 404", code)
	}
	if _, list := send(t, "GET", base+"/admin/works", session, nil); strings.Contains(list, "Old job") {
		t.Error("the deleted Case is still listed")
	}
	// The address is free again.
	addWork(t, base, session, csrf, "case", "old-job")
}

func TestHomePanelListsRecordsInOwnersOrderWithMarks(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	cs := addWork(t, base, session, csrf, "case", "service-intelligence")
	pr := addWork(t, base, session, csrf, "project", "tonyos")
	draft := addWork(t, base, session, csrf, "project", "secret")
	for entry, title := range map[string]string{cs: "Service Intelligence", pr: "TonyOS"} {
		writeWork(t, base, session, csrf, entry, "en", title)
		publishWork(t, base, session, csrf, entry, "en")
	}
	writeWork(t, base, session, csrf, draft, "en", "Secret draft")

	home := homeHTML(t, base, "en")
	if strings.Contains(home, "Secret draft") {
		t.Error("an unpublished Project is in the panel")
	}
	if strings.Contains(homeHTML(t, base, "ru"), `id="works"`) {
		t.Error("the RU Home page shows a panel with no RU Translations")
	}
	for _, want := range []string{`id="works"`, `href="#works"`, "For work", "Personal", "summary en", "role en", `href="/en/cases/service-intelligence"`, `href="/en/projects/tonyos"`} {
		if !strings.Contains(home, want) {
			t.Errorf("the panel lacks %q", want)
		}
	}
	if a, b := strings.Index(home, "Service Intelligence"), strings.Index(home, "TonyOS"); a < 0 || b < a {
		t.Fatalf("the panel is not in the owner's order (%d, %d)", a, b)
	}
	if got := postForm(t, base, session, csrf, "/admin/works/"+workID(pr)+"/up", nil); got != http.StatusSeeOther {
		t.Fatalf("move up = %d, want 303", got)
	}
	home = homeHTML(t, base, "en")
	if a, b := strings.Index(home, "TonyOS"), strings.Index(home, "Service Intelligence"); a < 0 || b < a {
		t.Errorf("after ↑ the panel is not reordered (%d, %d)", a, b)
	}
}

func TestQueuePublishesOneLanguageOfCaseAndPreviewShowsDraft(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addWork(t, base, session, csrf, "case", "queue-case")
	writeWork(t, base, session, csrf, entry, "en", "Queued case")

	_, preview := send(t, "GET", base+"/admin/"+entry+"/en/preview", session, nil)
	if !strings.Contains(preview, "Queued case") || !strings.Contains(preview, `name="robots" content="noindex"`) {
		t.Errorf("the preview does not show the draft Case with noindex:\n%s", preview)
	}
	_, queue := send(t, "GET", base+"/admin/review", session, nil)
	action := regexp.MustCompile(`/admin/review/` + entry + `/en/\d+/publish`).FindString(queue)
	if action == "" {
		t.Fatalf("the EN draft is not in the queue:\n%s", queue)
	}
	if res, body := post(t, base, action, session, csrf); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("publish from the queue = %d, want 303: one language of a Case goes alone:\n%s", res.StatusCode, body)
	}
	if code, _ := page(t, base+"/en/cases/queue-case"); code != http.StatusOK {
		t.Errorf("the Case published from the queue = %d, want 200", code)
	}
}
