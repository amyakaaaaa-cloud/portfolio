package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCleanCoverKeepsShapesAlone(t *testing.T) {
	got, err := cleanCover(`<svg onload="alert(1)"><style>*{}</style><script>alert(1)</script><g transform="scale(9)">` +
		`<rect class="f" x="10" y="20" width="30" height="40" onclick="alert(1)" fill="url(https://e.example)"/>` +
		`<path class="evil" d="M1 2h3"/><path d="M1 2&quot;/>&lt;script>"/></g><image href="https://e.example/x.png"/><a href="javascript:x"><circle cx="1" cy="2" r="3"/></a></svg>`)
	want := `<rect pathLength="1" class="f" x="10" y="20" width="30" height="40"/><path pathLength="1" d="M1 2h3"/><path pathLength="1"/><circle pathLength="1" cx="1" cy="2" r="3"/>`
	if err != nil || got != want {
		t.Errorf("cleanCover = %q, %v\nwant %q", got, err, want)
	}
	for _, bad := range []string{"", "a robot", "<text>hi</text>", strings.Repeat(`<circle cx="1" cy="2" r="3"/>`, 500)} {
		if got, err := cleanCover(bad); err == nil {
			t.Errorf("cleanCover(%.20q) = %.40q, want an error", bad, got)
		}
	}
}

func TestTonysCoverWaitsForTheOwner(t *testing.T) {
	code, answer := http.StatusOK, `{"svg":"<circle class=\"a\" cx=\"77\" cy=\"88\" r=\"9\"/><script>alert(1)</script>"}`
	base, asked := tonyApp(t, func() (int, string) { return code, answer })
	session, csrf := editor(t, base)
	entry := addNote(t, base, session, csrf, "robot", "2026-03-05", "a, b, c")
	cover := "/admin/notes/" + workID(entry) + "/cover"
	if got := postForm(t, base, session, csrf, cover, nil); got != http.StatusUnprocessableEntity {
		t.Errorf("a cover for a Note without text = %d, want 422", got)
	}
	publishNote(t, base, session, csrf, entry, "ru", "Про робота", "Текст.")

	const drawn = `cx="77" cy="88"`
	if got := postForm(t, base, session, csrf, cover, url.Values{"hint": {"робот с кубиком"}}); got != http.StatusSeeOther {
		t.Fatalf("draw = %d, want 303", got)
	}
	if !strings.Contains(*asked, "Про робота") || !strings.Contains(*asked, "робот с кубиком") {
		t.Errorf("Tony did not get the text and the wish: %s", *asked)
	}
	if _, body := send(t, "GET", base+"/admin/notes", session, nil); !strings.Contains(body, drawn) || strings.Contains(body, "alert(1)") {
		t.Error("the admin should show the drawing without the script")
	}
	if _, body := page(t, base+"/ru/blog/robot"); strings.Contains(body, drawn) {
		t.Fatal("Tony's drawing reached the site before the owner's approval")
	}
	for range 2 { // the second press changes nothing
		if got := postForm(t, base, session, csrf, cover+"/publish", nil); got != http.StatusSeeOther {
			t.Fatalf("publish the cover = %d, want 303", got)
		}
	}
	for _, path := range []string{"/ru/blog/robot", "/ru/blog/", "/ru/blog/tag/a"} {
		if _, body := page(t, base+path); !strings.Contains(body, drawn) || strings.Contains(body, "alert(1)") {
			t.Errorf("%s lacks the cover", path)
		}
	}

	for _, bad := range []struct {
		code   int
		answer string
	}{{http.StatusPaymentRequired, ""}, {http.StatusOK, `{"svg":"cannot draw"}`}} {
		code, answer = bad.code, bad.answer
		if got := postForm(t, base, session, csrf, cover, nil); got != http.StatusBadGateway {
			t.Errorf("a failed drawing = %d, want 502", got)
		}
	}
	if _, body := page(t, base+"/ru/blog/robot"); !strings.Contains(body, drawn) {
		t.Error("a failure lost the cover on the site")
	}
	if got := postForm(t, base, session, "wrong", cover, nil); got != http.StatusForbidden {
		t.Errorf("draw without the CSRF token = %d, want 403", got)
	}
}

func TestBoardCalendarContentsAndRelated(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "far", "2026-06-07", "x, y, z"), "ru", "Title far", "text")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "near", "2026-01-31", "a, y, z"), "ru", "Title near", "text")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "same", "2026-01-30", "a, b, z"), "ru", "Title same", "text")
	publishNote(t, base, session, csrf, addNote(t, base, session, csrf, "this", "2026-03-01", "a, b, c"), "ru", "Title this", "## Раз\n\ntext\n\n## Два `код` & <b>\n\ntext")

	_, body := page(t, base+"/ru/blog/")
	// The latest month is open, months without Notes are left out; June 1, 2026 is a Monday, March 1 a Sunday.
	inOrder(t, body, `<div class="month"><p aria-live="polite">Июнь 2026</p>`, `>вс</span><span>1</span>`, `href="/ru/blog/far" title="Title far" aria-label="7: Title far">7</a>`, `<span>30</span></div>`,
		`<div class="month" hidden><p aria-live="polite">Март 2026</p>`, `>вс</span>`+strings.Repeat("<span></span>", 6)+`<a href="/ru/blog/this"`,
		`<div class="month" hidden><p aria-live="polite">Январь 2026</p>`, `href="/ru/blog/same"`, `href="/ru/blog/near"`)
	if strings.Contains(body, "Май 2026") {
		t.Error("the calendar has a month without Notes")
	}
	if !strings.Contains(body, `href="/ru/blog/rss.xml">RSS`) {
		t.Error("the board lost the link to RSS")
	}

	_, body = page(t, base+"/ru/blog/this")
	inOrder(t, body, `<a href="#part-1">Раз</a><a href="#part-2">Два код &amp; </a>`, `<h2 id="part-1">Раз</h2>`, `<h2 id="part-2">Два <code>код</code>`,
		`<h3>Title same</h3>`, `<h3>Title near</h3>`)
	if strings.Contains(body, "<h3>Title far</h3>") || strings.Contains(body, "<h3>Title this</h3>") {
		t.Error("want the two other Notes with the most common tags")
	}
}
