package main

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const langCookie = "lang"

// umamiWebsite is the site's id in Umami; deploy/prod-remote.sh creates the website under the same one.
const umamiWebsite = "6f0c1b52-3f0e-4c57-9a7d-2b8e41d5c960"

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

// portrait is the owner's photo for the Hero: black and white, cut out, shoulders faded at the sides.
//
//go:embed portrait.webp
var portrait []byte

// fontFaces lets the site and the admin use the embedded fonts in the browser.
const fontFaces = `@font-face{font-family:"Sofia Sans Extra Condensed";font-weight:900;font-display:swap;src:url(/fonts/sofia.ttf)}
@font-face{font-family:"Golos Text";font-weight:400;font-display:swap;src:url(/fonts/golos.ttf)}
`

// assetRoutes serves the files built into the program that every page shares.
func assetRoutes(mux *http.ServeMux) {
	for path, file := range map[string][]byte{"/fonts/sofia.ttf": sofiaTTF, "/fonts/golos.ttf": golosTTF, "/portrait.webp": portrait} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", http.DetectContentType(file))
			w.Header().Set("Cache-Control", "public, max-age=86400")
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
		})
	}
	mux.HandleFunc("GET /demos/{name}", func(w http.ResponseWriter, r *http.Request) {
		// Even opened on its own, a Demonstration stays apart from the site and the admin.
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-downloads; form-action 'none'; frame-ancestors 'self'")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-Robots-Tag", "noindex")
		http.ServeFileFS(w, r, demos, "demos/"+r.PathValue("name"))
	})
}

// demos holds the Demonstrations, <kind>-<slug>.html. Each is one file: show.js, which plays the scenario, is built into it.
//
//go:embed demos/*.html
var demos embed.FS

// demoOf returns the address of the Demonstration of a Case or Project, empty when it has none.
func demoOf(kind, slug string) string {
	name := "demos/" + kind + "-" + slug + ".html"
	if _, err := fs.Stat(demos, name); err != nil {
		return ""
	}
	return "/" + name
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
{{/* Umami: no cookies; counts only this domain; a click on data-umami-event sends the event. */ -}}
<script defer src="https://stats.amiryusupov.uz/script.js" data-website-id="` + umamiWebsite + `" data-domains="amiryusupov.uz"></script>
<script>try{const t=localStorage.getItem("theme");if(t)document.documentElement.dataset.theme=t}catch{}</script>
<link rel="preload" href="/fonts/sofia.ttf" as="font" crossorigin>
<style>
` + fontFaces + `:root{--bg:#e4e4e2;--tile:#f1f1ef;--ink:#0b0b0b;--muted:#565654;--rule:#b9b9b6;--accent:#b8123a;color-scheme:light}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){--bg:#0b0b0b;--tile:#171717;--ink:#fff;--muted:#a3a3a3;--rule:#333;--accent:#f5304f;color-scheme:dark}}
:root[data-theme=dark]{--bg:#0b0b0b;--tile:#171717;--ink:#fff;--muted:#a3a3a3;--rule:#333;--accent:#f5304f;color-scheme:dark}
*,*::before,*::after{box-sizing:border-box}
:root{--head:60px;--pad:clamp(20px,5vw,90px);--lead:.92}
:root:lang(uz){--lead:1.04} /* Ğ over Ş needs the room */
html{scroll-behavior:smooth;-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--ink);font-family:"Golos Text",system-ui,sans-serif;font-size:18px;line-height:1.5}
a{color:inherit;text-underline-offset:.25em;text-decoration-thickness:1px}
:focus-visible{outline:2px solid var(--accent);outline-offset:3px}
.name,.say,h1,h2,.when,.creed h3,.works h3,.tile h3{margin:0;font-family:"Sofia Sans Extra Condensed","Arial Narrow",system-ui,sans-serif;font-weight:900;text-transform:uppercase;line-height:var(--lead);letter-spacing:-.012em;text-wrap:balance;overflow-wrap:anywhere}
h1{font-size:clamp(44px,8vw,110px)}h2{font-size:min(15vw,30vh)}
article h2{margin:1.2em 0 .4em;font-size:clamp(28px,3.4vw,44px)}
header{position:sticky;top:0;z-index:5;display:flex;gap:4px 32px;align-items:center;justify-content:space-between;min-height:var(--head);padding:0 var(--pad);background:var(--bg);border-bottom:1px solid var(--rule);font-size:16px}
header nav{display:flex;gap:0 clamp(14px,2.4vw,36px)}
.menu{margin-right:auto}
header a,header .off{padding:10px 0;text-decoration:none;white-space:nowrap}header a:hover{text-decoration:underline}
header [hreflang],header .off{text-transform:uppercase}header .off small{text-transform:none}
header button{font:inherit;color:inherit;background:none;border:1px solid var(--rule);border-radius:999px;padding:4px 14px;cursor:pointer}
header [aria-current]{color:var(--accent)}
[id]{scroll-margin-top:var(--head)}
main>section,main>article{padding:12vh var(--pad)}
main>section+section{border-top:1px solid var(--rule)}
.btn{display:inline-block;padding:12px 22px;border:1px solid var(--ink);text-decoration:none}
.btn:first-child{background:var(--accent);border-color:var(--accent);color:var(--bg)}.btn:first-child:focus-visible{outline-color:var(--ink)}
.offers{display:inline-block;margin:0;padding:4px 14px;border:1px solid var(--accent);border-radius:999px;color:var(--accent)}
main>.hero,main>.path,main>.principles{padding:0}
.hero .stick{position:relative;display:grid;align-items:end;min-height:calc(100vh - var(--head));min-height:calc(100svh - var(--head));overflow:clip}
.name{position:absolute;inset:3vh 0 auto;text-align:center;font-size:min(19vw,56vh)}
.portrait{position:absolute;left:50%;bottom:0;width:min(66vh,40vw);height:auto;translate:-50%}
.intro{position:relative;display:grid;grid-template-columns:1fr 1fr;column-gap:min(66vh,40vw);align-items:end;gap:20px min(66vh,40vw);padding:0 var(--pad) 5vh}
.intro>*{margin:0;justify-self:start}.intro h1{font-size:clamp(30px,3.4vw,60px)}
.intro .sub{font-size:16px}.intro .cta{grid-area:2/1;display:flex;flex-wrap:wrap;gap:10px}
.say{display:none}
.path h2,.principles h2{padding:28px var(--pad) 0;font-size:clamp(26px,3vw,44px);color:var(--muted)}
.track{display:flex;margin:0;padding:0;overflow-x:auto;scroll-snap-type:x proximity;list-style:none}
.track li{flex:none;width:min(80vw,760px);padding:5vh var(--pad);border-right:1px solid var(--rule);scroll-snap-align:start}
.when{font-size:min(17vw,22vh)}
.track h3{margin:22px 0 10px;font-size:clamp(22px,2.2vw,34px);font-weight:400;line-height:1.2}.track p{max-width:32em;margin:0;color:var(--muted)}
.creed{list-style:none;margin:28px 0 0;padding:0}
.creed li{display:grid;align-content:center;min-height:calc(100vh - var(--head));min-height:calc(100svh - var(--head));padding:40px var(--pad);border-top:1px solid var(--rule)}
.creed h3{font-size:min(11.4vw,23vh)}.creed p{max-width:34em;margin:26px 0 0;color:var(--muted)}
#works h2,#notes>h2{margin-bottom:36px}
.works{list-style:none;margin:36px 0 0;padding:0}
.works li{display:grid;grid-template-columns:1.15fr 1fr;gap:8px clamp(28px,5vw,90px);padding:20px 0;border-top:1px solid var(--rule)}
.works h3{font-size:clamp(34px,4.4vw,66px)}.works p{margin:0 0 20px}.works .mark{margin:6px 0 0;font-size:15px}
.works h3 button{all:unset;display:block;width:100%;cursor:pointer}.works h3 button:focus-visible{outline:2px solid var(--accent);outline-offset:3px}
.works li>div{transition:opacity .2s}.works.pick li:not(.lit)>div:first-child{opacity:.35}
.panel li:not(.on) h3{color:var(--muted)}.panel h3:hover,.panel .on h3{color:var(--ink)}
.panel .on .mark{color:var(--accent)}.panel li:not(.on)>div+div{display:none}
@media (min-width:901px){.panel{display:grid;grid-template-columns:1.15fr 1fr;column-gap:clamp(28px,5vw,90px)}
.panel li{display:contents}.panel li>div:first-child{grid-column:1;padding:14px 0;border-top:1px solid var(--rule)}
.panel .on>div:first-child{padding-top:11px;border-top:4px solid var(--accent)}
.panel li>div+div{grid-area:1/2/span 99;align-self:start;position:sticky;top:calc(var(--head) + 24px)}}
.skills{display:flex;flex-wrap:wrap;gap:8px}
.skills button{font:inherit;font-size:16px;color:inherit;background:none;border:1px solid var(--rule);padding:9px 14px;cursor:pointer}
.skills button[aria-pressed=true]{background:var(--accent);border-color:var(--accent);color:var(--bg)}
#used-in{min-height:1.5em}
.mark,.off,dt{color:var(--muted)}
dl{display:grid;grid-template-columns:max-content 1fr;gap:6px 20px;margin:0 0 20px}dd{margin:0}
.work{box-sizing:content-box;max-width:72ch}article img{max-width:100%;height:auto}article small.mark{margin-bottom:1.2em}
.work p{white-space:pre-line}.work .shots p{white-space:normal}
/* A Case or Project is a conversation beside a laptop. Without scripts the pictures simply stand one under another. */
.duo{display:grid;grid-template-columns:minmax(0,5fr) minmax(0,8fr);gap:clamp(28px,4vw,80px);align-items:start;box-sizing:border-box;max-width:none}
main>.duo{min-height:calc(100vh - var(--head));min-height:calc(100svh - var(--head));padding-block:28px}
.duo h1{font-size:clamp(52px,6vw,104px)}.work h1{margin:2px 0 18px}.work>div>.mark{margin:0}.talk+dl{gap:4px 18px;margin:22px 0 0;font-size:14px}
.talk .q,.talk .a,.talk .wait::after{width:fit-content;max-width:88%;margin:0;padding:11px 17px;border-radius:20px;font:inherit;font-size:17px;line-height:1.45}
.talk .q{margin:16px 0 8px auto;border-bottom-right-radius:5px;background:var(--accent);color:var(--bg);letter-spacing:0;text-transform:none}
.talk .a,.talk .wait::after{border-bottom-left-radius:5px;background:var(--tile)}
.talk .wait .a{display:none}.talk .wait::after{content:"\2022\2022\2022";display:block;letter-spacing:3px}
.talk .said>*{animation:say .25s}@keyframes say{from{opacity:0;translate:0 10px}}
.ask{display:flex;flex-wrap:wrap;gap:8px;margin-top:18px}.ask button{font:inherit;font-size:17px;color:inherit;background:none;border:1px solid;border-radius:999px;padding:9px 16px;cursor:pointer}.ask button:hover{background:var(--accent);border-color:var(--accent);color:var(--bg)}
.mac{container-type:inline-size;width:min(100%,(100vh - var(--head) - 190px)*1.6);min-width:min(100%,420px);margin:0 auto;position:sticky;top:calc(var(--head) + 28px)}
.mac.on .shots{position:relative;padding:1.5cqw 1.5cqw 2.6cqw;border-radius:2.2cqw 2.2cqw 0 0;background:#060607;box-shadow:inset 0 0 0 .22cqw #85878d,inset 0 0 0 .42cqw #1b1b1d}
.mac.on .shots::before{content:"";position:absolute;left:50%;top:.4cqw;width:.62cqw;height:.62cqw;translate:-50%;border-radius:50%;background:radial-gradient(circle at 40% 35%,#4d6a9a 0 18%,#10131a 45%,#26282d 75%)}
.mac.on .shots::after{content:"";position:absolute;inset:auto 0 .95cqw;margin:auto;width:9cqw;height:.5cqw;border-radius:1cqw;background:#2b2c30}
.mac.on p{display:contents}.mac.on small,.mac.on img:not(.now){display:none!important}
.mac.on img{display:block;width:100%;aspect-ratio:1.6;object-fit:contain;border-radius:.7cqw .7cqw 0 0}
.zoom{position:absolute;inset:0;width:100%;border:0;background:none;cursor:zoom-in}
.hinge,.base,.floor{display:none}.on .hinge,.on .base,.on .floor{display:block}
.hinge{height:.8cqw;margin:0 7cqw;background:linear-gradient(#050505,#3b3c40)}
.base{position:relative;height:2.3cqw;margin:0 -5cqw;border-radius:.3cqw .3cqw 2.4cqw 2.4cqw/.3cqw .3cqw 1.9cqw 1.9cqw;background:linear-gradient(90deg,#6d6f75,#e9eaed 3%,#c3c5ca 9%,#d6d7db 50%,#c3c5ca 91%,#e9eaed 97%,#6d6f75);box-shadow:inset 0 .15cqw 0 #fff,inset 0 -.9cqw 1cqw -.3cqw #5d5f66}
.base::before{content:"";position:absolute;left:50%;top:0;translate:-50%;width:15cqw;height:.95cqw;border-radius:0 0 1cqw 1cqw;background:linear-gradient(90deg,#77797f,#a9abb0 12%,#b9bbc0 50%,#a9abb0 88%,#77797f)}
.floor{height:2.4cqw;margin:0 -3cqw;background:radial-gradient(50% 100% at 50% 0,#000c,#0000);opacity:.75}
.demo{display:block;position:absolute;inset:0;width:100%;height:100%;max-width:none;max-height:none;margin:0;padding:0;border:0;overflow:hidden;opacity:0;background:#0b0b0b}
.demo iframe{position:absolute;left:50%;top:50%;border:0;background:#fff}.demo .shut{display:none}
.live .demo{position:relative;height:auto;aspect-ratio:1.6;border-radius:.7cqw .7cqw 0 0;opacity:1}.mac.live .shots img,.live .zoom{display:none}
.live .demo:modal{position:fixed;height:100vh;height:100dvh;aspect-ratio:auto;border-radius:0}
.demo:modal .shut{display:block;position:absolute;right:16px;bottom:16px;padding:10px 18px;border:1px solid #fff8;border-radius:999px;background:#0b0b0b;color:#fff;font:inherit;font-size:16px;cursor:pointer}
.under{display:flex;flex-wrap:wrap;justify-content:center;align-items:center;gap:4px 20px;min-height:32px;font-size:15px}.under div{display:flex;gap:10px}
.under>button{font:inherit;padding:4px 0;border:0;background:none;color:inherit;text-decoration:underline;text-underline-offset:4px;cursor:pointer}.under div button{display:grid;align-items:center;width:44px;height:28px;padding:0;border:0;background:none;color:inherit;cursor:pointer}.under div button::before{content:"";height:4px;background:currentColor;opacity:.35}.under [aria-pressed=true]::before{opacity:1}
.big{max-width:100vw;max-height:100vh;margin:auto;padding:0;border:0;background:none}.big::backdrop{background:#000d}.big button{display:block;padding:0;border:0;background:none;cursor:zoom-out}.big img{display:block;max-width:96vw;max-height:94vh}
` + boardCSS + `main>section.contacts{padding:14vh var(--pad);background:var(--accent);color:var(--bg);border:0}
.contacts p{max-width:34em;margin:28px 0}.contacts .offers{border-color:currentColor;color:inherit}
.contacts a:focus-visible{outline-color:var(--ink)}
.contacts ul{list-style:none;margin:0;padding:0;display:flex;flex-wrap:wrap;gap:8px 1.2em;font-size:clamp(20px,2vw,30px)}.contacts li a{display:inline-block;padding:8px 0}
@media (max-width:900px) and (pointer:coarse){.live .zoom{display:block}}
@media (max-width:900px){:root{--head:44px}
.duo{grid-template-columns:minmax(0,1fr)}.duo .mac{order:-1;position:static;width:90%}.big img{max-width:none;max-height:none;width:max(96vw,900px)}
header{top:-44px;flex-wrap:wrap}.menu{order:1;flex:0 0 100%;min-width:0;overflow-x:auto;scrollbar-width:none}
.name{inset:6px 0 auto;font-size:min(30vw,26vh)}
.portrait{bottom:auto;top:min(15vw,13vh);width:min(80vw,44vh);mask-image:linear-gradient(#000 80%,transparent)}
.track li{padding-block:11vh}
.intro{grid-template-columns:1fr;gap:12px;padding:72px var(--pad) 18px;background:linear-gradient(transparent,var(--bg) 72px)}
.intro .cta{grid-area:auto}.intro .btn{padding:10px 16px}.intro .sub{font-size:15px;line-height:1.4}
.hero .stick{min-height:calc(100vh - 89px);min-height:calc(100svh - 89px)}
.works li{grid-template-columns:1fr}.panel .on{border-top:4px solid var(--accent);padding-top:17px}}
/* Motion follows the scroll. A browser without scroll timelines, or a low window, keeps the plain page above. */
@supports (animation-timeline:view()){@media (prefers-reduced-motion:no-preference) and (min-height:640px){
.hero{height:230vh;view-timeline:--hero;view-timeline-inset:var(--head) 0}
.path{height:calc(100vh + var(--n)*45vh);view-timeline:--path;view-timeline-inset:var(--head) 0}
.hero .stick,.path .stick{position:sticky;top:var(--head)}
.path .stick{display:flex;flex-direction:column;height:calc(100vh - var(--head));height:calc(100svh - var(--head));overflow:clip}
.name,.portrait,.intro,.say{animation:leave linear both;animation-timeline:--hero;animation-range:contain 0% contain 60%}
.portrait{animation-name:recede;transform-origin:50% 100%}
.intro{animation-name:hide;animation-range:contain 0% contain 22%}
.say{position:absolute;inset:0;display:grid;align-content:center;padding:0 var(--pad);font-size:min(11.4vw,17vh);pointer-events:none;animation-name:arrive;animation-range:contain 40% contain 75%}
.track{flex:1;width:max-content;min-width:100%;overflow:visible;animation:slide linear both;animation-timeline:--path;animation-range:contain}
.path .stick::after{content:"";position:absolute;inset:auto 0 0;height:6px;background:var(--accent);transform-origin:0 0;animation:fill linear both;animation-timeline:--path;animation-range:contain}
.creed li>*{animation:arrive linear both;animation-timeline:view();animation-range:entry 0% entry 90%}
}}
@keyframes leave{to{scale:1.35;opacity:0}}
@keyframes recede{to{scale:1.16;opacity:.14}}
@keyframes hide{to{opacity:0;visibility:hidden}}
@keyframes arrive{from{opacity:0;translate:0 12vh}}
@keyframes slide{to{transform:translateX(calc(100vw - 100%))}}
@keyframes fill{from{transform:scaleX(0)}}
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
<main><article class="work{{if .Text.images}} duo{{end}}"><div>
<p class="mark">{{if eq .Kind "case"}}{{.Labels.ForWork}}{{else}}{{.Labels.Personal}}{{end}}</p>
<h1>{{.Text.title}}</h1>
<div class="talk">
{{if eq .Kind "case"}}<div><h2 class="q">{{.Labels.Task}}</h2><p class="a">{{.Text.task}}</p></div>
<div><h2 class="q">{{.Labels.Actions}}</h2><p class="a">{{.Text.actions}}</p></div>
<div><h2 class="q">{{.Labels.Result}}</h2><p class="a">{{.Text.result}}</p></div>
{{- else}}<div><h2 class="q">{{.Labels.Why}}</h2><p class="a">{{.Text.why}}</p></div>
<div><h2 class="q">{{.Labels.Features}}</h2><p class="a">{{.Text.features}}</p></div>
<div><h2 class="q">{{.Labels.Design}}</h2><p class="a">{{.Text.design}}</p></div>{{end}}
</div>
{{template "facts" .}}</div>
{{with .Text.images}}<div class="mac" data-picture="{{$.Labels.Picture}}" data-zoom="{{$.Labels.Zoom}}" data-close="{{$.Labels.Close}}"
{{- with $.Demo}} data-demo="{{.}}" data-live="{{$.Labels.Live}}" data-full="{{$.Labels.Full}}" data-replay="{{$.Labels.Replay}}" data-mark="{{$.Labels.Demo}}"{{end}}><div class="shots">{{markdown . $.Lang}}</div>
<div class="hinge"></div><div class="base"></div><div class="floor"></div></div>{{end}}
<script>{const talk=document.querySelector(".talk"),steps=[...talk.children],mac=document.querySelector(".mac"),imgs=mac?[...mac.querySelectorAll("img")]:[];
const el=(tag,props,...kids)=>{const e=Object.assign(document.createElement(tag),props);e.append(...kids);return e};
let show=()=>{},big,picked=false,at=0; // picked: the visitor chose a picture, so the conversation leaves it alone
if(imgs.length){mac.classList.add("on");
const cap=el("span",{className:"mark"}),dots=imgs.map((_,i)=>{const b=el("button",{type:"button",ariaLabel:mac.dataset.picture+" "+(i+1)});b.onclick=()=>{picked=true;show(i)};return b});
show=i=>{at=i;imgs.forEach((m,n)=>m.classList.toggle("now",n===i));dots.forEach((b,n)=>b.setAttribute("aria-pressed",n===i));
const c=imgs[i].nextElementSibling;cap.textContent=c&&c.matches("small")?c.textContent:""};
const copy=el("img"),close=el("button",{type:"button",ariaLabel:mac.dataset.close},copy),zoom=el("button",{type:"button",className:"zoom",ariaLabel:mac.dataset.zoom});
big=el("dialog",{className:"big"},close);big.onclick=()=>big.close();
zoom.onclick=()=>{copy.src=imgs[at].src;copy.alt=imgs[at].alt;big.showModal()};
mac.querySelector(".shots").append(zoom);mac.append(el("div",{className:"under"},cap,...(imgs.length>1?[el("div",{},...dots)]:[])),big);show(0)}
// The Demonstration loads after the page and takes the screen once it says it is ready; until then, and if it never does, the pictures stay.
if(imgs.length&&mac.dataset.demo){const d=mac.dataset,small=matchMedia("(max-width:900px) and (pointer:coarse)");
let frame;const close=el("button",{type:"button",className:"shut"},d.close),demo=el("dialog",{className:"demo",inert:true},close);
const again=el("button",{type:"button",hidden:true},d.replay),full=el("button",{type:"button"},d.full),zoom=el("button",{type:"button",className:"zoom",ariaLabel:d.full});
// The interface is always drawn 1360 by 850 and scaled; on a big full screen it takes the real size, on an upright phone it lies on its side.
const fit=()=>{const w=demo.clientWidth,h=demo.clientHeight,real=demo.matches(":modal")&&!small.matches,turn=demo.matches(":modal")&&small.matches&&h>w;
const fw=1360,fh=850,k=turn?Math.min(h/fw,w/fh):Math.min(w/fw,h/fh);
frame.style.cssText=real?"inset:0;width:100%;height:100%":"width:"+fw+"px;height:"+fh+"px;transform:translate(-50%,-50%) rotate("+(turn?90:0)+"deg) scale("+k+")";
frame.inert=small.matches}; // on a phone the buttons are too small to press: only the show
const replay=()=>{if(document.activeElement===again)full.focus();again.hidden=true;
const old=frame;frame=el("iframe",{title:d.live});frame.setAttribute("sandbox","allow-scripts allow-forms allow-downloads");frame.src=d.demo; // a new one: reloaded after the full screen, the old one stays blank in Chromium
if(old)old.remove();demo.prepend(frame);fit()};
const open=()=>{if(small.matches&&!again.hidden)replay();demo.showModal()};
again.onclick=replay;full.onclick=zoom.onclick=open;close.onclick=()=>demo.close();demo.onclick=()=>{if(small.matches)demo.close()};
addEventListener("message",e=>{if(e.source!==frame.contentWindow)return;
if(e.data==="stopped")again.hidden=false;
if(e.data==="ready"&&!mac.classList.contains("live")){if(big.open)big.close();picked=true;demo.inert=false;mac.classList.add("live");
mac.querySelector(".under").replaceChildren(el("span",{className:"mark"},d.mark),again,full);mac.querySelectorAll(".zoom").forEach(z=>z.remove());mac.querySelector(".shots").append(zoom);fit()}});
const start=()=>{replay();mac.querySelector(".shots").append(demo);new ResizeObserver(fit).observe(demo);small.onchange=fit};
document.readyState==="complete"?start():addEventListener("load",start)}
if(!matchMedia("(prefers-reduced-motion:reduce)").matches){
talk.style.minHeight=talk.offsetHeight+"px"; // nothing jumps while the answers arrive
const ask=el("div",{className:"ask"});let left=steps.slice(1),next=1,timer;
const say=s=>{left=left.filter(o=>o!==s);s.button.remove();ask.before(s);s.hidden=false;s.className="said wait";
setTimeout(()=>{s.className="said";const i=steps.indexOf(s);next=Math.max(next,i+1);if(!picked&&imgs[i])show(i)},650);play()};
const play=()=>{clearTimeout(timer);timer=setTimeout(()=>{if(big&&big.open)return play();
if(left.length)return say(left[0]);
if(!picked&&next<imgs.length){show(next++);play()}},3200)};
talk.append(ask);talk.setAttribute("aria-live","polite");
for(const s of left){s.hidden=true;s.button=el("button",{type:"button"},s.querySelector("h2").textContent);s.button.onclick=()=>say(s);ask.append(s.button)}
play()}}</script>
</article></main>
{{template "bottom" .}}{{end}}

{{define "tags"}}{{range .Tags}} <a href="/{{$.Lang}}/blog/tag/{{.}}" rel="tag">#{{.}}</a>{{end}}{{end}}
` + boardHTML + `
{{define "note"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}"><a href="/{{.Lang}}/">Amir Yusupov</a><a href="/{{.Lang}}/blog/">{{.Labels.Blog}}</a></nav>
{{template "switch" .}}
<main><div class="blog"><div class="board reading">
<div class="side">{{if gt (len .Chapters) 1}}<nav class="tile contents" aria-label="{{.Labels.Contents}}"><p class="label">{{.Labels.Contents}}</p>{{range .Chapters}}<a href="#{{.ID}}">{{.Name}}</a>{{end}}</nav>{{end}}
<section class="tile"><h2>{{.Labels.Topics}}</h2><div class="tags">{{template "tags" .}}</div></section>
{{template "calendar" .}}</div>
<article class="tile note">{{template "cover" .Note}}
<p class="mark"><time datetime="{{.Note.Day.Format "2006-01-02"}}">{{.Note.Day.Format .Labels.DayFormat}}</time></p>
<h1>{{.Text.title}}</h1>
{{.Body}}
</article>
{{if or .Related .Telegram}}<div class="side">{{range .Related}}<a class="tile n" href="/{{$.Lang}}/blog/{{.Slug}}">{{template "cover" .}}<div>
<time class="mark" datetime="{{.Day.Format "2006-01-02"}}">{{.Day.Format $.Labels.DayFormat}}</time><h3>{{.Text.title}}</h3></div></a>
{{else}}<div class="tile"><p class="label">{{.Labels.Reply}}</p>{{template "reply" .}}</div>{{end}}</div>{{end}}
</div></div>{{template "boardjs"}}</main>
{{template "bottom" .}}{{end}}

{{define "blog"}}{{template "top" .}}
<header><nav class="menu" aria-label="{{.Labels.Menu}}"><a href="/{{.Lang}}/">Amir Yusupov</a>{{if .Blog}}<a href="/{{.Lang}}/blog/"{{if not .Tag}} aria-current="page"{{end}}>{{.Labels.Blog}}</a>{{end}}</nav>
{{template "switch" .}}
<main><section class="blog"><h1>{{if .Tag}}#{{.Tag}}{{else}}{{.Labels.Blog}}{{end}}</h1>
{{if .Notes}}{{template "tiles" .Board}}{{else}}<p>{{.Labels.NoNotes}}</p>{{end}}</section></main>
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
{{with .Hero}}<section class="hero" id="top"><div class="stick">
<p class="name">{{.name}}</p>
<img class="portrait" src="/portrait.webp" alt="{{.name}}" width="800" height="1000" fetchpriority="high">
<div class="intro"><h1>{{.title}}</h1>
<p class="sub">{{.subtitle}}</p>
<p class="cta"><a class="btn" href="#contacts">{{$.Labels.Contact}}</a> <a class="btn" href="/{{$.Lang}}/resume.pdf" data-umami-event="resume" data-umami-event-lang="{{$.Lang}}">{{$.Labels.Resume}}</a></p>
{{if $.Open}}<p class="offers">{{$.Labels.Open}}</p>{{end}}</div>
<p class="say" aria-hidden="true">{{.title}}</p>
</div></section>{{end}}
{{with .Path}}<section class="path" id="path" style="--n:{{len .}}"><div class="stick"><h2>{{$.Labels.Path}}</h2><ol class="track">
{{range .}}<li><div class="when">{{.when}}</div><h3>{{.title}}</h3><p>{{.text}}</p></li>
{{end}}</ol></div></section>{{end}}
{{if or .Works .Skills}}<section id="works"><h2>{{.Labels.Works}}</h2>
{{with .Skills}}<p id="skills-hint">{{$.Labels.Skills}}</p>
<div class="skills" role="group" aria-labelledby="skills-hint">{{range .}}<button type="button" aria-pressed="false" data-works="{{range .Works}}{{.}} {{end}}">{{.Name}}</button>
{{end}}</div><p id="used-in" role="status" data-label="{{$.Labels.UsedIn}}"></p>{{end}}
<ol class="works">
{{range .Works}}<li id="work-{{.ID}}"><div><h3>{{.Text.title}}</h3><p class="mark">{{if eq .Kind "case"}}{{$.Labels.ForWork}}{{else}}{{$.Labels.Personal}}{{end}}</p></div>
<div><p>{{.Text.summary}}</p>{{template "facts" (card $.Labels .Text)}}<p><a href="/{{$.Lang}}/{{.Kind}}s/{{.Slug}}">{{$.Labels.More}}</a></p></div></li>
{{end}}</ol></section>
<script>{const list=document.querySelector(".works"),all=[...list.children],bs=document.querySelectorAll(".skills button"),st=document.getElementById("used-in");
const open=li=>all.forEach(o=>{o.classList.toggle("on",o===li);o.querySelector("h3 button").setAttribute("aria-expanded",o===li)});
for(const li of all){const h=li.querySelector("h3"),b=document.createElement("button");b.type="button";b.append(...h.childNodes);h.append(b);
b.onclick=()=>{open(li);b.scrollIntoView({block:"nearest"})}}
if(all.length){list.classList.add("panel");open(all[0])}
bs.forEach(b=>b.onclick=()=>{const on=b.getAttribute("aria-pressed")!=="true",ids=b.dataset.works.split(" "),lit=all.filter(li=>on&&ids.includes(li.id.slice(5)));
bs.forEach(o=>o.setAttribute("aria-pressed",on&&o===b));list.classList.toggle("pick",on);
all.forEach(li=>li.classList.toggle("lit",lit.includes(li)));
if(lit.length&&!lit.some(li=>li.classList.contains("on")))open(lit[0]);
st.textContent=lit.length?st.dataset.label+": "+lit.map(li=>li.querySelector("h3").textContent).join(", "):""})}</script>{{end}}
{{with .Principles}}<section class="principles" id="principles"><h2>{{$.Labels.Principles}}</h2><ol class="creed">
<li><h3>{{.title1}}</h3><p>{{.text1}}</p></li>
<li><h3>{{.title2}}</h3><p>{{.text2}}</p></li>
<li><h3>{{.title3}}</h3><p>{{.text3}}</p></li>
</ol></section>{{end}}
{{if .Notes}}<section id="notes"><h2>{{.Labels.LastNotes}}</h2>{{template "tiles" .Board}}
<p><a href="/{{.Lang}}/blog/">{{.Labels.AllNotes}}</a></p></section>{{end}}
{{with .Contacts}}<section class="contacts" id="contacts"><h2>{{$.Labels.Contacts}}</h2>
{{if $.Open}}<p class="offers">{{$.Labels.Open}}</p>{{end}}
<p>{{.text}}</p>
<ul>
<li><a href="{{web .telegram}}" data-umami-event="contact-telegram" data-umami-event-lang="{{$.Lang}}">Telegram</a></li>
<li><a href="mailto:{{.email}}" data-umami-event="contact-email" data-umami-event-lang="{{$.Lang}}" aria-label="{{$.Labels.Email}}">{{.email}}</a></li>
<li><a href="tel:{{dial .phone}}" data-umami-event="contact-phone" data-umami-event-lang="{{$.Lang}}" aria-label="{{$.Labels.Phone}}">{{.phone}}</a></li>
<li><a href="{{web .linkedin}}" data-umami-event="contact-{{if hh .linkedin}}hh{{else}}linkedin{{end}}" data-umami-event-lang="{{$.Lang}}">{{if hh .linkedin}}hh{{else}}LinkedIn{{end}}</a></li>
<li><a href="{{web .github}}" data-umami-event="contact-github" data-umami-event-lang="{{$.Lang}}">GitHub</a></li>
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
	Task, Actions, Result, Why, Features, Design                                 string // the questions a Case or Project answers
	Skills, UsedIn                                                               string
	Blog, LastNotes, AllNotes, NoNotes                                           string
	Topics, Contents, Calendar, Earlier, Later                                   string // tiles of the Notes board
	Reply, Write                                                                 string // the question to the reader and the link to Telegram
	Months, Weekdays                                                             string // names through a space, from January and Monday
	Experience, SkillList                                                        string // headings of the Résumé PDF
	Demo, Concept                                                                string // captions of pictures
	Picture, Zoom, Close                                                         string // buttons of the laptop with pictures
	Live, Full, Replay                                                           string // the Demonstration in the laptop and its buttons
	DayFormat                                                                    string // a time layout
	Owner                                                                        string // the owner's name, which ends page titles
	HomeTitle                                                                    string // the Home title after the name
	Locale                                                                       string // for Open Graph
}

// WeekdayNames lists the short names from Monday.
func (l labels) WeekdayNames() []string { return strings.Fields(l.Weekdays) }

var siteLabels = map[string]labels{
	"ru": {Contact: "Связаться", Resume: "Резюме PDF", Path: "Путь", Principles: "Принципы", Contacts: "Контакты",
		Open: "Открыт к предложениям", Menu: "Разделы", Theme: "Тема", Email: "Почта", Phone: "Телефон",
		Works: "Проекты и кейсы", Personal: "Личное", ForWork: "Для работы", More: "Подробнее", NoTranslation: "нет перевода",
		Role: "Роль", Years: "Годы", Stack: "Стек", Status: "Статус",
		Task: "Какая была задача?", Actions: "Что ты сделал?", Result: "Какой результат?", Why: "Зачем ты это сделал?", Features: "Что он умеет?", Design: "Как он устроен?",
		Picture: "Скриншот", Zoom: "Открыть скриншот крупно", Close: "Закрыть",
		Live: "Демонстрация", Full: "На весь экран", Replay: "Показать сначала",
		Skills: "Навыки: нажмите, чтобы увидеть, где применял", UsedIn: "Применял здесь",
		Blog: "Заметки", LastNotes: "Последние заметки", AllNotes: "Все заметки", NoNotes: "Заметок пока нет.",
		Topics: "Темы", Contents: "Содержание", Calendar: "Календарь", Earlier: "Предыдущий месяц с заметками", Later: "Следующий месяц с заметками",
		Reply: "Есть что ответить?", Write: "Напишите в Telegram", Weekdays: "пн вт ср чт пт сб вс",
		Months:     "Январь Февраль Март Апрель Май Июнь Июль Август Сентябрь Октябрь Ноябрь Декабрь",
		Experience: "Опыт", SkillList: "Навыки", Demo: "демо-данные", Concept: "концепт", DayFormat: "02.01.2006",
		Owner: "Амир Юсупов", HomeTitle: "автоматизация и управление IT-проектами", Locale: "ru_RU"},
	"en": {Contact: "Contact", Resume: "Résumé PDF", Path: "Path", Principles: "Principles", Contacts: "Contacts",
		Open: "Open to offers", Menu: "Sections", Theme: "Theme", Email: "Email", Phone: "Phone",
		Works: "Projects and cases", Personal: "Personal", ForWork: "For work", More: "Read more", NoTranslation: "no translation",
		Role: "Role", Years: "Years", Stack: "Stack", Status: "Status",
		Task: "What was the task?", Actions: "What did you do?", Result: "What was the result?", Why: "Why did you build it?", Features: "What can it do?", Design: "How does it work?",
		Picture: "Screenshot", Zoom: "Enlarge the screenshot", Close: "Close",
		Live: "Live demo", Full: "Full screen", Replay: "Play again",
		Skills: "Skills: press one to see where I used it", UsedIn: "Used in",
		Blog: "Notes", LastNotes: "Latest notes", AllNotes: "All notes", NoNotes: "No notes yet.",
		Topics: "Topics", Contents: "Contents", Calendar: "Calendar", Earlier: "Previous month with notes", Later: "Next month with notes",
		Reply: "Something to say?", Write: "Write to me on Telegram", Weekdays: "Mo Tu We Th Fr Sa Su",
		Months:     "January February March April May June July August September October November December",
		Experience: "Experience", SkillList: "Skills", Demo: "demo data", Concept: "concept", DayFormat: "Jan 2, 2006",
		Owner: "Amir Yusupov", HomeTitle: "automation and IT project management", Locale: "en_US"},
	"uz": {Contact: "Boğlanish", Resume: "Rezyume PDF", Path: "Yöl", Principles: "Tamoyillar", Contacts: "Kontaktlar",
		Open: "Takliflarga oçiq", Menu: "Bölimlar", Theme: "Mavzu", Email: "Poçta", Phone: "Telefon",
		Works: "Loyihalar va keyslar", Personal: "Şaxsiy", ForWork: "Iş uçun", More: "Batafsil", NoTranslation: "tarjima yöq",
		Role: "Rol", Years: "Yillar", Stack: "Stek", Status: "Holat",
		Task: "Vazifa nima edi?", Actions: "Nima qilding?", Result: "Natija qanday böldi?", Why: "Nega buni qilding?", Features: "U nimalarni qila oladi?", Design: "U qanday işlaydi?",
		Picture: "Skrinşot", Zoom: "Skrinşotni kattalaştiriş", Close: "Yopiş",
		Live: "Namoyiş", Full: "Töliq ekran", Replay: "Boşidan körsatiş",
		Skills: "Könikmalar: qayerda qöllaganimni köriş uçun bosing", UsedIn: "Qöllangan joylar",
		Blog: "Qaydlar", LastNotes: "Söngi qaydlar", AllNotes: "Barça qaydlar", NoNotes: "Hozirça qaydlar yöq.",
		Topics: "Mavzular", Contents: "Mundarija", Calendar: "Taqvim", Earlier: "Qaydlar bor oldingi oy", Later: "Qaydlar bor keyingi oy",
		Reply: "Fikringiz bormi?", Write: "Telegramda yozing", Weekdays: "Du Se Ço Pa Ju Şa Ya",
		Months:     "Yanvar Fevral Mart Aprel May Iyun Iyul Avgust Sentabr Oktabr Noyabr Dekabr",
		Experience: "Tajriba", SkillList: "Könikmalar", Demo: "demo maʼlumotlar", Concept: "konsept", DayFormat: "02.01.2006",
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
	Board       board
	Contacts    fields // nil until published
	Open        bool   // the Плашка «Открыт к предложениям» is on
	OG          string // the address of the OG picture, empty until the Hero is published and in a preview
	NoIndex     bool   // a draft shown to the owner, kept out of search
}

// recordPage is the page of one Case, Project or Note in one language.
type recordPage struct {
	seo
	Lang, Title, Kind string
	Switch            []langLink
	Labels            labels
	Text              fields        // nil: no Translation in this language, the page is a 404
	Note              note          // the rest is of a Note; its published text is Text
	Body              template.HTML // the rendered text
	Chapters          []chapter
	Tags              []string
	Months            []month // of all published Notes
	Related           []note
	Telegram          string
	OG                string // the address of the OG picture, empty in a preview
	Demo              string // the address of the Demonstration, empty without one; the pictures stand in for it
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
	p.Board = newBoard(lang, p.Notes, "", false) // Contacts follow right after it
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
	p.Demo = demoOf(kind, slug)
	if kind == "note" {
		var err error
		if p.Note, err = c.note(ctx, id); err != nil {
			return p, err
		}
		notes, err := c.publishedNotes(ctx, lang, "")
		if err != nil {
			return p, err
		}
		p.Tags, p.Months, p.Related = p.Note.Tags, calendar(lang, notes), related(p.Note, notes)
		if p.Telegram, err = c.telegram(ctx, lang); err != nil {
			return p, err
		}
		body, err := renderMarkdown(p.Text["body"], lang, "")
		if err != nil {
			return p, err
		}
		p.Body, p.Chapters = chapters(body)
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
	assetRoutes(mux)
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
