package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

// squeeze drops spaces and line breaks: where a line wraps does not matter to the tests.
func squeeze(s string) string { return strings.Join(strings.Fields(s), "") }

// resume downloads the Résumé PDF in lang and returns its text without spaces, and the number of pages.
func resume(t *testing.T, base, lang string) (text string, pages int) {
	t.Helper()
	res, body := send(t, "GET", base+"/"+lang+"/resume.pdf", nil, nil)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("GET /%s/resume.pdf = %d %q, want 200 with a PDF", lang, res.StatusCode, res.Header.Get("Content-Type"))
	}
	if got := res.Header.Get("X-Robots-Tag"); got != "noindex" {
		t.Errorf("X-Robots-Tag of the %s PDF is %q, want noindex", lang, got)
	}
	r, err := pdf.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("bad PDF: %v", err)
	}
	plain, err := r.GetPlainText()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(plain)
	if err != nil {
		t.Fatal(err)
	}
	return squeeze(string(b)), r.NumPage()
}

// saveJob saves one Translation of an Experience record.
func saveJob(t *testing.T, base string, session *http.Cookie, csrf, entry, lang, when, title, text string) {
	t.Helper()
	if got := postForm(t, base, session, csrf, "/admin/"+entry+"/"+lang, url.Values{"when": {when}, "title": {title}, "text": {text}}); got != http.StatusSeeOther {
		t.Fatalf("save %s %s = %d, want 303", entry, lang, got)
	}
}

func TestResumeHasPublishedContentAndNothingElse(t *testing.T) {
	base, _ := ownerApp(t)
	if code, _ := page(t, base+"/ru/resume.pdf"); code != http.StatusNotFound {
		t.Errorf("the PDF of an empty site = %d, want 404", code)
	}
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)

	inPath, hidden, draft := addRecord(t, base, session, csrf), addRecord(t, base, session, csrf), addRecord(t, base, session, csrf)
	jobs := map[string][2]string{ // the text of the record in the Path and of the one outside it
		"ru": {"Объём и съёмка", "Ёлка, 40 000 заявок"},
		"en": {"Rollouts", "Printing"},
		"uz": {"ÖĞŞÇ öğşç: maʼlumot, sanʼat", "Çiroyli boğ, şahar, köçat"},
	}
	for _, lang := range langs {
		saveJob(t, base, session, csrf, inPath, lang, "2023", "Zordoc "+lang, jobs[lang][0])
		saveJob(t, base, session, csrf, hidden, lang, "2019", "PRO FLEXO "+lang, jobs[lang][1])
		saveJob(t, base, session, csrf, draft, lang, "2018", "DRAFT", "DRAFT")
	}
	postForm(t, base, session, csrf, "/admin/experience/"+recordID(inPath)+"/path", url.Values{"in_path": {"1"}})
	for _, entry := range []string{inPath, hidden} {
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil); got != http.StatusSeeOther {
			t.Fatalf("publish %s = %d, want 303", entry, got)
		}
	}
	kase := addWork(t, base, session, csrf, "case", "el-yor")
	used, unused := addSkill(t, base, session, csrf), addSkill(t, base, session, csrf)
	writeSkill(t, base, session, csrf, used, "SLA", langs...)
	writeSkill(t, base, session, csrf, unused, "UNUSED", langs...)
	for _, entry := range []string{used, unused} {
		postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil)
	}
	linkSkill(t, base, session, csrf, used, kase)
	for _, lang := range langs {
		writeWork(t, base, session, csrf, kase, lang, "El.Yor")
		publishWork(t, base, session, csrf, kase, lang)
	}

	headings := map[string][2]string{"ru": {"Опыт", "Навыки"}, "en": {"Experience", "Skills"}, "uz": {"Tajriba", "Könikmalar"}}
	for _, lang := range langs {
		h := heroes[lang]
		got, _ := resume(t, base, lang)
		// The whole text is spelled out, so nothing the owner keeps private, such as a salary, can join it unnoticed.
		want := squeeze(h.name + h.subtitle +
			"+998 90 123-45-67 hi@amiryusupov.uz t.me/amiryusupov hh.uz/resume/123 github.com/amiryusupov" +
			headings[lang][0] + "2023 Zordoc " + lang + jobs[lang][0] + "2019 PRO FLEXO " + lang + jobs[lang][1] +
			headings[lang][1] + "SLA " + lang)
		if got != want {
			t.Errorf("the %s PDF says\n%q, want\n%q", lang, got, want)
		}
		if !strings.Contains(homeHTML(t, base, lang), `href="/`+lang+`/resume.pdf"`) {
			t.Errorf("the button on /%s/ does not lead to the PDF in the same language", lang)
		}
	}
}

func TestResumeShowsAnEditOnlyAfterPublishing(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	if got, _ := resume(t, base, "uz"); got != squeeze(heroes["uz"].name+heroes["uz"].subtitle) {
		t.Errorf("with only the Hero published the PDF says %q, want no empty headings", got)
	}
	entry := addRecord(t, base, session, csrf)
	writeRecord(t, base, session, csrf, entry, "Before", langs...)
	postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil)
	writeRecord(t, base, session, csrf, entry, "After", langs...)
	if got, _ := resume(t, base, "uz"); !strings.Contains(got, "Beforeuz") || strings.Contains(got, "After") {
		t.Errorf("with an unpublished edit the PDF says %q, want the old text", got)
	}
	postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil)
	if got, _ := resume(t, base, "uz"); !strings.Contains(got, "Afteruz") || strings.Contains(got, "Before") {
		t.Errorf("after publishing the PDF says %q, want the new text", got)
	}
}

func TestLongResumeGoesOnToMorePages(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	var want string
	for i := range 12 {
		entry := addRecord(t, base, session, csrf)
		title, text := fmt.Sprintf("Job %d", i), strings.Repeat("Внедрил систему в 12 клиниках.\r\n", 15)+strings.Repeat("Ğ", 200)
		for _, lang := range langs {
			saveJob(t, base, session, csrf, entry, lang, "2020", title, text)
		}
		postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil)
		want += "2020" + squeeze(title+text)
	}
	got, pages := resume(t, base, "ru")
	if pages < 2 || !strings.HasSuffix(got, want) {
		t.Errorf("the PDF has %d pages and lost or moved some text:\n%s", pages, got)
	}
}
