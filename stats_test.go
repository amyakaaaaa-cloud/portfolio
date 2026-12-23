package main

import (
	"regexp"
	"strings"
	"testing"
)

const ownerOptOut = `localStorage.setItem("umami.disabled",1)`

var trackerTag = regexp.MustCompile(`<script defer src="https://stats\.amiryusupov\.uz/script\.js" data-website-id="[0-9a-f-]{36}" data-domains="amiryusupov\.uz"></script>`)

func TestPagesAreCountedWithoutCookies(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addNote(t, base, session, csrf, "first", "2026-12-20", "go, web, sql")
	publishNote(t, base, session, csrf, entry, "ru", "Первая", "Текст.")
	work := addWork(t, base, session, csrf, "case", "desk")
	writeWork(t, base, session, csrf, work, "ru", "Кейс")
	publishWork(t, base, session, csrf, work, "ru")

	for _, path := range []string{"/ru/", "/en/", "/uz/", "/ru/blog/", "/ru/blog/first", "/ru/blog/tag/go", "/ru/cases/desk"} {
		res, body := send(t, "GET", base+path, nil, nil)
		if n := len(trackerTag.FindAllString(body, -1)); n != 1 {
			t.Errorf("%s has %d Umami trackers, want 1", path, n)
		}
		if got := res.Header.Values("Set-Cookie"); len(got) != 0 {
			t.Errorf("%s sets cookies: %v", path, got)
		}
	}
}

func TestContactClicksAndResumeDownloadsAreEventsWithLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishHeroAndContacts(t, base, session, csrf)
	links := map[string]string{ // event: the start of its link
		"contact-telegram": "https://t.me/", "contact-email": "mailto:", "contact-phone": "tel:",
		"contact-hh": "https://hh.uz/", "contact-github": "https://github.com/",
	}
	for _, lang := range langs {
		links["resume"] = "/" + lang + "/resume.pdf"
		body := homeHTML(t, base, lang)
		for event, href := range links {
			tag := regexp.MustCompile(`<a [^>]*href="` + regexp.QuoteMeta(href) + `[^>]* data-umami-event="` + event + `" data-umami-event-lang="` + lang + `"`)
			if n := len(tag.FindAllString(body, -1)); n != 1 {
				t.Errorf("%s: %d links send the event %s, want 1", lang, n, event)
			}
		}
	}
}

// The tracker of Umami sends nothing from a browser with this mark, and the admin shares its storage with the site.
func TestOwnersBrowserIsLeftOutOfStatistics(t *testing.T) {
	base, _ := ownerApp(t)
	if _, body := send(t, "GET", base+"/admin/", loginOK(t, base), nil); !strings.Contains(body, ownerOptOut) {
		t.Error("the admin does not leave the owner's browser out of the statistics")
	}
	for _, path := range []string{"/ru/", "/admin/login"} { // open to everybody
		if _, body := send(t, "GET", base+path, nil, nil); strings.Contains(body, ownerOptOut) {
			t.Errorf("%s leaves a visitor out of the statistics", path)
		}
	}
}
