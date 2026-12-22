package main

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strings"
)

// box is one block of an isometric figure: x goes right and up, y right and down, z up.
type box struct {
	cx, cy, w, d, h, z float64
	lit                string // "top" or "windows" shine in the accent colour
}

// section is one place on the map of the main screen.
type section struct {
	Kind         string // the entry without its number, "stats" for «Статистика»
	Title, Href  string
	wide, phone  [2]float64 // the centre on either drawing
	figure       []box
	Drafts, Size int
}

// Label says what waits in the section or how much it holds.
func (s section) Label() string {
	switch {
	case s.Kind == "stats":
		return "3 ссылки"
	case s.Drafts > 0:
		return draftsCount(s.Drafts)
	default:
		return plural(s.Size, "запись", "записи", "записей")
	}
}

// sections are the nine places of the map; the coordinates and figures come from variant F of the branch prototype/admin.
var sections = []section{
	{Kind: "hero", Title: "Герой", Href: "/admin/hero/ru", wide: [2]float64{200, 190}, phone: [2]float64{405, 600},
		figure: []box{{0, -34, 20, 18, 88, 0, "windows"}, {0, 0, 8, 50, 88, 0, ""}, {0, 34, 20, 18, 88, 0, "windows"}, {0, 0, 24, 92, 14, 88, ""}}},
	{Kind: "case", Title: "Кейсы", Href: "/admin/works", wide: [2]float64{700, 150}, phone: [2]float64{405, 390},
		figure: []box{{-34, -18, 22, 24, 72, 0, "windows"}, {-34, 18, 22, 24, 72, 0, "windows"}, {0, -18, 22, 24, 72, 0, "windows"},
			{0, 18, 22, 24, 72, 0, "windows"}, {34, -18, 22, 24, 72, 0, "windows"}, {34, 18, 22, 24, 72, 0, "windows"}}},
	{Kind: "contacts", Title: "Контакты", Href: "/admin/contacts/ru", wide: [2]float64{1110, 180}, phone: [2]float64{405, 1020},
		figure: []box{{0, 0, 58, 58, 12, 0, ""}, {0, 0, 14, 14, 44, 12, ""}, {0, 0, 40, 40, 10, 56, "top"}}},
	{Kind: "note", Title: "Заметки", Href: "/admin/notes", wide: [2]float64{180, 430}, phone: [2]float64{115, 390},
		figure: []box{{0, 0, 56, 74, 5, 0, ""}, {0, 0, 56, 74, 5, 12, ""}, {0, 0, 56, 74, 5, 24, ""}, {0, 0, 56, 74, 5, 36, "top"}}},
	{Kind: "project", Title: "Проекты", Href: "/admin/works", wide: [2]float64{1220, 430}, phone: [2]float64{115, 600},
		figure: []box{{0, 0, 96, 96, 8, 0, ""}, {0, 0, 42, 42, 42, 8, "top"}}},
	{Kind: "exp", Title: "Путь и Опыт", Href: "/admin/experience", wide: [2]float64{230, 700}, phone: [2]float64{115, 810},
		figure: []box{{-44, 0, 22, 56, 12, 0, ""}, {-22, 0, 22, 56, 27, 0, ""}, {0, 0, 22, 56, 42, 0, ""}, {22, 0, 22, 56, 57, 0, ""}, {44, 0, 22, 56, 72, 0, "top"}}},
	{Kind: "principles", Title: "Принципы", Href: "/admin/principles/ru", wide: [2]float64{545, 740}, phone: [2]float64{405, 810},
		figure: []box{{0, -36, 24, 24, 66, 0, "top"}, {0, 0, 24, 24, 66, 0, "top"}, {0, 36, 24, 24, 66, 0, "top"}}},
	{Kind: "skill", Title: "Навыки", Href: "/admin/skills", wide: [2]float64{860, 740}, phone: [2]float64{115, 1020},
		figure: []box{{24, -24, 40, 40, 58, 0, ""}, {-24, -24, 40, 40, 26, 0, "top"}, {24, 24, 40, 40, 36, 0, ""}, {-24, 24, 40, 40, 16, 0, ""}}},
	{Kind: "stats", Title: "Статистика", Href: "/admin/stats", wide: [2]float64{1175, 700}, phone: [2]float64{260, 1220},
		figure: []box{{0, -39, 20, 20, 26, 0, ""}, {0, -13, 20, 20, 48, 0, ""}, {0, 13, 20, 20, 36, 0, ""}, {0, 39, 20, 20, 74, 0, "top"}}},
}

// plural picks the Russian form for n.
func plural(n int, one, few, many string) string {
	form := many
	if tens := n % 100; tens < 11 || tens > 14 {
		switch n % 10 {
		case 1:
			form = one
		case 2, 3, 4:
			form = few
		}
	}
	return fmt.Sprint(n, " ", form)
}

func draftsCount(n int) string {
	return plural(n, "черновик", "черновика", "черновиков")
}

// polygon draws the corners, each x, y, z, as one flat face of the CSS class.
func polygon(class string, corners ...[3]float64) string {
	var points []string
	for _, c := range corners {
		points = append(points, fmt.Sprintf("%.1f,%.1f", (c[0]+c[1])*.866, (c[1]-c[0])*.5-c[2]))
	}
	return `<polygon class="` + class + `" points="` + strings.Join(points, " ") + `"/>`
}

// drawFigure draws the boxes from the farthest to the nearest.
func drawFigure(boxes []box) string {
	boxes = slices.Clone(boxes)
	slices.SortStableFunc(boxes, func(a, b box) int { return cmp.Compare(a.cy-a.cx+a.z, b.cy-b.cx+b.z) })
	var out strings.Builder
	for _, b := range boxes {
		x, X, y, Y, z, Z := b.cx-b.w/2, b.cx+b.w/2, b.cy-b.d/2, b.cy+b.d/2, b.z, b.z+b.h
		top := "f1"
		if b.lit == "top" {
			top = "lit"
		}
		out.WriteString(polygon("f2", [3]float64{x, y, z}, [3]float64{x, Y, z}, [3]float64{x, Y, Z}, [3]float64{x, y, Z}))
		out.WriteString(polygon("f3", [3]float64{x, Y, z}, [3]float64{X, Y, z}, [3]float64{X, Y, Z}, [3]float64{x, Y, Z}))
		out.WriteString(polygon(top, [3]float64{x, y, Z}, [3]float64{X, y, Z}, [3]float64{X, Y, Z}, [3]float64{x, Y, Z}))
		if b.lit == "windows" {
			for _, k := range []float64{.45, .6, .75} {
				l, r, low := y+b.d*.2, y+b.d*.8, z+b.h*k
				out.WriteString(polygon("lit", [3]float64{x, l, low}, [3]float64{x, r, low}, [3]float64{x, r, low + 4}, [3]float64{x, l, low + 4}))
			}
		}
	}
	return out.String()
}

// drawMap draws the sections around the «Проверить» chip, with a red line to each one that has drafts.
// The phone drawing is narrow and has only the red lines. Nothing in it is typed by a person, so it needs no escaping.
func drawMap(list []section, drafts int, phone bool) template.HTML {
	id, w, h, chip := "wide", 1400, 900, [2]float64{700, 430}
	if phone {
		id, w, h, chip = "phone", 600, 1330, [2]float64{300, 170}
	}
	at := func(s section) [2]float64 {
		if phone {
			return s.phone
		}
		return s.wide
	}
	// flat lays text and tiles on the floor.
	flat := func(x, y float64) string { return fmt.Sprintf(`transform="matrix(.866 -.5 .866 .5 %g %g)"`, x, y) }

	var out, hot strings.Builder
	fmt.Fprintf(&out, `<svg class="map %s" viewBox="0 0 %d %d" role="group" aria-label="Карта разделов">`, id, w, h)
	fmt.Fprintf(&out, `<defs><pattern id="floor-%s" width="138.56" height="80" patternUnits="userSpaceOnUse"><path class="floor" d="M0,40L69.28,0L138.56,40L69.28,80Z"/></pattern></defs>`+
		`<rect x="-2000" y="-1000" width="6000" height="4000" fill="url(#floor-%s)"/>`, id, id)
	for _, s := range list {
		x, y := at(s)[0], at(s)[1]
		if !phone && y <= chip[1] && s.Kind != "project" { // the line comes from below, not over the figure
			x, y = x+102, y+59
		}
		across, down := (x-chip[0])/.866, (y-chip[1])/.5
		a, b := (across-down)/2, (across+down)/2
		p := func(i, j float64) string { return fmt.Sprintf("%.1f,%.1f", chip[0]+(i+j)*.866, chip[1]+(j-i)*.5) }
		line := "M" + p(0, 0) + "L" + p(a/2, 0) + "L" + p(a/2, b) + "L" + p(a, b)
		if s.Drafts > 0 {
			hot.WriteString(`<path class="wire hot" d="` + line + `"/><path class="pulse" d="` + line + `"/>`)
		} else if !phone {
			out.WriteString(`<path class="wire" d="` + line + `"/>`)
		}
	}
	out.WriteString(hot.String()) // over the grey lines

	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b section) int { return cmp.Compare(at(a)[1], at(b)[1]) })
	for _, s := range list {
		x, y := at(s)[0], at(s)[1]
		class := "n"
		if s.Drafts > 0 {
			class = "n hot"
		}
		fmt.Fprintf(&out, `<a class="node" href="%s" aria-label="%s, %s"><g %s><rect class="tile" x="-82" y="-66" width="164" height="186"/><text y="84">%s</text><text class="%s" y="107">%s</text></g><g transform="translate(%g,%g)">%s</g></a>`,
			s.Href, s.Title, s.Label(), flat(x, y), s.Title, class, s.Label(), x, y, drawFigure(s.figure))
	}

	base := box{0, 0, 136, 136, 10, 0, ""}
	if drafts > 0 {
		base.lit = "top"
	}
	fmt.Fprintf(&out, `<a class="node chip" href="/admin/review" aria-label="Проверить, %s"><g %s><rect class="tile" x="-90" y="-90" width="180" height="180"/></g><g transform="translate(%g,%g)">%s</g><g %s><text class="big" y="6">%d</text><text class="small" y="28">Проверить</text></g></a></svg>`,
		draftsCount(drafts), flat(chip[0], chip[1]), chip[0], chip[1],
		drawFigure([]box{base, {0, 0, 104, 104, 16, 10, ""}, {0, 0, 84, 84, 6, 26, "top"}}), flat(chip[0], chip[1]-32), drafts)
	return template.HTML(out.String())
}

// Heading names the draft on the main screen by its own title, or by its entry if the text has none.
func (r review) Heading() string { return cmp.Or(r.Next["title"], r.Next["skill"], r.Title()) }

// langCount is how many entries are on the site in one language.
type langCount struct {
	Lang string
	N    int
}

// dashboard is the main screen of the admin, «Карта и плитки».
type dashboard struct {
	CSRF      string
	Open      bool // the Плашка is on
	Drafts    []review
	Wide      template.HTML // the map
	Phone     template.HTML // the same map for a narrow screen
	Published []langCount
	Total     int // entries, on the site or not
}

// DraftsCount is the number of drafts in words.
func (d dashboard) DraftsCount() string { return draftsCount(len(d.Drafts)) }

// newDashboard gathers the main screen.
func newDashboard(ctx context.Context, c content, csrf string) (dashboard, error) {
	d := dashboard{CSRF: csrf}
	entries, err := c.entries(ctx)
	if err != nil {
		return d, err
	}
	all, err := c.statuses(ctx)
	if err != nil {
		return d, err
	}
	if d.Drafts, err = c.queue(ctx); err != nil {
		return d, err
	}
	if d.Open, err = c.openToOffers(ctx); err != nil {
		return d, err
	}

	kind := func(entry string) string { k, _, _ := strings.Cut(entry, "-"); return k }
	size, drafts := map[string]int{}, map[string]int{}
	for _, e := range entries {
		size[kind(e)]++
	}
	for _, r := range d.Drafts {
		drafts[kind(r.Entry)]++
	}
	list := slices.Clone(sections)
	for i := range list {
		list[i].Size, list[i].Drafts = size[list[i].Kind], drafts[list[i].Kind]
	}
	d.Wide, d.Phone = drawMap(list, len(d.Drafts), false), drawMap(list, len(d.Drafts), true)

	d.Total = len(entries)
	for _, lang := range langs {
		n := langCount{Lang: strings.ToUpper(lang)}
		for _, e := range entries {
			if all[e][lang].OnSite() {
				n.N++
			}
		}
		d.Published = append(d.Published, n)
	}
	return d, nil
}

// dashboardRoutes serves the main screen and «Статистика».
func dashboardRoutes(mux *http.ServeMux, a auth, c content) {
	mux.HandleFunc("GET /admin/{$}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		d, err := newDashboard(r.Context(), c, csrf)
		if err != nil {
			log.Printf("admin home: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, http.StatusOK, "home", d)
	}))
	mux.HandleFunc("GET /admin/stats", a.owner(func(w http.ResponseWriter, _ *http.Request, _ string) {
		render(w, http.StatusOK, "stats", nil)
	}))
}

var _ = template.Must(adminPages.Parse(`
{{define "home"}}<!DOCTYPE html>
<html lang="ru"><head><meta charset="utf-8"><meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>Админка</title>
<style>
:root{--bg:#dededb;--card:#f6f6f3;--ink:#0b0b0b;--muted:#565654;--rule:#cbcbc7;--accent:#c4230f;--on:#fff;--f1:#fff;--f2:#cfcfcb;--f3:#a9a9a5;--edge:#85857f;--floor:#dcdcd8;color-scheme:light}
@media (prefers-color-scheme:dark){:root{--bg:#050505;--card:#141414;--ink:#fff;--muted:#a3a3a3;--rule:#292929;--accent:#ff3b24;--on:#0b0b0b;--f1:#2b3138;--f2:#171b20;--f3:#0d1013;--edge:#454d56;--floor:#1c2126;color-scheme:dark}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.5 "Golos Text",system-ui,sans-serif}
a{color:inherit}h1,h2,p,ul{margin:0}ul{list-style:none;padding:0}
h1{font-size:clamp(20px,2.4vw,30px);line-height:1.2}h2{font-size:19px}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.duo{display:grid;gap:14px;grid-template-columns:minmax(0,1fr) 350px;grid-template-rows:minmax(0,1fr) auto auto;height:100vh;height:100dvh;min-height:640px;padding:14px}
.c{display:flex;flex-direction:column;gap:14px;min-width:0;min-height:0;padding:22px;background:var(--card);border:1px solid var(--rule);border-radius:20px}
.mapc{grid-area:1/1/-1/2;padding:0;overflow:hidden;position:relative}
.top{position:absolute;z-index:1;inset:0 0 auto;display:flex;flex-wrap:wrap;gap:10px;justify-content:space-between;align-items:start;padding:20px;pointer-events:none}
.top>*{pointer-events:auto}.row{display:flex;flex-wrap:wrap;gap:10px;align-items:center}
.btn{display:inline-block;min-height:44px;padding:9px 18px;border:1px solid var(--rule);border-radius:12px;background:var(--card);color:inherit;font:inherit;text-decoration:none;text-align:center;cursor:pointer}
.btn:hover{border-color:var(--ink)}.btn.p{background:var(--accent);border-color:var(--accent);color:var(--on)}
.m{color:var(--muted);font-size:14px}
.dl{flex:1;overflow:auto;min-height:0}.dl a{display:block;padding:11px 0;border-top:1px solid var(--rule);text-decoration:none;overflow-wrap:anywhere}.dl a:hover b{text-decoration:underline}.dl b{font-weight:500}
.count{display:flex;justify-content:space-between;margin-top:8px;font-size:14px}
meter{display:block;width:100%;height:12px}
.sw{display:flex;justify-content:space-between;align-items:center;gap:14px;width:100%;min-height:44px;padding:0;border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer}
.sw i{flex:none;width:58px;height:32px;padding:3px;border:1px solid var(--muted);border-radius:16px}.sw i::after{content:"";display:block;width:24px;height:24px;border-radius:50%;background:var(--muted)}
.sw[aria-checked=true] i{background:var(--accent);border-color:var(--accent)}.sw[aria-checked=true] i::after{margin-left:auto;background:var(--on)}
.map{display:block;width:100%;height:100%}.map.phone{display:none}
.floor{fill:none;stroke:var(--floor)}
.wire{fill:none;stroke:var(--edge);stroke-width:1.6}.wire.hot{stroke:var(--accent);stroke-width:2.4}
.pulse{fill:none;stroke:var(--ink);stroke-width:3;stroke-dasharray:14 600;animation:run 4s linear infinite}
@keyframes run{from{stroke-dashoffset:614}to{stroke-dashoffset:0}}
@media (prefers-reduced-motion:reduce){.pulse{display:none}}
.map polygon{stroke:var(--edge);stroke-width:.8;stroke-linejoin:round}.f1{fill:var(--f1)}.f2{fill:var(--f2)}.f3{fill:var(--f3)}.map polygon.lit{fill:var(--accent);stroke:var(--accent)}
.node{outline:none}.tile{fill:transparent}.node:hover .tile,.node:focus-visible .tile{fill:var(--accent)}
.node text{fill:var(--ink);font:900 24px "Sofia Sans Extra Condensed","Arial Narrow",system-ui,sans-serif;text-transform:uppercase;text-anchor:middle}
.node text.n{font:500 19px "Golos Text",system-ui,sans-serif;text-transform:none;letter-spacing:0;fill:var(--muted)}.node text.n.hot{fill:var(--accent)}
.node:hover text,.node:focus-visible text,.node:hover text.n,.node:focus-visible text.n,.chip text{fill:var(--on)}
.node text.big{font-size:46px}.node text.small{font-size:16px;font-weight:700;text-transform:none}
@media (max-width:1000px){.duo{display:flex;flex-direction:column;height:auto}.map{height:auto}.top{position:static}}
@media (max-width:760px){.duo{gap:10px;padding:10px}.c{padding:16px}.mapc{padding:0}.top{padding:14px}.map.wide{display:none}.map.phone{display:block}}
</style></head><body>
<main class="duo">
<section class="c" id="drafts"><div><p class="m">Проверить</p><h2>{{if .Drafts}}Ждут публикации: {{.DraftsCount}}{{else}}Всё проверено{{end}}</h2></div>
{{if .Drafts}}<ul class="dl">{{range .Drafts}}<li><a href="/admin/review#{{.Entry}}-{{.Lang}}"><b>{{.Heading}}</b><br><span class="m">{{.Title}}, {{.LangUpper}}, {{.Saved.Format "02.01.2006 15:04"}}</span></a></li>
{{end}}</ul>
<a class="btn p" href="/admin/review">Проверить всё</a>{{end}}</section>
<section class="c mapc" id="map"><div class="top"><div><h1>Амир Юсупов</h1><p class="m">Админка</p></div>
<div class="row"><a class="btn" href="/">Открыть сайт</a><a class="btn" href="/admin/notes">Новая Заметка</a><a class="btn" href="/admin/images">Картинки</a>
<form method="post" action="/admin/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="btn">Выйти</button></form></div></div>
{{.Wide}}{{.Phone}}</section>
<section class="c" id="published"><h2 class="m">Опубликовано</h2><div>
{{range .Published}}<p class="count"><span>{{.Lang}}</span> <span>{{.N}} из {{$.Total}}</span></p><meter max="{{$.Total}}" value="{{.N}}" aria-label="Опубликовано на {{.Lang}}"></meter>
{{end}}</div></section>
<section class="c"><h2 class="m">На сайте</h2><form method="post" action="/admin/offers"><input type="hidden" name="csrf" value="{{.CSRF}}">
<button class="sw" role="switch" aria-checked="{{.Open}}" name="open" value="{{if not .Open}}1{{end}}">Открыт к предложениям<i></i></button></form></section>
</main></body></html>{{end}}

{{define "stats"}}{{template "head" "Статистика"}}
<p><a href="/admin/">Админка</a></p>
<h1>Статистика</h1>
<ul>
<li><a href="https://stats.amiryusupov.uz/">Umami</a> — посетители, страницы, источники</li>
<li><a href="https://search.google.com/search-console">Google Search Console</a> — показы и запросы в Google</li>
<li><a href="https://webmaster.yandex.ru/">Яндекс Вебмастер</a> — показы и запросы в Яндексе</li>
</ul>
</body></html>{{end}}
`))
