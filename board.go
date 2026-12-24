package main

import (
	"cmp"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// board is the Notes of one page as tiles: the newest large, the calendar, the tags and the rest.
type board struct {
	Lang     string
	Labels   labels
	Notes    []note // newest first
	Tags     []string
	Months   []month
	Reply    bool   // with the tile that leads to Telegram and RSS
	Telegram string // empty until Contacts are published
}

func newBoard(lang string, notes []note, telegram string, reply bool) board {
	b := board{Lang: lang, Labels: siteLabels[lang], Notes: notes, Months: calendar(lang, notes), Reply: reply, Telegram: telegram}
	for _, n := range notes {
		for _, t := range n.Tags {
			if !slices.Contains(b.Tags, t) {
				b.Tags = append(b.Tags, t)
			}
		}
	}
	return b
}

// Short is the beginning of the Note's text.
func (n note) Short() string { return snippet(plainText(n.Text["body"])) }

// month is a page of the calendar; only months with Notes have one.
type month struct {
	Name  string
	Blank []struct{} // the weekdays before the 1st
	Days  []calendarDay
}

type calendarDay struct {
	N           int
	Slug, Title string // of the newest Note of the day, empty without one
}

// calendar lists the months of notes, which are newest first, in the same order.
func calendar(lang string, notes []note) []month {
	var months []month
	var last time.Time
	for _, n := range notes {
		first := n.Day.AddDate(0, 0, 1-n.Day.Day())
		if len(months) == 0 || !first.Equal(last) {
			last = first
			m := month{Name: strings.Fields(siteLabels[lang].Months)[first.Month()-1] + " " + strconv.Itoa(first.Year()),
				Blank: make([]struct{}, (first.Weekday()+6)%7), Days: make([]calendarDay, first.AddDate(0, 1, -1).Day())}
			for i := range m.Days {
				m.Days[i].N = i + 1
			}
			months = append(months, m)
		}
		if d := &months[len(months)-1].Days[n.Day.Day()-1]; d.Slug == "" {
			d.Slug, d.Title = n.Slug, n.Text["title"]
		}
	}
	return months
}

// related picks up to two other Notes, those with the most tags in common first.
func related(n note, notes []note) []note {
	common := func(o note) (k int) {
		for _, t := range o.Tags {
			if slices.Contains(n.Tags, t) {
				k++
			}
		}
		return k
	}
	others := slices.DeleteFunc(slices.Clone(notes), func(o note) bool { return o.ID == n.ID })
	slices.SortStableFunc(others, func(a, b note) int { return cmp.Compare(common(b), common(a)) })
	return others[:min(2, len(others))]
}

// chapter is a heading of the Note in its table of contents.
type chapter struct {
	ID   string
	Name template.HTML
}

var (
	renderedH2 = regexp.MustCompile(`(?s)<h2>(.*?)</h2>`) // goldmark escapes everything else that looks like one
	anyTag     = regexp.MustCompile(`<[^>]*>`)
)

// chapters gives the second-level headings of a rendered Note addresses and lists them.
func chapters(body template.HTML) (template.HTML, []chapter) {
	var list []chapter
	out := renderedH2.ReplaceAllStringFunc(string(body), func(h string) string {
		inner := strings.TrimSuffix(strings.TrimPrefix(h, "<h2>"), "</h2>")
		id := "part-" + strconv.Itoa(len(list)+1)
		list = append(list, chapter{id, template.HTML(anyTag.ReplaceAllString(inner, ""))})
		return `<h2 id="` + id + `">` + inner + `</h2>`
	})
	return template.HTML(out), list
}

const boardCSS = coverCSS + `.board{--gap:14px;display:grid;gap:var(--gap)}
main>.blog{padding:26px var(--pad) 60px}.blog>h1{margin-bottom:20px;font-size:clamp(40px,5vw,80px)}
.tiles{position:relative;grid-template-columns:repeat(4,minmax(0,1fr));grid-auto-rows:minmax(150px,auto)}
.tile{position:relative;display:flex;flex-direction:column;min-width:0;overflow:hidden;border:1px solid var(--rule);border-radius:22px;background:var(--tile);padding:20px;transition:border-color .2s,opacity .2s,translate .2s}
.tile h2,.tile .label{margin:0 0 12px;font:inherit;font-size:14px;letter-spacing:0;text-transform:none;color:var(--muted)}
a.tile{padding:0;text-decoration:none}a.tile:hover{border-color:var(--accent);translate:0 -3px}
a.tile>.cover{flex:1;aspect-ratio:auto;min-height:170px}a.tile>div+div{padding:16px 20px 20px}a.tile p{margin:0}
.tile h3{margin-top:5px;font-size:clamp(23px,1.8vw,30px)}.lead h3{font-size:clamp(38px,3.7vw,66px)}.lead h3+p{margin-top:10px}
.lead{grid-area:span 3/span 2}.cal,.topics,.n{grid-row:span 2}.reply{grid-column:span 2;flex-direction:row;align-items:center;gap:18px}.reply p{margin:0}
.tiles:not(:has(.reply)) .lead,.tiles:not(:has(.n)) .lead{grid-row:span 4}.tiles:not(:has(.n)) .lead{grid-column:span 3}.tiles:not(:has(.n)) .lead h3{font-size:clamp(44px,5vw,88px)}.tiles:not(:has(.n)) .reply{grid-column:1/-1}.tiles:not(:has(.n~.n)) .n{grid-column:span 2}
.dot{flex:none;width:46px;height:46px;border-radius:50%;background:radial-gradient(circle at 35% 30%,#ff8b9b,var(--accent) 45%,#5d0a20)}
.month{display:grid;grid-template-columns:repeat(7,1fr);gap:3px;text-align:center;font-size:14px;color:var(--muted)}.month[hidden]{display:none}.month>*{display:grid;place-items:center;aspect-ratio:1}
.month>p{grid-column:1/-1;aspect-ratio:auto;min-height:44px;margin:0;font-size:16px;color:var(--ink)}.month a{border-radius:50%;background:var(--accent);color:var(--bg);text-decoration:none}
.turn{position:relative;height:0}.turn[hidden]{display:none}.turn button{position:absolute;z-index:1;top:0;left:-8px;width:44px;height:44px;border:0;background:none;color:inherit;font:inherit;font-size:22px;cursor:pointer}.turn button+button{left:auto;right:-8px}.turn button{text-align:center}.turn button:disabled{opacity:.25;cursor:default}
.tags{display:flex;flex-wrap:wrap;gap:7px}.tags a{padding:6px 13px;border:1px solid var(--rule);border-radius:99px;font-size:15px;text-decoration:none}.tags a:hover,.tags a:focus-visible{background:var(--accent);border-color:var(--accent);color:var(--bg)}
.tiles .far{opacity:.3}.tiles .tied{border-color:var(--accent)}
.ties{position:absolute;inset:0;z-index:2;width:100%;height:100%;overflow:visible;pointer-events:none;fill:none;stroke:var(--accent);stroke-width:2.5}.ties circle{fill:var(--accent)}
.reading{grid-template-columns:minmax(220px,300px) minmax(0,1fr) minmax(220px,300px);align-items:start}.side{position:sticky;top:calc(var(--head) + var(--gap));display:grid;gap:var(--gap)}
.contents a{display:block;padding:7px 0;line-height:1.35;text-decoration:none}.contents a:hover{color:var(--accent)}
.note{display:block;padding:clamp(24px,3.6vw,60px)}.note>.cover{aspect-ratio:2.4;margin-bottom:30px;border-radius:18px}.note h1{margin:8px 0 26px;font-size:clamp(44px,5vw,88px)}.note>:not(.cover,h1){max-width:36em}.note>.mark{margin:0}
.note h2{margin:1.6em 0 .5em;font-size:1.4em;font-weight:500;line-height:1.25;color:inherit}.note pre,.note table{display:block;overflow-x:auto}
@media (max-width:1100px){.reading{grid-template-columns:minmax(0,1fr)}.side{position:static}.note{order:-1}}
@media (max-width:900px){.tiles{grid-template-columns:repeat(2,minmax(0,1fr));grid-auto-rows:auto}.tiles.tiles>*{grid-area:auto/span 2}.tiles.tiles>.n:has(~.n),.tiles.tiles>.n~.n{grid-column:span 1}.n>.cover{min-height:120px!important}.n>div+div{padding:12px 14px 16px!important}.lead>.cover{min-height:230px!important}.ties{display:none}}
@media (prefers-reduced-motion:no-preference){.ill>*,.ties path{stroke-dasharray:1;animation:draw 1.1s both ease-out}.ties path{animation-duration:.45s}.ill .a{animation:draw 1.1s both ease-out,beat 2.6s 1.2s infinite ease-in-out}a:hover>.cover .ill>*{animation-name:redraw}}
@keyframes draw{from{stroke-dashoffset:1}to{stroke-dashoffset:0}}@keyframes redraw{from{stroke-dashoffset:1}to{stroke-dashoffset:0}}@keyframes beat{50%{scale:1.09}}
`

const boardHTML = `
{{define "cover"}}<div class="cover k{{.Shade}}"><svg class="ill" viewBox="30 10 260 180" aria-hidden="true">{{.Art}}</svg></div>{{end}}

{{define "calendar"}}{{if .Months}}<section class="tile cal"><h2>{{.Labels.Calendar}}</h2>
{{if gt (len .Months) 1}}<div class="turn" hidden><button type="button" aria-label="{{.Labels.Earlier}}">‹</button><button type="button" aria-label="{{.Labels.Later}}" disabled>›</button></div>{{end}}
{{range $i, $m := .Months}}<div class="month"{{if $i}} hidden{{end}}><p aria-live="polite">{{$m.Name}}</p>
{{- range $.Labels.WeekdayNames}}<span aria-hidden="true">{{.}}</span>{{end}}{{range $m.Blank}}<span></span>{{end}}
{{- range $m.Days}}{{if .Slug}}<a href="/{{$.Lang}}/blog/{{.Slug}}" title="{{.Title}}" aria-label="{{.N}}: {{.Title}}">{{.N}}</a>{{else}}<span>{{.N}}</span>{{end}}{{end}}</div>
{{end}}</section>{{end}}{{end}}

{{define "reply"}}{{with .Telegram}}<a href="{{web .}}" data-umami-event="contact-telegram" data-umami-event-lang="{{$.Lang}}">{{$.Labels.Write}}</a>{{end}}{{end}}

{{define "tiles"}}<div class="board tiles">
{{range $i, $n := .Notes}}{{if eq $i 1}}{{template "between" $}}{{end}}<a class="tile {{if $i}}n{{else}}lead{{end}}" href="/{{$.Lang}}/blog/{{.Slug}}" data-tags="{{range .Tags}}{{.}} {{end}}">{{template "cover" .}}<div>
<time class="mark" datetime="{{.Day.Format "2006-01-02"}}">{{.Day.Format $.Labels.DayFormat}}</time><h3>{{.Text.title}}</h3>{{if not $i}}<p>{{.Short}}</p>{{end}}</div></a>
{{end}}{{if eq (len .Notes) 1}}{{template "between" .}}{{end}}
{{if .Reply}}<div class="tile reply"><span class="dot"></span><p>{{if .Telegram}}{{.Labels.Reply}} {{template "reply" .}}<br>{{end}}<a href="/{{.Lang}}/blog/rss.xml">RSS</a></p></div>{{end}}
</div>{{template "boardjs"}}{{end}}

{{define "between"}}{{template "calendar" .}}<section class="tile topics"><h2>{{.Labels.Topics}}</h2><div class="tags">{{template "tags" .}}</div></section>
{{end}}

{{/* The arrows turn the calendar; pointing at a tag draws lines to its Notes. Without scripts the latest month and the links stay. */ -}}
{{define "boardjs"}}<script>document.querySelectorAll(".turn").forEach(t=>{const m=[...t.parentNode.querySelectorAll(".month")],[a,b]=t.children;let i=0;t.hidden=false;
const go=d=>{m[i].hidden=true;m[i+=d].hidden=false;a.disabled=i===m.length-1;b.disabled=!i};a.onclick=()=>go(1);b.onclick=()=>go(-1)});
document.querySelectorAll(".tiles").forEach(b=>{const tie=e=>{const t=e.target.closest(".topics .tags a");b.querySelector(".ties")?.remove();const o=b.getBoundingClientRect(),r=t?.getBoundingClientRect();let s="";
b.querySelectorAll("a.tile").forEach(a=>{const on=t&&a.dataset.tags.split(" ").includes(t.textContent.slice(1));a.classList.toggle("tied",!!on);a.classList.toggle("far",!!t&&!on);if(!on)return;
const q=a.getBoundingClientRect(),x=r.left+r.width/2-o.left,y=r.bottom-o.top,X=q.left+q.width/2-o.left,Y=q.top+Math.min(90,q.height/3)-o.top;s+=` + "`<path pathLength=\"1\" d=\"M${x} ${y}C${x} ${y+70} ${X} ${Y-90} ${X} ${Y}\"/><circle cx=\"${X}\" cy=\"${Y}\" r=\"6\"/>`" + `});
if(s)b.insertAdjacentHTML("beforeend",'<svg class="ties" aria-hidden="true">'+s+"</svg>")};
if(matchMedia("(hover:hover)").matches)b.onpointerover=b.onpointerleave=tie;b.addEventListener("focusin",tie);b.addEventListener("focusout",()=>tie({target:b}))})</script>{{end}}
`
