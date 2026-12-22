package main

import (
	"cmp"
	"context"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const langCookie = "lang"

// langs are the site's languages; the first is the fallback.
var langs = []string{"ru", "en", "uz"}

// preferredLang picks the supported language with the highest q in an Accept-Language header, else RU.
func preferredLang(header string) string {
	best, bestQ := langs[0], 0.0
	for part := range strings.SplitSeq(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			var err error
			if q, err = strconv.ParseFloat(v, 64); err != nil {
				continue
			}
		}
		primary, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if q > bestQ && slices.Contains(langs, primary) {
			best, bestQ = primary, q
		}
	}
	return best
}

var sitePages = template.Must(template.New("").Funcs(siteFuncs).Parse(`
{{define "top"}}<!DOCTYPE html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">{{if .NoIndex}}<meta name="robots" content="noindex">{{end}}<title>{{.Title}}</title>
<meta property="og:title" content="{{.Title}}">
<meta property="og:type" content="{{if eq .Template "note"}}article{{else}}website{{end}}">
<meta property="og:locale" content="{{.Labels.Locale}}">
<meta property="og:site_name" content="{{.Labels.Owner}}">
{{with .Description}}<meta name="description" content="{{.}}">
<meta property="og:description" content="{{.}}">
{{end}}{{with .OG}}<meta property="og:image" content="{{.}}">
{{end}}{{with .Canonical}}<link rel="canonical" href="{{.}}">
<meta property="og:url" content="{{.}}">
{{end}}{{range .Alternates}}<link rel="alternate" hreflang="{{.Lang}}" href="{{origin}}{{.Path}}">
{{end}}{{if and .Canonical (eq .Template "home")}}<link rel="alternate" hreflang="x-default" href="{{origin}}/">
{{end}}{{with .Schema}}<script type="application/ld+json">{{.}}</script>
{{end}}<link rel="alternate" type="application/rss+xml" href="/{{.Lang}}/blog/rss.xml">
<script>try{const t=localStorage.getItem("theme");if(t)document.documentElement.dataset.theme=t}catch{}</script>
<style>
:root{--bg:#e4e4e2;--ink:#0b0b0b;--muted:#565654;--rule:#b9b9b6;--accent:#c4230f;color-scheme:light}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){--bg:#0b0b0b;--ink:#fff;--muted:#a3a3a3;--rule:#333;--accent:#ff3b24;color-scheme:dark}}
:root[data-theme=dark]{--bg:#0b0b0b;--ink:#fff;--muted:#a3a3a3;--rule:#333;--accent:#ff3b24;color-scheme:dark}
html{scroll-behavior:smooth}
body{margin:0;background:var(--bg);color:var(--ink);font-family:"Golos Text",system-ui,sans-serif;font-size:18px;line-height:1.5}
a{color:inherit}
header{position:sticky;top:0;z-index:5;display:flex;flex-wrap:wrap;gap:12px 32px;align-items:center;justify-content:space-between;padding:16px 5vw;background:var(--bg);border-bottom:1px solid var(--rule)}
header nav{display:flex;flex-wrap:wrap;gap:8px clamp(14px,3vw,40px)}
header a{text-decoration:none}header a:hover{text-decoration:underline}
header button{font:inherit;color:inherit;background:none;border:1px solid var(--rule);border-radius:999px;padding:2px 14px;cursor:pointer}
[id]{scroll-margin-top:80px}
.portrait{display:block;width:min(320px,60vw);margin:32px 0;fill:var(--muted)}
main>section,main>article{padding:0 5vw}
.btn{display:inline-block;padding:10px 20px;border:1px solid var(--ink);text-decoration:none}
.btn:first-child{background:var(--accent);border-color:var(--accent);color:var(--bg)}
header [aria-current]{color:var(--accent)}
.offers{display:inline-block;margin:0;padding:4px 14px;border:1px solid var(--accent);border-radius:999px;color:var(--accent)}
main>section.contacts{padding:14vh 5vw;background:var(--accent);color:var(--bg)}
.contacts .offers{border-color:currentColor;color:inherit}
.contacts a:focus-visible{outline:2px solid var(--ink)}
.contacts ul{list-style:none;padding:0;display:flex;flex-wrap:wrap;gap:8px 1.2em;font-size:clamp(20px,2vw,30px)}
.track{display:flex;gap:16px;overflow-x:auto;scroll-snap-type:x mandatory;list-style:none;padding:0}
.track li{flex:0 0 min(80vw,320px);scroll-snap-align:start}
.creed{list-style:none;padding:0}
.creed li{min-height:100vh;min-height:100svh;display:flex;flex-direction:column;justify-content:center}
.track li,.creed li{animation:rise .6s ease-out both}
@keyframes rise{from{opacity:0;transform:translateY(24px)}}
.works{list-style:none;padding:0}
.works li{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,2fr);gap:8px 32px;padding:24px 0;border-top:1px solid var(--rule)}
@media (max-width:700px){.works li{grid-template-columns:1fr}}
.skills{display:flex;flex-wrap:wrap;gap:8px}
.skills button{font:inherit;color:inherit;background:none;border:1px solid var(--rule);padding:6px 14px;cursor:pointer}
.skills button[aria-pressed=true]{background:var(--accent);border-color:var(--accent);color:var(--bg)}
.works li{transition:opacity .3s}
.works.pick li:not(.lit){opacity:.4}
.works .lit{border-top-color:var(--accent)}.works .lit h3{color:var(--accent)}
.mark,.off,dt{color:var(--muted)}
.notes{list-style:none;padding:0}.notes li{padding:16px 0;border-top:1px solid var(--rule)}
.note{max-width:72ch}article img{max-width:100%;height:auto}article small.mark{margin-bottom:1.2em}.note pre,.note table{display:block;overflow-x:auto}
.work{max-width:72ch}.work p{white-space:pre-line}.work .shots p{white-space:normal}
dl{display:grid;grid-template-columns:max-content 1fr;gap:4px 16px}dd{margin:0}
@media (prefers-reduced-motion:reduce){html{scroll-behavior:auto}*,*::before,*::after{animation:none!important;transition:none!important}}
</style></head><body>{{end}}

{{define "switch"}}<nav aria-label="Язык / Language / Til">
{{- range .Switch}} {{if .Missing}}<span class="off" aria-disabled="true">{{.Lang}} <small>{{$.Labels.NoTranslation}}</small></span>
{{- else}}<a href="{{.Href}}" rel="nofollow" hreflang="{{.Lang}}"{{if eq .Lang $.Lang}} aria-current="true"{{end}}>{{.Lang}}</a>{{end}}{{end}}
</nav><button id="theme" type="button" hidden>{{.Labels.Theme}}</button></header>{{end}}

{{define "facts"}}<dl><dt>{{.Labels.Role}}</dt><dd>{{.Text.role}}</dd><dt>{{.Labels.Years}}</dt><dd>{{.Text.years}}</dd>
<dt>{{.Labels.Stack}}</dt><dd>{{.Text.stack}}</dd><dt>{{.Labels.Status}}</dt><dd>{{.Text.status}}</dd></dl>{{end}}

{{define "bottom"}}<script>{const b=document.getElementById("theme"),d=document.documentElement;const dark=()=>(d.dataset.theme||(matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light"))==="dark";
b.hidden=false;b.setAttribute("aria-pressed",dark());b.onclick=()=>{
const t=dark()?"light":"dark";d.dataset.theme=t;b.setAttribute("aria-pressed",t==="dark");try{localStorage.setItem("theme",t)}catch{}}}</script>
</body></html>{{end}}

{{define "work"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}"><a href="/{{.Lang}}/#works">{{.Labels.Works}}</a></nav>
{{template "switch" .}}
<main><article class="work">
<p class="mark">{{if eq .Kind "case"}}{{.Labels.ForWork}}{{else}}{{.Labels.Personal}}{{end}}</p>
<h1>{{.Text.title}}</h1>
{{template "facts" .}}
{{with .Text.images}}<div class="shots">{{markdown . $.Lang}}</div>{{end}}
{{if eq .Kind "case"}}<h2>{{.Labels.Task}}</h2><p>{{.Text.task}}</p><h2>{{.Labels.Actions}}</h2><p>{{.Text.actions}}</p><h2>{{.Labels.Result}}</h2><p>{{.Text.result}}</p>
{{- else}}<h2>{{.Labels.Why}}</h2><p>{{.Text.why}}</p><h2>{{.Labels.Features}}</h2><p>{{.Text.features}}</p><h2>{{.Labels.Design}}</h2><p>{{.Text.design}}</p>{{end}}
</article></main>
{{template "bottom" .}}{{end}}

{{define "tags"}}{{range .Tags}} <a href="/{{$.Lang}}/blog/tag/{{.}}" rel="tag">#{{.}}</a>{{end}}{{end}}

{{define "notes"}}<ol class="notes">
{{range .Notes}}<li><time class="mark" datetime="{{.Day.Format "2006-01-02"}}">{{.Day.Format $.Labels.DayFormat}}</time> <a href="/{{$.Lang}}/blog/{{.Slug}}">{{.Text.title}}</a></li>
{{end}}</ol>{{end}}

{{define "note"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}"><a href="/{{.Lang}}/">Amir Yusupov</a><a href="/{{.Lang}}/blog/">{{.Labels.Blog}}</a></nav>
{{template "switch" .}}
<main><article class="note">
<h1>{{.Text.title}}</h1>
<p class="mark"><time datetime="{{.Day.Format "2006-01-02"}}">{{.Day.Format .Labels.DayFormat}}</time>{{template "tags" .}}</p>
{{markdown .Text.body .Lang}}
</article></main>
{{template "bottom" .}}{{end}}

{{define "blog"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}"><a href="/{{.Lang}}/">Amir Yusupov</a>{{if .Blog}}<a href="/{{.Lang}}/blog/"{{if not .Tag}} aria-current="page"{{end}}>{{.Labels.Blog}}</a>{{end}}</nav>
{{template "switch" .}}
<main><section><h1>{{if .Tag}}#{{.Tag}}{{else}}{{.Labels.Blog}}{{end}}</h1>
{{if .Notes}}{{template "notes" .}}{{else}}<p>{{.Labels.NoNotes}}</p>{{end}}
<p><a href="/{{.Lang}}/blog/rss.xml">RSS</a></p></section></main>
{{template "bottom" .}}{{end}}

{{define "home"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}">
{{- if .Path}}<a href="#path">{{.Labels.Path}}</a>{{end -}}
{{- if or .Works .Skills}}<a href="#works">{{.Labels.Works}}</a>{{end -}}
{{- if .Principles}}<a href="#principles">{{.Labels.Principles}}</a>{{end -}}
{{- if .Notes}}<a href="/{{.Lang}}/blog/">{{.Labels.Blog}}</a>{{end -}}
{{- if .Contacts}}<a href="#contacts">{{.Labels.Contacts}}</a>{{end -}}
</nav>{{template "switch" .}}
<main>
{{with .Hero}}<section class="hero" id="top">
{{/* shortcut: a drawn placeholder until the Images module serves the real portrait. */ -}}
<svg class="portrait" viewBox="0 0 600 700" role="img" aria-label="{{.name}}"><circle cx="300" cy="230" r="130"/><path d="M60 700c0-170 110-280 240-280s240 110 240 280z"/></svg>
<div><p>{{.name}}</p>
<h1>{{.title}}</h1>
<p>{{.subtitle}}</p>
{{if $.Open}}<p class="offers">{{$.Labels.Open}}</p>{{end}}
<p><a class="btn" href="#contacts">{{$.Labels.Contact}}</a> <a class="btn" href="/{{$.Lang}}/resume.pdf">{{$.Labels.Resume}}</a></p></div>
</section>{{end}}
{{with .Path}}<section class="path" id="path"><h2>{{$.Labels.Path}}</h2><ol class="track">
{{range .}}<li><b>{{.when}}</b><h3>{{.title}}</h3><p>{{.text}}</p></li>
{{end}}</ol></section>{{end}}
{{if or .Works .Skills}}<section id="works"><h2>{{.Labels.Works}}</h2>
{{with .Skills}}<p id="skills-hint">{{$.Labels.Skills}}</p>
<div class="skills" role="group" aria-labelledby="skills-hint">{{range .}}<button type="button" aria-pressed="false" data-works="{{range .Works}}{{.}} {{end}}">{{.Name}}</button>
{{end}}</div><p id="used-in" role="status" data-label="{{$.Labels.UsedIn}}"></p>{{end}}
<ol class="works">
{{range .Works}}<li id="work-{{.ID}}"><div><h3>{{.Text.title}}</h3><p class="mark">{{if eq .Kind "case"}}{{$.Labels.ForWork}}{{else}}{{$.Labels.Personal}}{{end}}</p></div>
<div><p>{{.Text.summary}}</p>{{template "facts" (card $.Labels .Text)}}<p><a href="/{{$.Lang}}/{{.Kind}}s/{{.Slug}}">{{$.Labels.More}}</a></p></div></li>
{{end}}</ol></section>{{end}}
{{if .Skills}}<script>{const bs=document.querySelectorAll(".skills button"),list=document.querySelector(".works"),st=document.getElementById("used-in");
bs.forEach(b=>b.onclick=()=>{const on=b.getAttribute("aria-pressed")!=="true",ids=b.dataset.works.split(" "),names=[];
bs.forEach(o=>o.setAttribute("aria-pressed",on&&o===b));list.classList.toggle("pick",on);
for(const li of list.children){const lit=on&&ids.includes(li.id.slice(5));li.classList.toggle("lit",lit);if(lit)names.push(li.querySelector("h3").textContent)}
st.textContent=names.length?st.dataset.label+": "+names.join(", "):""})}</script>{{end}}
{{with .Principles}}<section class="principles" id="principles"><h2>{{$.Labels.Principles}}</h2><ol class="creed">
<li><h3>{{.title1}}</h3><p>{{.text1}}</p></li>
<li><h3>{{.title2}}</h3><p>{{.text2}}</p></li>
<li><h3>{{.title3}}</h3><p>{{.text3}}</p></li>
</ol></section>{{end}}
{{if .Notes}}<section id="notes"><h2>{{.Labels.LastNotes}}</h2>{{template "notes" .}}
<p><a href="/{{.Lang}}/blog/">{{.Labels.AllNotes}}</a></p></section>{{end}}
{{with .Contacts}}<section class="contacts" id="contacts"><h2>{{$.Labels.Contacts}}</h2>
{{if $.Open}}<p class="offers">{{$.Labels.Open}}</p>{{end}}
<p>{{.text}}</p>
<ul>
<li><a href="{{web .telegram}}">Telegram</a></li>
<li><a href="mailto:{{.email}}" aria-label="{{$.Labels.Email}}">{{.email}}</a></li>
<li><a href="tel:{{dial .phone}}" aria-label="{{$.Labels.Phone}}">{{.phone}}</a></li>
<li><a href="{{web .linkedin}}">{{if hh .linkedin}}hh{{else}}LinkedIn{{end}}</a></li>
<li><a href="{{web .github}}">GitHub</a></li>
</ul></section>{{end}}
</main>
{{template "bottom" .}}{{end}}
`))

// siteFuncs format addresses and Contacts for links.
var siteFuncs = template.FuncMap{
	"origin": func() string { return siteOrigin },
	"dial":   dial,
	// web adds https:// to a link typed without a scheme, so it does not turn into a path on this site.
	"web":      web,
	"markdown": func(src, lang string) (template.HTML, error) { return renderMarkdown(src, lang, "") },
	// card hands the facts template a record of the Home panel.
	"card": func(l labels, f fields) any {
		return struct {
			Labels labels
			Text   fields
		}{l, f}
	},
	// hh says the LinkedIn/hh link points at hh rather than LinkedIn.
	"hh": func(link string) bool {
		u, err := url.Parse(web(link))
		return err == nil && (strings.HasPrefix(u.Hostname(), "hh.") || strings.Contains(u.Hostname(), ".hh."))
	},
}

// dial keeps the digits and a leading + of a phone number, for a tel: link.
func dial(phone string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '+' {
			return r
		}
		return -1
	}, phone)
}

func web(link string) string {
	if strings.Contains(link, "://") {
		return link
	}
	return "https://" + link
}

// labels are the site's own words, which live in code rather than in Content.
type labels struct {
	Contact, Resume, Path, Principles, Contacts, Open, Menu, Theme, Email, Phone string
	Works, Personal, ForWork, More, NoTranslation, Role, Years, Stack, Status    string
	Task, Actions, Result, Why, Features, Design, Skills, UsedIn                 string
	Blog, LastNotes, AllNotes, NoNotes                                           string
	Experience, SkillList                                                        string // headings of the Résumé PDF
	Demo, Concept                                                                string // captions of pictures
	DayFormat                                                                    string // a time layout
	Owner                                                                        string // the owner's name, which ends page titles
	HomeTitle                                                                    string // the Home title after the name
	Locale                                                                       string // for Open Graph
}

var siteLabels = map[string]labels{
	"ru": {Contact: "Связаться", Resume: "Резюме PDF", Path: "Путь", Principles: "Принципы", Contacts: "Контакты",
		Open: "Открыт к предложениям", Menu: "Разделы", Theme: "Тема", Email: "Почта", Phone: "Телефон",
		Works: "Проекты и кейсы", Personal: "Личное", ForWork: "Для работы", More: "Подробнее", NoTranslation: "нет перевода",
		Role: "Роль", Years: "Годы", Stack: "Стек", Status: "Статус",
		Task: "Задача", Actions: "Действия", Result: "Результат", Why: "Зачем сделал", Features: "Что умеет", Design: "Как устроен",
		Skills: "Навыки: нажмите, чтобы увидеть, где применял", UsedIn: "Применял здесь",
		Blog: "Заметки", LastNotes: "Последние заметки", AllNotes: "Все заметки", NoNotes: "Заметок пока нет.", Experience: "Опыт", SkillList: "Навыки", Demo: "демо-данные", Concept: "концепт", DayFormat: "02.01.2006",
		Owner: "Амир Юсупов", HomeTitle: "автоматизация и управление IT-проектами", Locale: "ru_RU"},
	"en": {Contact: "Contact", Resume: "Résumé PDF", Path: "Path", Principles: "Principles", Contacts: "Contacts",
		Open: "Open to offers", Menu: "Sections", Theme: "Theme", Email: "Email", Phone: "Phone",
		Works: "Projects and cases", Personal: "Personal", ForWork: "For work", More: "Read more", NoTranslation: "no translation",
		Role: "Role", Years: "Years", Stack: "Stack", Status: "Status",
		Task: "Task", Actions: "Actions", Result: "Result", Why: "Why I built it", Features: "What it does", Design: "How it works",
		Skills: "Skills: press one to see where I used it", UsedIn: "Used in",
		Blog: "Notes", LastNotes: "Latest notes", AllNotes: "All notes", NoNotes: "No notes yet.", Experience: "Experience", SkillList: "Skills", Demo: "demo data", Concept: "concept", DayFormat: "Jan 2, 2006",
		Owner: "Amir Yusupov", HomeTitle: "automation and IT project management", Locale: "en_US"},
	"uz": {Contact: "Boğlanish", Resume: "Rezyume PDF", Path: "Yöl", Principles: "Tamoyillar", Contacts: "Kontaktlar",
		Open: "Takliflarga oçiq", Menu: "Bölimlar", Theme: "Mavzu", Email: "Poçta", Phone: "Telefon",
		Works: "Loyihalar va keyslar", Personal: "Şaxsiy", ForWork: "Iş uçun", More: "Batafsil", NoTranslation: "tarjima yöq",
		Role: "Rol", Years: "Yillar", Stack: "Stek", Status: "Holat",
		Task: "Vazifa", Actions: "Harakatlar", Result: "Natija", Why: "Nega qildim", Features: "Nima qila oladi", Design: "Qanday tuzilgan",
		Skills: "Könikmalar: qayerda qöllaganimni köriş uçun bosing", UsedIn: "Qöllangan joylar",
		Blog: "Qaydlar", LastNotes: "Söngi qaydlar", AllNotes: "Barça qaydlar", NoNotes: "Hozirça qaydlar yöq.", Experience: "Tajriba", SkillList: "Könikmalar", Demo: "demo maʼlumotlar", Concept: "konsept", DayFormat: "02.01.2006",
		Owner: "Amir Yusupov", HomeTitle: "avtomatlaştiriş va IT loyihalarni boşqariş", Locale: "uz_UZ"},
}

// langLink is one language in the header switcher; Missing: no Translation, shown inactive.
type langLink struct {
	Lang, Href string
	Path       string // the page itself; Href goes there through the switcher
	Missing    bool
}

// skillButton is one Skill above the Home panel.
type skillButton struct {
	Name  string
	Works []int64 // the panel records it lights, in the panel's order
}

type homePage struct {
	seo
	Lang, Title string
	Switch      []langLink
	Labels      labels
	Hero        fields        // nil until the Hero is published
	Path        []fields      // published records marked for the Path, in the owner's order
	Works       []workCard    // Cases and Projects published in this language, in the owner's order
	Skills      []skillButton // published Skills used in at least one record of Works
	Principles  fields        // nil until published
	Notes       []note        // the three latest published in this language
	Contacts    fields        // nil until published
	Open        bool          // the Плашка «Открыт к предложениям» is on
	OG          string        // the address of the OG picture, empty until the Hero is published and in a preview
	NoIndex     bool          // a draft shown to the owner, kept out of search
}

// recordPage is the page of one Case, Project or Note in one language.
type recordPage struct {
	seo
	Lang, Title, Kind string
	Switch            []langLink
	Labels            labels
	Text              fields    // nil: no Translation in this language, the page is a 404
	Day               time.Time // of a Note
	Tags              []string  // of a Note
	OG                string    // the address of the OG picture, empty in a preview
	NoIndex           bool
}

// Template names the template of the page.
func (homePage) Template() string { return "home" }

// Template names the template of the page.
func (p recordPage) Template() string {
	if p.Kind == "note" {
		return "note"
	}
	return "work"
}

// home gathers the Home page in lang from published Content; the entry named by draft shows its newest version instead.
func home(ctx context.Context, c content, lang, draft string) (homePage, error) {
	l := siteLabels[lang]
	p := homePage{Lang: lang, Title: l.Owner + " — " + l.HomeTitle, Labels: l, NoIndex: draft != ""}
	for _, l := range langs {
		p.Switch = append(p.Switch, langLink{Lang: l, Href: "/lang/" + l, Path: "/" + l + "/"})
	}
	text := func(entry string) (fields, error) {
		if entry != draft {
			return c.published(ctx, entry, lang)
		}
		f, st, err := c.draft(ctx, entry, lang)
		if st == statusNone {
			f = nil
		}
		return f, err
	}
	var err error
	if p.Hero, err = text("hero"); err != nil {
		return p, err
	}
	p.Title = cmp.Or(p.Hero["seo_title"], p.Title)
	p.Description = cmp.Or(withoutPhone(p.Hero["seo_description"]), snippet(p.Hero["subtitle"]))
	if draft == "" && p.Hero != nil {
		p.OG = ogAddress("hero", lang, p.Hero)
		p.address(lang, p.Switch) // the Hero is on the site in every language or in none
	}
	if p.Principles, err = text("principles"); err != nil {
		return p, err
	}
	if p.Contacts, err = text("contacts"); err != nil {
		return p, err
	}
	if p.Works, err = c.publishedWorks(ctx, lang); err != nil {
		return p, err
	}
	if p.Notes, err = c.publishedNotes(ctx, lang, ""); err != nil {
		return p, err
	}
	p.Notes = p.Notes[:min(3, len(p.Notes))]
	skills, err := c.skills(ctx)
	if err != nil {
		return p, err
	}
	for _, s := range skills {
		b := skillButton{}
		for _, w := range p.Works {
			if s.UsedIn(w.ID) {
				b.Works = append(b.Works, w.ID)
			}
		}
		if b.Works == nil && s.Entry() != draft { // its button would light nothing; its own preview still shows it
			continue
		}
		f, err := text(s.Entry())
		if err != nil {
			return p, err
		}
		if f != nil {
			b.Name = f["skill"]
			p.Skills = append(p.Skills, b)
		}
	}
	if p.Open, err = c.openToOffers(ctx); err != nil {
		return p, err
	}
	entries, err := c.pathEntries(ctx)
	if _, isExp := experienceID(draft); isExp && !slices.Contains(entries, draft) {
		entries = append(entries, draft) // a Résumé-only record still shows in its own preview
	}
	for _, e := range entries {
		f, err := text(e)
		if err != nil {
			return p, err
		}
		if f != nil {
			p.Path = append(p.Path, f)
		}
	}
	if draft == "" {
		p.Schema = p.schema()
	}
	return p, err
}

// buildPage gathers the page of a Case, Project or Note in lang; preview shows the newest versions instead of the published ones.
func buildPage(ctx context.Context, c content, lang, entry, slug string, preview bool) (recordPage, error) {
	kind, id, _ := pageOf(entry)
	p := recordPage{Lang: lang, Kind: kind, Labels: siteLabels[lang], NoIndex: preview}
	for _, l := range langs {
		f, err := c.published(ctx, entry, l)
		if preview && err == nil {
			var st translationStatus
			if f, st, err = c.draft(ctx, entry, l); st == statusNone {
				f = nil
			}
		}
		if err != nil {
			return p, err
		}
		if l == lang {
			p.Text = f
		}
		// The switcher stays on this page in the other language and remembers the choice.
		path := pagePath(l, kind, slug)
		p.Switch = append(p.Switch, langLink{Lang: l, Href: "/lang/" + l + "?next=" + path, Path: path, Missing: f == nil})
	}
	if kind == "note" {
		n, err := c.note(ctx, id)
		if err != nil {
			return p, err
		}
		p.Day, p.Tags = n.Day, n.Tags
	}
	p.Title = cmp.Or(p.Text["seo_title"], p.Text["title"]+" — "+p.Labels.Owner)
	p.Description = cmp.Or(withoutPhone(p.Text["seo_description"]), snippet(cmp.Or(p.Text["summary"], plainText(p.Text["body"]))), p.Text["title"])
	if !preview {
		p.address(lang, p.Switch)
		p.OG = ogAddress(entry, lang, p.Text)
		p.Schema = p.schema()
	}
	return p, nil
}

// renderSite writes a page of the site with the template name.
func renderSite(w http.ResponseWriter, name string, p any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := sitePages.ExecuteTemplate(w, name, p); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// siteHandler registers the public site on mux. It reads only published Content.
func siteHandler(mux *http.ServeMux, c content) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		lang := preferredLang(r.Header.Get("Accept-Language"))
		if chosen, err := r.Cookie(langCookie); err == nil && slices.Contains(langs, chosen.Value) {
			lang = chosen.Value
		}
		w.Header().Set("Vary", "Cookie, Accept-Language")
		http.Redirect(w, r, "/"+lang+"/", http.StatusFound)
	})
	mux.HandleFunc("GET /lang/{lang}", func(w http.ResponseWriter, r *http.Request) {
		lang := r.PathValue("lang")
		if !slices.Contains(langs, lang) {
			http.NotFound(w, r)
			return
		}
		// The switcher goes through here so the choice is remembered without JavaScript.
		http.SetCookie(w, &http.Cookie{Name: langCookie, Value: lang, Path: "/", MaxAge: 365 * 24 * 3600,
			Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		next := "/" + lang + "/"
		if n := r.URL.Query().Get("next"); strings.HasPrefix(n, next) { // only a page of this site in that language
			next = n
		}
		http.Redirect(w, r, next, http.StatusFound)
	})
	mux.HandleFunc("GET /og/{lang}/{name}", ogHandler(c))
	seoRoutes(mux, c)
	for _, lang := range langs {
		// Each language page shows itself as it is, whatever the cookie or browser says.
		mux.HandleFunc("GET /"+lang+"/{$}", func(w http.ResponseWriter, r *http.Request) {
			p, err := home(r.Context(), c, lang, "")
			if err != nil {
				log.Printf("home %s: %v", lang, err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			renderSite(w, "home", p)
		})
		mux.HandleFunc("GET /"+lang+"/resume.pdf", resumeHandler(c, lang))
		blogRoutes(mux, c, lang)
		for kind := range pageFields {
			mux.HandleFunc("GET "+pagePath(lang, kind, "{slug}"), func(w http.ResponseWriter, r *http.Request) {
				slug := r.PathValue("slug")
				entry, current, err := c.findPage(r.Context(), kind, slug)
				if errors.Is(err, errUnknown) {
					http.NotFound(w, r)
					return
				}
				if err == nil && current != slug {
					http.Redirect(w, r, pagePath(lang, kind, current), http.StatusMovedPermanently)
					return
				}
				var p recordPage
				if err == nil {
					p, err = buildPage(r.Context(), c, lang, entry, current, false)
				}
				if errors.Is(err, errUnknown) { // deleted meanwhile
					http.NotFound(w, r)
					return
				}
				if err != nil {
					log.Printf("%s %s %s: %v", kind, slug, lang, err)
					http.Error(w, "internal error", http.StatusInternalServerError)
					return
				}
				if p.Text == nil {
					http.NotFound(w, r)
					return
				}
				renderSite(w, p.Template(), p)
			})
		}
	}
}

// pagePath is the address of a Case, Project or Note page in lang.
func pagePath(lang, kind, slug string) string {
	if kind == "note" {
		return "/" + lang + "/blog/" + slug
	}
	return "/" + lang + "/" + kind + "s/" + slug
}
