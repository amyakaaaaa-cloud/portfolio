package main

import (
	"bytes"
	"html"
	"image"
	"image/color"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"
)

var ogImage = regexp.MustCompile(`<meta property="og:image" content="https://amiryusupov\.uz(/[^"]+)">`)

// ogOf returns the address of the page's OG picture, without the origin.
func ogOf(t *testing.T, target string) string {
	t.Helper()
	code, body := page(t, target)
	m := ogImage.FindStringSubmatch(body)
	if code != http.StatusOK || m == nil {
		t.Fatalf("GET %s = %d without an OG picture:\n%.900s", target, code, body)
	}
	return html.UnescapeString(m[1])
}

func TestEveryPublishedPageHasOGPictureInItsLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	note := addNote(t, base, session, csrf, "og", "2026-03-05", "a, b, c")
	kase := addWork(t, base, session, csrf, "case", "og")
	project := addWork(t, base, session, csrf, "project", "og")
	seen := map[string]string{}
	for _, lang := range []string{"ru", "en", "uz"} {
		title := map[string]string{"ru": "Ёлка", "en": "Tree", "uz": "Öğil çoy"}[lang]
		publishNote(t, base, session, csrf, note, lang, title+" 1", "text")
		for i, work := range []string{kase, project} {
			writeWork(t, base, session, csrf, work, lang, title+[]string{" 2", " 3"}[i])
			if got := publishWork(t, base, session, csrf, work, lang); got != http.StatusSeeOther {
				t.Fatalf("publish %s %s = %d, want 303", work, lang, got)
			}
		}
		for _, path := range []string{"/", "/blog/", "/blog/og", "/cases/og", "/projects/og"} {
			address := ogOf(t, base+"/"+lang+path)
			if b := served(t, base+address).Bounds(); b.Dx() != 1200 || b.Dy() != 630 {
				t.Errorf("OG picture of /%s%s is %v, want 1200x630", lang, path, b)
			}
			_, file := page(t, base+address)
			if other, ok := seen[file]; ok {
				t.Errorf("/%s%s has the same OG picture as %s", lang, path, other)
			}
			seen[file] = "/" + lang + path
		}
	}

	before := ogOf(t, base+"/en/blog/og")
	publishNote(t, base, session, csrf, note, "en", "New title", "text")
	if ogOf(t, base+"/en/blog/og") == before {
		t.Error("a new title keeps the address of the old OG picture, so social networks would show the old one")
	}
	if got := postForm(t, base, session, csrf, "/admin/"+note+"/unpublish", url.Values{"lang": {"en"}}); got != http.StatusSeeOther {
		t.Fatalf("unpublish = %d, want 303", got)
	}
	exp := addRecord(t, base, session, csrf)
	writeRecord(t, base, session, csrf, exp, "Secret", "ru", "en", "uz")
	for _, path := range []string{"/og/en/" + note + ".png", "/og/en/" + exp + ".png", "/og/en/contacts.png", "/og/de/hero.png", "/og/en/case-99.png", "/og/en/hero"} {
		if code, _ := page(t, base+path); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, code)
		}
	}
	if _, body := send(t, "GET", base+"/admin/"+note+"/en/preview", session, nil); ogImage.MatchString(body) {
		t.Error("the preview of a draft names an OG picture that is not on the site")
	}
}

func TestLongTitleFitsOGPicture(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	note := addNote(t, base, session, csrf, "long", "2026-03-05", "a, b, c")
	for name, title := range map[string]string{
		"a sentence":    strings.Repeat("Автоматизирую всё, что повторяется дважды, ", 8),
		"one long word": strings.Repeat("Öğşç", 40),
	} {
		var pictures []string
		for _, last := range []string{"А", "Ж"} { // a cut title would lose its end and look the same
			publishNote(t, base, session, csrf, note, "ru", title+last, "text")
			address := ogOf(t, base+"/ru/blog/long")
			_, file := page(t, base+address)
			pictures = append(pictures, file)
			img := served(t, base+address)
			ground := color.RGBAModel.Convert(img.At(0, 0))
			for y := range 630 {
				for x := range 1200 {
					if (x < 60 || x >= 1140 || y < 50 || y >= 590) && color.RGBAModel.Convert(img.At(x, y)) != ground {
						t.Fatalf("%s runs into the margin at %d,%d", name, x, y)
					}
				}
			}
		}
		if pictures[0] == pictures[1] {
			t.Errorf("%s is cut: its last letter is not on the picture", name)
		}
	}
}

func TestOwnOGPictureReplacesTheAutomatic(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := publishedHero(t, base)
	address := uploaded(t, base, session, csrf, "", jpegOf(t, halves(1200, 630)))
	note := addNote(t, base, session, csrf, "own", "2026-03-05", "a, b, c")
	save := func(entry, lang, og string) {
		t.Helper()
		h := heroes[lang]
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/"+lang, url.Values{
			"title": {h.title}, "name": {h.name}, "subtitle": {h.subtitle}, "body": {"text"}, "og": {og}}); got != http.StatusSeeOther {
			t.Fatalf("save %s %s = %d, want 303", entry, lang, got)
		}
	}
	for _, c := range []struct{ entry, page string }{{note, "/ru/blog/own"}, {"hero", "/ru/"}} {
		// The code from the Images page, the bare address and the full one all do.
		for _, og := range []string{"![](" + address + ")", address, "https://amiryusupov.uz" + address} {
			save(c.entry, "ru", og)
			if got := publishWork(t, base, session, csrf, c.entry, "ru"); got != http.StatusSeeOther {
				t.Fatalf("publish %s with its own OG picture %q = %d, want 303", c.entry, og, got)
			}
			if got := ogOf(t, base+c.page); got != address {
				t.Errorf("OG picture of %s = %q, want the uploaded %q", c.page, got, address)
			}
		}
		for _, og := range []string{"https://evil.example/a.png", "/img/none.jpg", "/img/ffffffffffffffff.jpg", "/admin/"} {
			save(c.entry, "ru", og)
			res, body := send(t, "POST", base+"/admin/"+c.entry+"/publish", session, url.Values{"csrf": {csrf}, "lang": {"ru"}})
			if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, "OG-картинка") {
				t.Errorf("publish %s with OG %q = %d, want 422 that names the field", c.entry, og, res.StatusCode)
			}
			_, queue := send(t, "GET", base+"/admin/review", session, nil)
			action := regexp.MustCompile(`/admin/review/` + c.entry + `/ru/\d+/publish`).FindString(queue)
			if res, _ := post(t, base, action, session, csrf); res.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("publish %s with OG %q from the queue = %d, want 422", c.entry, og, res.StatusCode)
			}
		}
		save(c.entry, "ru", "")
		if got := publishWork(t, base, session, csrf, c.entry, "ru"); got != http.StatusSeeOther {
			t.Fatalf("publish %s without its own OG picture = %d, want 303", c.entry, got)
		}
		if got := ogOf(t, base+c.page); !strings.HasPrefix(got, "/og/ru/") {
			t.Errorf("OG picture of %s = %q, want the automatic one again", c.page, got)
		}
	}
}

// The tails of Ş and Ç must not touch the marks of Ö and Ğ on the next line.
func TestOGLinesDoNotTouch(t *testing.T) {
	picture, err := drawOG("ŞÇŞÇŞÇŞÇŞÇŞÇŞÇ ÖĞÖĞÖĞÖĞÖĞÖĞÖĞ", "-")
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(picture))
	if err != nil {
		t.Fatal(err)
	}
	bands, inked := 0, false // runs of rows with ink: the first line, the marks of the second, its letters
	for y := range 500 {
		ink := false
		for x := range 1200 {
			r, _, _, _ := img.At(x, y).RGBA()
			ink = ink || r > 0x4000
		}
		if ink && !inked {
			bands++
		}
		inked = ink
	}
	if bands != 3 {
		t.Errorf("the title has %d separate bands, want 3", bands)
	}
}

func TestOGFontsHaveEveryLetter(t *testing.T) {
	for name, f := range map[string]*sfnt.Font{"sofia": titleFont, "golos": nameFont} {
		for _, r := range "ÖöĞğŞşÇçʼ’—–«»…№АЯЁёЪъ AZaz09" {
			if i, err := f.GlyphIndex(nil, r); err != nil || i == 0 {
				t.Errorf("%s lacks %q (%v)", name, r, err)
			}
		}
	}
}
