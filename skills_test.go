package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// addSkill adds a Skill and returns its entry, "skill-<id>".
func addSkill(t *testing.T, base string, session *http.Cookie, csrf string) string {
	t.Helper()
	res, body := send(t, "POST", base+"/admin/skills", session, url.Values{"csrf": {csrf}})
	entry, ok := strings.CutPrefix(res.Header.Get("Location"), "/admin/")
	entry, _, _ = strings.Cut(entry, "/")
	if res.StatusCode != http.StatusSeeOther || !ok {
		t.Fatalf("add Skill = %d %q, want 303 to its editor:\n%s", res.StatusCode, res.Header.Get("Location"), body)
	}
	return entry
}

// writeSkill saves the Skill's name in the given languages, name plus the language.
func writeSkill(t *testing.T, base string, session *http.Cookie, csrf, entry, name string, langs ...string) {
	t.Helper()
	for _, lang := range langs {
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/"+lang, url.Values{"skill": {name + " " + lang}}); got != http.StatusSeeOther {
			t.Fatalf("save %s %s = %d, want 303", entry, lang, got)
		}
	}
}

// linkSkill ties the Skill to exactly these Cases and Projects and returns the status.
func linkSkill(t *testing.T, base string, session *http.Cookie, csrf, entry string, works ...string) int {
	t.Helper()
	form := url.Values{}
	for _, w := range works {
		form.Add("work", workID(w))
	}
	return postForm(t, base, session, csrf, "/admin/skills/"+workID(entry)+"/works", form)
}

// litBy lists the titles of the panel records that the button of the Skill called name points at; ok is false without a button.
func litBy(t *testing.T, home, name string) (titles []string, ok bool) {
	t.Helper()
	m := regexp.MustCompile(`<button[^>]* data-works="([^"]*)"[^>]*>` + regexp.QuoteMeta(name) + `</button>`).FindStringSubmatch(home)
	if m == nil {
		return nil, false
	}
	for _, id := range strings.Fields(m[1]) {
		li := regexp.MustCompile(`<li id="work-` + id + `"><div><h3>([^<]*)</h3>`).FindStringSubmatch(home)
		if li == nil {
			t.Fatalf("the Skill %q points at record %s, which is not in the panel", name, id)
		}
		titles = append(titles, li[1])
	}
	return titles, true
}

func TestSkillPublishesOnlyWithRUENandUZ(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	cs := addWork(t, base, session, csrf, "case", "el-yor")
	for _, lang := range langs {
		writeWork(t, base, session, csrf, cs, lang, "El.Yor")
		publishWork(t, base, session, csrf, cs, lang)
	}
	for _, missing := range langs {
		entry := addSkill(t, base, session, csrf)
		linkSkill(t, base, session, csrf, entry, cs)
		name := "Аналитика без " + missing
		for _, lang := range langs {
			if lang != missing {
				writeSkill(t, base, session, csrf, entry, name, lang)
			}
		}
		res, body := send(t, "POST", base+"/admin/"+entry+"/publish", session, url.Values{"csrf": {csrf}})
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Не заполнено: "+strings.ToUpper(missing)) {
			t.Errorf("publish without %s = %d, want 422 that names it", missing, res.StatusCode)
		}
		for _, lang := range langs {
			if strings.Contains(homeHTML(t, base, lang), name) {
				t.Errorf("the Skill without %s is on /%s/", missing, lang)
			}
		}
		writeSkill(t, base, session, csrf, entry, name, missing)
		if got := postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil); got != http.StatusSeeOther {
			t.Fatalf("publish with every language = %d, want 303", got)
		}
		for _, lang := range langs {
			if _, ok := litBy(t, homeHTML(t, base, lang), name+" "+lang); !ok {
				t.Errorf("the published Skill is not on /%s/", lang)
			}
		}
	}
}

func TestSkillPointsAtItsCasesAndProjectsInPanel(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	cs := addWork(t, base, session, csrf, "case", "service-intelligence")
	pr := addWork(t, base, session, csrf, "project", "tonyos")
	other := addWork(t, base, session, csrf, "project", "daraja")
	for entry, title := range map[string]string{cs: "Service Intelligence", pr: "TonyOS", other: "Daraja"} {
		writeWork(t, base, session, csrf, entry, "ru", title)
		publishWork(t, base, session, csrf, entry, "ru")
	}
	writeWork(t, base, session, csrf, pr, "en", "TonyOS")
	publishWork(t, base, session, csrf, pr, "en")

	entry := addSkill(t, base, session, csrf)
	writeSkill(t, base, session, csrf, entry, "Go", langs...)
	postForm(t, base, session, csrf, "/admin/"+entry+"/publish", nil)
	if _, ok := litBy(t, homeHTML(t, base, "ru"), "Go ru"); ok {
		t.Error("a Skill used nowhere is on the site: its button would light nothing")
	}

	if got := linkSkill(t, base, session, csrf, entry, cs, pr); got != http.StatusSeeOther {
		t.Fatalf("link = %d, want 303", got)
	}
	check := func(lang, want string) {
		t.Helper()
		titles, _ := litBy(t, homeHTML(t, base, lang), "Go "+lang)
		if got := strings.Join(titles, ", "); got != want {
			t.Errorf("/%s/: the Skill lights %q, want %q", lang, got, want)
		}
	}
	check("ru", "Service Intelligence, TonyOS")
	check("en", "TonyOS") // the Case has no EN Translation
	check("uz", "")
	if _, list := send(t, "GET", base+"/admin/skills", session, nil); strings.Count(list, " checked") != 2 {
		t.Errorf("the admin does not show the two links:\n%s", list)
	}

	// Saving replaces the links; deleting a record removes its link.
	linkSkill(t, base, session, csrf, entry, pr, other)
	check("ru", "TonyOS, Daraja")
	postForm(t, base, session, csrf, "/admin/works/"+workID(other)+"/delete", url.Values{"confirm": {"1"}})
	check("ru", "TonyOS")

	// The token may come in a header instead of the form; the links still count.
	req, err := http.NewRequest("POST", base+"/admin/skills/"+workID(entry)+"/works", strings.NewReader("work="+workID(cs)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(session)
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	check("ru", "Service Intelligence")

	if got := postForm(t, base, session, csrf, "/admin/skills/999999/works", nil); got != http.StatusNotFound {
		t.Errorf("link an unknown Skill = %d, want 404", got)
	}
	if got := postForm(t, base, session, csrf, "/admin/skill-999999/ru", url.Values{"skill": {"x"}}); got != http.StatusNotFound {
		t.Errorf("save an unknown Skill = %d, want 404", got)
	}
}

func TestSkillPreviewShowsDraftBeforeLinks(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	entry := addSkill(t, base, session, csrf)
	writeSkill(t, base, session, csrf, entry, "Переговоры", "ru")
	if _, preview := send(t, "GET", base+"/admin/"+entry+"/ru/preview", session, nil); !strings.Contains(preview, "Переговоры ru") {
		t.Error("the preview does not show the draft Skill")
	}
}
