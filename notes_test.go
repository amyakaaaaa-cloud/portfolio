package main

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// addNote adds a Note and returns its entry, "note-<id>".
func addNote(t *testing.T, base string, session *http.Cookie, csrf, slug, day, tags string) string {
	t.Helper()
	res, body := send(t, "POST", base+"/admin/notes", session, url.Values{"csrf": {csrf}, "slug": {slug}, "day": {day}, "tags": {tags}})
	entry, ok := strings.CutPrefix(res.Header.Get("Location"), "/admin/")
	entry, _, _ = strings.Cut(entry, "/")
	if res.StatusCode != http.StatusSeeOther || !ok {
		t.Fatalf("add a Note = %d %q, want 303 to its editor:\n%s", res.StatusCode, res.Header.Get("Location"), body)
	}
	return entry
}

// writeNote saves the draft of one language; publishNote also puts it on the site.
func writeNote(t *testing.T, base string, session *http.Cookie, csrf, entry, lang, title, body string) {
	t.Helper()
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/"+lang, url.Values{"title": {title}, "body": {body}}); got != http.StatusSeeOther {
		t.Fatalf("save %s %s = %d, want 303", entry, lang, got)
	}
}

func publishNote(t *testing.T, base string, session *http.Cookie, csrf, entry, lang, title, body string) {
	t.Helper()
	writeNote(t, base, session, csrf, entry, lang, title, body)
	if got := publishWork(t, base, session, csrf, entry, lang); got != http.StatusSeeOther {
		t.Fatalf("publish %s %s = %d, want 303", entry, lang, got)
	}
}

// inOrder fails unless body holds every text, one after another.
func inOrder(t *testing.T, body string, texts ...string) {
	t.Helper()
	at := 0
	for _, s := range texts {
		i := strings.Index(body[at:], s)
		if i < 0 {
			t.Fatalf("%q is missing or out of order, want %q in:\n%s", s, texts, body)
		}
		at += i + len(s)
	}
}

const noindex = `name="robots" content="noindex"`

func TestPublishedNoteShowsRenderedMarkdownInItsLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addNote(t, base, session, csrf, "audit-first", "2026-03-05", "audit, code, Y-Desk")
	writeNote(t, base, session, csrf, entry, "ru", "Сначала аудит",
		"## Зачем\n\nСначала **смотрим**.\n\n![Схема](https://img.example/a.png)\n\n<script>alert(1)</script>\n\n[плохо](javascript:alert(1))")

	if code, _ := page(t, base+"/ru/blog/audit-first"); code != http.StatusNotFound {
		t.Fatalf("a draft Note = %d, want 404", code)
	}
	_, preview := send(t, "GET", base+"/admin/"+entry+"/ru/preview", session, nil)
	if !strings.Contains(preview, "<strong>смотрим</strong>") || !strings.Contains(preview, noindex) {
		t.Errorf("the preview does not show the draft with noindex:\n%s", preview)
	}
	if got := publishWork(t, base, session, csrf, entry, "ru"); got != http.StatusSeeOther {
		t.Fatalf("publish RU alone = %d, want 303", got)
	}
	code, body := page(t, base+"/ru/blog/audit-first")
	if code != http.StatusOK {
		t.Fatalf("the published Note = %d, want 200", code)
	}
	for _, want := range []string{"<h1>Сначала аудит</h1>", `<h2 id="part-1">Зачем</h2>`, "<strong>смотрим</strong>", `<img src="https://img.example/a.png" alt="Схема"`,
		`datetime="2026-03-05"`, `href="/ru/blog/tag/y-desk"`, "нет перевода"} {
		if !strings.Contains(body, want) {
			t.Errorf("the Note lacks %q", want)
		}
	}
	for _, bad := range []string{"alert(1)", noindex} {
		if strings.Contains(body, bad) {
			t.Errorf("the Note has %q", bad)
		}
	}
	if code, _ := page(t, base+"/en/blog/audit-first"); code != http.StatusNotFound {
		t.Errorf("the missing EN Translation = %d, want 404", code)
	}
}

func TestUzbekTutuqLeavesCodeAndLinksAlone(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addNote(t, base, session, csrf, "kod", "2026-03-05", "go, sql, code")
	publishNote(t, base, session, csrf, entry, "uz", "Kod", "Bu ma'lumot `main`da va `f'x'`, [san'at](https://e.example/a'b).\n\n```\ndon't\n```")
	if _, body := page(t, base+"/uz/blog/kod"); !strings.Contains(body, "maʼlumot <code>main</code>da va <code>f'x'</code>") ||
		!strings.Contains(body, "https://e.example/a'b") || !strings.Contains(body, ">sanʼat</a>") || !strings.Contains(body, "don't") {
		t.Errorf("the tutuq belongs in the text, not in code or links:\n%s", body)
	}
}

func TestBlogListsPublishedNotesOfTheLanguageByDate(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	code, body := page(t, base+"/ru/blog/")
	if code != http.StatusOK || !strings.Contains(body, noindex) {
		t.Fatalf("the empty blog = %d, want 200 with noindex", code)
	}
	for _, n := range [][2]string{{"middle", "2026-02-01"}, {"newest", "2026-03-01"}, {"oldest", "2026-01-01"}} {
		publishNote(t, base, session, csrf, addNote(t, base, session, csrf, n[0], n[1], "a, b, c"), "ru", "Title "+n[0], "text")
	}
	writeNote(t, base, session, csrf, addNote(t, base, session, csrf, "secret", "2026-04-01", "a, b, c"), "ru", "Title secret", "text")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "english", "2026-05-01", "a, b, c"), "en", "Title english", "text")

	_, body = page(t, base+"/ru/blog/")
	inOrder(t, body, "Title newest", "Title middle", "Title oldest")
	for _, bad := range []string{"Title secret", "Title english", noindex} {
		if strings.Contains(body, bad) {
			t.Errorf("the RU blog has %q", bad)
		}
	}
	if !strings.Contains(body, `href="/lang/en?next=/en/blog/"`) || strings.Contains(body, `hreflang="uz"`) {
		t.Error("the switcher should lead to the EN blog and not to the empty UZ one")
	}
}

func TestTagPageShowsItsNotesWithNoindex(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "one", "2026-01-01", "agents, go, tonyos"), "ru", "Note one", "text")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "two", "2026-01-02", "agents, audit, code, sql"), "ru", "Note two", "text")
	writeNote(t, base, session, csrf, addNote(t, base, session, csrf, "three", "2026-01-03", "agents, audit, hidden"), "ru", "Note three", "text")

	code, body := page(t, base+"/ru/blog/tag/agents")
	if code != http.StatusOK || !strings.Contains(body, noindex) || strings.Contains(body, "Note three") {
		t.Errorf("the tag page = %d, want 200 with noindex and no draft:\n%s", code, body)
	}
	inOrder(t, body, "Note two", "Note one")
	if _, body := page(t, base+"/ru/blog/tag/go"); strings.Contains(body, "Note two") {
		t.Error("the tag page shows a Note without the tag")
	}
	for _, path := range []string{"/ru/blog/tag/hidden", "/en/blog/tag/agents"} {
		if code, _ := page(t, base+path); code != http.StatusNotFound {
			t.Errorf("%s with no published Notes = %d, want 404", path, code)
		}
	}
}

func TestRSSHasFullTextOfPublishedNotesOnly(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addNote(t, base, session, csrf, "rss-note", "2026-03-05", "a, b, c")
	publishNote(t, base, session, csrf, entry, "ru", "Код & промпт", "Первый абзац.\n\n[Кейс](/ru/cases/el-yor) ![x](/img/x.png)\n\nПоследний **абзац**.")
	writeNote(t, base, session, csrf, entry, "ru", "Новый черновик", "не на сайте")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "en-note", "2026-03-06", "a, b, c"), "en", "English", "Only English.")

	feed := func(lang string) (items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		PubDate     string `xml:"pubDate"`
		Description string `xml:"description"`
	}) {
		t.Helper()
		res, body := send(t, "GET", base+"/"+lang+"/blog/rss.xml", nil, nil)
		if ct := res.Header.Get("Content-Type"); res.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "application/rss+xml") {
			t.Fatalf("%s RSS = %d %q", lang, res.StatusCode, ct)
		}
		var rss struct {
			Channel struct {
				Language string `xml:"language"`
				Items    []struct {
					Title       string `xml:"title"`
					Link        string `xml:"link"`
					PubDate     string `xml:"pubDate"`
					Description string `xml:"description"`
				} `xml:"item"`
			} `xml:"channel"`
		}
		if err := xml.Unmarshal([]byte(body), &rss); err != nil {
			t.Fatalf("%s RSS is not XML: %v\n%s", lang, err, body)
		}
		if rss.Channel.Language != lang {
			t.Errorf("RSS language %q, want %q", rss.Channel.Language, lang)
		}
		for _, it := range rss.Channel.Items {
			items = append(items, it)
		}
		return items
	}
	ru := feed("ru")
	if len(ru) != 1 {
		t.Fatalf("RU RSS has %d items, want 1", len(ru))
	}
	if ru[0].Title != "Код & промпт" || ru[0].Link != "https://amiryusupov.uz/ru/blog/rss-note" || ru[0].PubDate != "Thu, 05 Mar 2026 00:00:00 +0000" {
		t.Errorf("RU item = %+v", ru[0])
	}
	// A reader shows the text away from the site, so its links must be absolute.
	inOrder(t, ru[0].Description, "Первый абзац.", `href="https://amiryusupov.uz/ru/cases/el-yor"`, `src="https://amiryusupov.uz/img/x.png"`, "Последний <strong>абзац</strong>.")
	if en := feed("en"); len(en) != 1 || en[0].Title != "English" {
		t.Errorf("EN RSS = %+v, want the English Note alone", en)
	}
	if uz := feed("uz"); len(uz) != 0 {
		t.Errorf("UZ RSS = %+v, want none", uz)
	}
}

func TestHomeShowsThreeLatestNotesAndMenuItemOnlyWithNotes(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	for _, n := range [][2]string{{"n1", "2026-01-01"}, {"n4", "2026-01-04"}, {"n2", "2026-01-02"}, {"n3", "2026-01-03"}} {
		publishNote(t, base, session, csrf, addNote(t, base, session, csrf, n[0], n[1], "a, b, c"), "ru", "Title "+n[0], "text")
	}
	home := homeHTML(t, base, "ru")
	inOrder(t, home, `id="notes"`, "Title n4", "Title n3", "Title n2")
	if strings.Contains(home, "Title n1") {
		t.Error("the Home page shows a fourth Note")
	}
	if menu := anchorMenu.FindString(home); !strings.Contains(menu, `href="/ru/blog/"`) {
		t.Errorf("the RU menu lacks the blog: %s", menu)
	}
	for _, path := range []string{"/en/", "/en/blog/"} {
		_, body := page(t, base+path)
		if menu := anchorMenu.FindString(body); menu == "" || strings.Contains(menu, "/en/blog/") {
			t.Errorf("%s: the menu of a language without Notes: %q", path, menu)
		}
	}
	if strings.Contains(homeHTML(t, base, "en"), `id="notes"`) {
		t.Error("/en/ shows an empty Notes block")
	}
}

func TestNoteSettingsAddressRedirectUnpublishAndDelete(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	good := url.Values{"slug": {"ok"}, "day": {"2026-01-01"}, "tags": {"a, b, c"}}
	for name, bad := range map[string]string{"slug": "Заметка", "day": "01.02.2026", "tags": "a, b, b"} { // b twice is one tag
		form := url.Values{"slug": good["slug"], "day": good["day"], "tags": good["tags"]}
		form.Set(name, bad)
		if got := postForm(t, base, session, csrf, "/admin/notes", form); got != http.StatusUnprocessableEntity {
			t.Errorf("a Note with %s %q = %d, want 422", name, bad, got)
		}
	}
	entry := addNote(t, base, session, csrf, "old", "2026-01-01", "a, b, c")
	publishNote(t, base, session, csrf, entry, "ru", "Moved", "text")
	addNote(t, base, session, csrf, "other", "2026-01-01", "a, b, c")
	settings := "/admin/notes/" + workID(entry) + "/settings"
	if got := postForm(t, base, session, csrf, settings, url.Values{"slug": {"other"}, "day": good["day"], "tags": good["tags"]}); got != http.StatusConflict {
		t.Errorf("a taken address = %d, want 409", got)
	}
	if got := postForm(t, base, session, csrf, settings, url.Values{"slug": {"new"}, "day": {"2026-02-03"}, "tags": {"d, e, f, g"}}); got != http.StatusSeeOther {
		t.Fatalf("change settings = %d, want 303", got)
	}
	if res, _ := send(t, "GET", base+"/ru/blog/old", nil, nil); res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "/ru/blog/new" {
		t.Errorf("the old address = %d to %q, want 301 to /ru/blog/new", res.StatusCode, res.Header.Get("Location"))
	}
	if _, body := page(t, base+"/ru/blog/new"); !strings.Contains(body, `datetime="2026-02-03"`) || !strings.Contains(body, "/tag/g") {
		t.Errorf("the page lacks the new date or tags:\n%s", body)
	}

	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/unpublish", url.Values{"lang": {"ru"}}); got != http.StatusSeeOther {
		t.Fatalf("unpublish = %d, want 303", got)
	}
	if code, _ := page(t, base+"/ru/blog/new"); code != http.StatusNotFound {
		t.Errorf("the unpublished Note = %d, want 404", code)
	}
	publishWork(t, base, session, csrf, entry, "ru")
	remove := "/admin/notes/" + workID(entry) + "/delete"
	if got := postForm(t, base, session, csrf, remove, nil); got != http.StatusUnprocessableEntity {
		t.Errorf("delete without confirmation = %d, want 422", got)
	}
	if got := postForm(t, base, session, csrf, remove, url.Values{"confirm": {"1"}}); got != http.StatusSeeOther {
		t.Fatalf("confirmed delete = %d, want 303", got)
	}
	if code, _ := page(t, base+"/ru/blog/new"); code != http.StatusNotFound {
		t.Errorf("the deleted Note = %d, want 404", code)
	}
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/ru", url.Values{"title": {"x"}}); got != http.StatusNotFound {
		t.Errorf("a draft for the deleted Note = %d, want 404", got)
	}
	if got := postForm(t, base, session, csrf, "/admin/works", url.Values{"kind": {"note"}, "slug": {"x"}}); got != http.StatusNotFound {
		t.Errorf("a Note among Cases and Projects = %d, want 404", got)
	}
}
