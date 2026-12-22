package main

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	titleTag     = regexp.MustCompile(`<title>([^<]*)</title>`)
	canonicalTag = regexp.MustCompile(`<link rel="canonical" href="([^"]*)">`)
	alternateTag = regexp.MustCompile(`<link rel="alternate" hreflang="([^"]*)" href="([^"]*)">`)
)

// first returns the unescaped first group of re in body, empty if there is no match.
func first(re *regexp.Regexp, body string) string {
	if m := re.FindStringSubmatch(body); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// meta returns the content of <meta name=…> or <meta property=…>, empty if there is none.
func meta(body, name string) string {
	return first(regexp.MustCompile(`<meta (?:name|property)="`+regexp.QuoteMeta(name)+`" content="([^"]*)">`), body)
}

// alternates lists the page's hreflang links as "lang address".
func alternates(body string) []string {
	var out []string
	for _, m := range alternateTag.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1]+" "+m[2])
	}
	return out
}

// found fetches the page, which must be there.
func found(t *testing.T, target string) string {
	t.Helper()
	code, body := page(t, target)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", target, code)
	}
	return body
}

func TestTitlesFollowThePatternInEveryLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	note := addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c")
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	project := addWork(t, base, session, csrf, "project", "tonyos")
	for _, lang := range []string{"ru", "en", "uz"} {
		publishNote(t, base, session, csrf, note, lang, "Аудит", "text")
		for entry, title := range map[string]string{kase: "El.Yor", project: "TonyOS"} {
			writeWork(t, base, session, csrf, entry, lang, title)
			publishWork(t, base, session, csrf, entry, lang)
		}
	}
	for path, want := range map[string]string{
		"/ru/":                "Амир Юсупов — автоматизация и управление IT-проектами",
		"/en/":                "Amir Yusupov — automation and IT project management",
		"/uz/":                "Amir Yusupov — avtomatlaştiriş va IT loyihalarni boşqariş",
		"/ru/blog/audit":      "Аудит — Амир Юсупов",
		"/en/blog/audit":      "Аудит — Amir Yusupov",
		"/uz/cases/el-yor":    "El.Yor — Amir Yusupov",
		"/ru/projects/tonyos": "TonyOS — Амир Юсупов",
		"/ru/blog/":           "Заметки — Амир Юсупов",
		"/en/blog/tag/a":      "#a — Amir Yusupov",
	} {
		body := found(t, base+path)
		if got := first(titleTag, body); got != want {
			t.Errorf("title of %s is %q, want %q", path, got, want)
		}
		if got := meta(body, "og:title"); got != want {
			t.Errorf("og:title of %s is %q, want %q", path, got, want)
		}
	}
}

func TestDescriptionComesFromContentAndOwnSearchTextReplacesIt(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	writeWork(t, base, session, csrf, kase, "ru", "El.Yor")
	publishWork(t, base, session, csrf, kase, "ru")
	note := addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c")
	publishNote(t, base, session, csrf, note, "ru", "Аудит",
		"## Зачем\n\nСначала **смотрим** код\nи [данные](https://a.example/) R&amp;D.\n\n![Схема](https://img.example/a.png)\n\n```\nrm -rf\n```\n\n"+strings.Repeat("слово ", 100))

	for path, want := range map[string]string{
		"/ru/":             heroes["ru"].subtitle,
		"/uz/":             heroes["uz"].subtitle,
		"/ru/cases/el-yor": "summary ru",
		"/ru/blog/":        "Аудит",
	} {
		body := found(t, base+path)
		if d, og := meta(body, "description"), meta(body, "og:description"); d != want || og != want {
			t.Errorf("descriptions of %s are %q and %q, want %q", path, d, og, want)
		}
	}
	d := meta(found(t, base+"/ru/blog/audit"), "description")
	if !strings.HasPrefix(d, "Сначала смотрим код и данные R&D. слово слово") || !strings.HasSuffix(d, "слово…") || len([]rune(d)) > 160 {
		t.Errorf("the Note's description is %q, want its first words as plain text, up to 160 letters", d)
	}

	for entry, path := range map[string]string{kase: "/ru/cases/el-yor", note: "/ru/blog/audit", "hero": "/ru/"} {
		form := url.Values{"seo_title": {"Свой заголовок"}, "seo_description": {"Своё описание"}, "body": {"text"}, "name": {"Амир"}, "subtitle": {"Роль"}}
		for _, name := range []string{"title", "role", "years", "stack", "status", "summary", "task", "actions", "result"} {
			if form.Get(name) == "" {
				form.Set(name, "x")
			}
		}
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/ru", form); got != http.StatusSeeOther {
			t.Fatalf("save %s = %d, want 303", entry, got)
		}
		if body := found(t, base+path); meta(body, "description") == "Своё описание" {
			t.Errorf("the search text of an unpublished draft is on %s", path)
		}
		if got := publishWork(t, base, session, csrf, entry, "ru"); got != http.StatusSeeOther {
			t.Fatalf("publish %s = %d, want 303", entry, got)
		}
		body := found(t, base+path)
		if title, d := first(titleTag, body), meta(body, "description"); title != "Свой заголовок" || d != "Своё описание" {
			t.Errorf("%s has %q and %q, want the owner's search title and description", path, title, d)
		}
	}
}

func TestCanonicalAndHreflangNameOnlyPublishedTranslations(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	if body := found(t, base+"/ru/"); first(canonicalTag, body) != "" || alternates(body) != nil {
		t.Error("the Home without a published Hero has canonical or hreflang")
	}
	for lang, h := range heroes {
		saveHero(t, base, session, csrf, lang, h)
	}
	publishHero(t, base, session, csrf)
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	note := addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c")
	for _, lang := range []string{"ru", "en", "uz"} {
		writeWork(t, base, session, csrf, kase, lang, "El.Yor")
		writeNote(t, base, session, csrf, note, lang, "Audit", "text")
		if lang != "uz" { // UZ stays a draft
			publishWork(t, base, session, csrf, kase, lang)
			publishWork(t, base, session, csrf, note, lang)
		}
	}

	const site = "https://amiryusupov.uz"
	for _, path := range []string{"/cases/el-yor", "/blog/audit", "/blog/"} {
		for _, lang := range []string{"ru", "en"} {
			body := found(t, base+"/"+lang+path+"?utm_source=x")
			self := site + "/" + lang + path
			if got := first(canonicalTag, body); got != self || meta(body, "og:url") != self {
				t.Errorf("canonical of %s is %q, want %q", lang+path, got, self)
			}
			if got, want := alternates(body), []string{"ru " + site + "/ru" + path, "en " + site + "/en" + path}; !slices.Equal(got, want) {
				t.Errorf("hreflang of %s is %q, want %q", lang+path, got, want)
			}
		}
	}
	home := found(t, base+"/en/")
	if got, want := alternates(home), []string{"ru " + site + "/ru/", "en " + site + "/en/", "uz " + site + "/uz/", "x-default " + site + "/"}; !slices.Equal(got, want) {
		t.Errorf("hreflang of the Home is %q, want %q", got, want)
	}
	if got := first(canonicalTag, home); got != site+"/en/" {
		t.Errorf("canonical of the EN Home is %q", got)
	}
	for lang, want := range map[string]string{"ru": "ru_RU", "en": "en_US", "uz": "uz_UZ"} {
		if got := meta(found(t, base+"/"+lang+"/"), "og:locale"); got != want {
			t.Errorf("og:locale of /%s/ is %q, want %q", lang, got, want)
		}
	}

	if got := postForm(t, base, session, csrf, "/admin/"+kase+"/unpublish", url.Values{"lang": {"en"}}); got != http.StatusSeeOther {
		t.Fatalf("unpublish = %d, want 303", got)
	}
	if got, want := alternates(found(t, base+"/ru/cases/el-yor")), []string{"ru " + site + "/ru/cases/el-yor"}; !slices.Equal(got, want) {
		t.Errorf("hreflang after EN is unpublished is %q, want %q", got, want)
	}

	// Pages closed from search name no address for it.
	_, preview := send(t, "GET", base+"/admin/"+kase+"/ru/preview", session, nil)
	for name, body := range map[string]string{"tag page": found(t, base+"/ru/blog/tag/a"), "empty blog": found(t, base+"/uz/blog/"), "preview": preview} {
		if !strings.Contains(body, noindex) || first(canonicalTag, body) != "" || alternates(body) != nil {
			t.Errorf("the %s should have noindex and neither canonical nor hreflang", name)
		}
	}
}

var jsonLDTag = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

// jsonLD returns the page's schema.org nodes by type.
func jsonLD(t *testing.T, body string) map[string]map[string]any {
	t.Helper()
	m := jsonLDTag.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the page has no JSON-LD:\n%.900s", body)
	}
	var doc struct {
		Context string           `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(m[1]), &doc); err != nil || doc.Context != "https://schema.org" {
		t.Fatalf("bad JSON-LD: %v\n%s", err, m[1])
	}
	nodes := map[string]map[string]any{}
	for _, n := range doc.Graph {
		nodes[n["@type"].(string)] = n
	}
	return nodes
}

// crumbs lists the steps of the page's BreadcrumbList as "name address".
func crumbs(nodes map[string]map[string]any) []string {
	var out []string
	list, _ := nodes["BreadcrumbList"]["itemListElement"].([]any)
	for i, e := range list {
		item := e.(map[string]any)
		if item["position"] != float64(i+1) {
			return nil
		}
		out = append(out, item["name"].(string)+" "+item["item"].(string))
	}
	return out
}

func TestEveryKindOfPageHasItsJSONLD(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	project := addWork(t, base, session, csrf, "project", "tonyos")
	for _, entry := range []string{kase, project} {
		writeWork(t, base, session, csrf, entry, "ru", `</script> "Кейс" & Ko`)
		publishWork(t, base, session, csrf, entry, "ru")
	}
	note := addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c")
	publishNote(t, base, session, csrf, note, "en", "Audit first", "Look first.")

	home := jsonLD(t, found(t, base+"/ru/"))
	if home["WebSite"]["url"] != "https://amiryusupov.uz/" || home["ProfilePage"]["url"] != "https://amiryusupov.uz/ru/" {
		t.Errorf("the Home needs WebSite and ProfilePage with their addresses: %v", home)
	}
	person, _ := home["ProfilePage"]["mainEntity"].(map[string]any)
	if person["@type"] != "Person" || person["name"] != "Амир Юсупов" ||
		!reflect.DeepEqual(person["sameAs"], []any{"https://t.me/amiryusupov", "https://hh.uz/resume/123", "https://github.com/amiryusupov"}) {
		t.Errorf("the Person is %v, want the name and three profiles", person)
	}

	const site = "https://amiryusupov.uz"
	for _, path := range []string{"/ru/cases/el-yor", "/ru/projects/tonyos"} {
		nodes := jsonLD(t, found(t, base+path))
		w := nodes["CreativeWork"]
		if w["name"] != `</script> "Кейс" & Ko` || w["description"] != "summary ru" || w["url"] != site+path || w["inLanguage"] != "ru" {
			t.Errorf("CreativeWork of %s is %v", path, w)
		}
		if got, want := crumbs(nodes), []string{"Амир Юсупов " + site + "/ru/", `</script> "Кейс" & Ko ` + site + path}; !slices.Equal(got, want) {
			t.Errorf("breadcrumbs of %s are %q, want %q", path, got, want)
		}
	}

	nodes := jsonLD(t, found(t, base+"/en/blog/audit"))
	b := nodes["BlogPosting"]
	author, _ := b["author"].(map[string]any)
	if b["headline"] != "Audit first" || b["datePublished"] != "2026-03-05" || b["description"] != "Look first." ||
		b["url"] != site+"/en/blog/audit" || author["name"] != "Amir Yusupov" || !strings.HasPrefix(b["image"].(string), site+"/og/en/") {
		t.Errorf("BlogPosting is %v", b)
	}
	if got, want := crumbs(nodes), []string{"Amir Yusupov " + site + "/en/", "Notes " + site + "/en/blog/", "Audit first " + site + "/en/blog/audit"}; !slices.Equal(got, want) {
		t.Errorf("breadcrumbs of the Note are %q, want %q", got, want)
	}
	if got, want := crumbs(jsonLD(t, found(t, base+"/en/blog/"))), []string{"Amir Yusupov " + site + "/en/", "Notes " + site + "/en/blog/"}; !slices.Equal(got, want) {
		t.Errorf("breadcrumbs of the blog are %q, want %q", got, want)
	}
}

func TestPhoneStaysOutOfMetaAndJSONLD(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)
	for lang, text := range contactTexts { // Telegram also opens a chat by the phone number
		postForm(t, base, session, csrf, "/admin/contacts/"+lang, url.Values{"text": {text}, "telegram": {"https://t.me/+998901234567"},
			"email": {"hi@amiryusupov.uz"}, "phone": {"+998 90 123-45-67"}, "linkedin": {"https://hh.uz/resume/123"}, "github": {"https://github.com/amiryusupov"}})
	}
	if got := postForm(t, base, session, csrf, "/admin/contacts/publish", nil); got != http.StatusSeeOther {
		t.Fatalf("publish contacts = %d, want 303", got)
	}
	for _, lang := range []string{"ru", "en", "uz"} {
		body := found(t, base+"/"+lang+"/")
		head, _, _ := strings.Cut(body, "<body>")
		jsonLD(t, head) // it is in the head, so the check below covers it
		digits := regexp.MustCompile(`\D`).ReplaceAllString(head, "")
		if strings.Contains(digits, "901234567") || strings.Contains(head, "birthDate") || strings.Contains(head, "telephone") {
			t.Errorf("the head of /%s/ has the phone or the date of birth:\n%s", lang, head)
		}
	}

	// A number typed into a text stays on the page and out of its description.
	entry := addNote(t, base, session, csrf, "call", "2026-03-05", "a, b, c")
	for _, phone := range []string{"+998 90 123-45-67", "+998901234567", "998901234567", "(90) 123-45-67", "90 123 45 67"} {
		publishNote(t, base, session, csrf, entry, "ru", "Звонок", "В 2019-2026 годах, 40 000 заявок. Звоните "+phone+" днём.")
		head, body, _ := strings.Cut(found(t, base+"/ru/blog/call"), "<body>")
		if want := "В 2019-2026 годах, 40 000 заявок. Звоните днём."; meta(head, "description") != want || jsonLD(t, head)["BlogPosting"]["description"] != want {
			t.Errorf("with %q the description is %q, want %q", phone, meta(head, "description"), want)
		}
		if !strings.Contains(html.UnescapeString(body), phone) {
			t.Errorf("%q is gone from the page itself", phone)
		}
	}
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/ru", url.Values{"title": {"Звонок"}, "body": {"text"}, "seo_description": {"Пишите или +998 90 123 45 67"}}); got != http.StatusSeeOther {
		t.Fatalf("save = %d, want 303", got)
	}
	publishWork(t, base, session, csrf, entry, "ru")
	if got := meta(found(t, base+"/ru/blog/call"), "description"); got != "Пишите или" {
		t.Errorf("the owner's description is %q, want it without the phone", got)
	}
}

// sitemap returns lastmod by address, and the raw file.
func sitemap(t *testing.T, base string) (map[string]time.Time, string) {
	t.Helper()
	res, body := send(t, "GET", base+"/sitemap.xml", nil, nil)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/xml") {
		t.Fatalf("GET /sitemap.xml = %d %q, want 200 with XML", res.StatusCode, res.Header.Get("Content-Type"))
	}
	var set struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Loc     string    `xml:"loc"`
			LastMod time.Time `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(body), &set); err != nil {
		t.Fatalf("bad sitemap: %v\n%s", err, body)
	}
	out := map[string]time.Time{}
	for _, u := range set.URLs {
		path, ok := strings.CutPrefix(u.Loc, "https://amiryusupov.uz")
		if _, twice := out[path]; !ok || twice {
			t.Errorf("%q is foreign or listed twice", u.Loc)
		}
		out[path] = u.LastMod
	}
	return out, body
}

func TestSitemapListsOnlyPublishedPages(t *testing.T) {
	base, _ := ownerApp(t)
	if pages, _ := sitemap(t, base); len(pages) != 0 {
		t.Errorf("the sitemap of an empty site has %v", pages)
	}
	session, csrf := publishedHero(t, base)
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	project := addWork(t, base, session, csrf, "project", "tonyos")
	for _, entry := range []string{kase, project} {
		for _, lang := range []string{"ru", "en", "uz"} {
			writeWork(t, base, session, csrf, entry, lang, "Work")
			if lang != "uz" { // UZ stays a draft
				publishWork(t, base, session, csrf, entry, lang)
			}
		}
	}
	postForm(t, base, session, csrf, "/admin/"+project+"/unpublish", url.Values{"lang": {"en"}})
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c"), "ru", "Аудит", "text")
	writeNote(t, base, session, csrf, addNote(t, base, session, csrf, "secret", "2026-03-05", "a, b, c"), "ru", "Секрет", "text")

	pages, body := sitemap(t, base)
	want := []string{"/en/", "/en/cases/el-yor", "/ru/", "/ru/blog/", "/ru/blog/audit", "/ru/cases/el-yor", "/ru/projects/tonyos", "/uz/"}
	if got := slices.Sorted(maps.Keys(pages)); !slices.Equal(got, want) {
		t.Errorf("the sitemap lists %q, want %q", got, want)
	}
	for path := range pages {
		if strings.Contains(found(t, base+path), noindex) {
			t.Errorf("%s is in the sitemap with noindex", path)
		}
	}
	if strings.Contains(body, "priority") || strings.Contains(body, "changefreq") {
		t.Error("the sitemap has priority or changefreq")
	}
}

func TestLastmodIsWhenThePageChangedOnTheSite(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	entry := addNote(t, base, session, csrf, "audit", "2026-03-05", "a, b, c")
	publishNote(t, base, session, csrf, entry, "ru", "Аудит", "text")
	publishNote(t, base, session, csrf, entry, "en", "Audit", "text")
	before, _ := sitemap(t, base)
	if since := time.Since(before["/ru/blog/audit"]); since < -time.Minute || since > time.Minute {
		t.Fatalf("lastmod is %v, want now", before["/ru/blog/audit"])
	}
	// changed says which of the pages have another lastmod than before, and remembers the new ones.
	changed := func() []string {
		t.Helper()
		after, _ := sitemap(t, base)
		var out []string
		for path, at := range after {
			if !at.Equal(before[path]) {
				out = append(out, path)
			}
		}
		before = after
		slices.Sort(out)
		return out
	}

	advance(t, 5*time.Minute)
	writeNote(t, base, session, csrf, entry, "ru", "Аудит", "new text")
	if got := changed(); got != nil {
		t.Errorf("a draft changed lastmod of %q", got)
	}
	publishWork(t, base, session, csrf, entry, "ru")
	if got, want := changed(), []string{"/ru/", "/ru/blog/", "/ru/blog/audit"}; !slices.Equal(got, want) {
		t.Errorf("publishing changed lastmod of %q, want %q", got, want)
	}

	advance(t, 5*time.Minute)
	publishWork(t, base, session, csrf, entry, "ru")
	publishNote(t, base, session, csrf, entry, "ru", "Аудит", "new text")
	settings := url.Values{"slug": {"audit"}, "day": {"2026-03-05"}, "tags": {"a, b, c"}}
	postForm(t, base, session, csrf, "/admin/notes/"+workID(entry)+"/settings", settings)
	if got := changed(); got != nil {
		t.Errorf("saving the same again changed lastmod of %q", got)
	}
	settings.Set("tags", "a, b, d")
	postForm(t, base, session, csrf, "/admin/notes/"+workID(entry)+"/settings", settings)
	if got := changed(); !slices.Contains(got, "/ru/blog/audit") || !slices.Contains(got, "/en/blog/audit") {
		t.Errorf("new tags changed lastmod of %q, want both Translations of the Note", got)
	}
}

func TestRobotsAllowsEveryoneEverywhere(t *testing.T) {
	base, _, _ := startApp(t)
	res, body := send(t, "GET", base+"/robots.txt", nil, nil)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("GET /robots.txt = %d %q, want 200 text", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// A robot kept away from a page would never see its noindex.
	if !strings.Contains(body, "User-agent: *\n") || strings.Contains(body, "Disallow") || !strings.Contains(body, "Sitemap: https://amiryusupov.uz/sitemap.xml\n") {
		t.Errorf("robots.txt is:\n%s", body)
	}
}
