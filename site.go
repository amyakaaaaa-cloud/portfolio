package main

import (
	"context"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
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

var sitePages = template.Must(template.New("").Parse(`
{{define "home"}}<!DOCTYPE html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">{{if .Preview}}<meta name="robots" content="noindex">{{end}}<title>Amir Yusupov</title>
<style>
html{scroll-behavior:smooth}
.track{display:flex;gap:16px;overflow-x:auto;scroll-snap-type:x mandatory;list-style:none;padding:0}
.track li{flex:0 0 min(80vw,320px);scroll-snap-align:start}
.creed{list-style:none;padding:0}
.creed li{min-height:100vh;min-height:100svh;display:flex;flex-direction:column;justify-content:center}
.track li,.creed li{animation:rise .6s ease-out both}
@keyframes rise{from{opacity:0;transform:translateY(24px)}}
@media (prefers-reduced-motion:reduce){html{scroll-behavior:auto}*,*::before,*::after{animation:none!important;transition:none!important}}
</style></head><body>
<header><nav aria-label="Язык / Language / Til">
{{- range .Langs}} <a href="/lang/{{.}}" rel="nofollow" hreflang="{{.}}"{{if eq . $.Lang}} aria-current="true"{{end}}>{{.}}</a>{{end}}
</nav></header>
<main>
{{with .Hero}}<section class="hero" id="top">
{{/* shortcut: a drawn placeholder until the Images module serves the real portrait. */ -}}
<svg class="portrait" viewBox="0 0 600 700" role="img" aria-label="{{.name}}"><circle cx="300" cy="230" r="130"/><path d="M60 700c0-170 110-280 240-280s240 110 240 280z"/></svg>
<div><p>{{.name}}</p>
<h1>{{.title}}</h1>
<p>{{.subtitle}}</p>
<p><a class="btn" href="#contacts">{{$.Labels.Contact}}</a> <a class="btn" href="/{{$.Lang}}/resume.pdf">{{$.Labels.Resume}}</a></p></div>
</section>{{end}}
{{with .Path}}<section class="path" id="path"><h2>{{$.Labels.Path}}</h2><ol class="track">
{{range .}}<li><b>{{.when}}</b><h3>{{.title}}</h3><p>{{.text}}</p></li>
{{end}}</ol></section>{{end}}
{{with .Principles}}<section class="principles" id="principles"><h2>{{$.Labels.Principles}}</h2><ol class="creed">
<li><h3>{{.title1}}</h3><p>{{.text1}}</p></li>
<li><h3>{{.title2}}</h3><p>{{.text2}}</p></li>
<li><h3>{{.title3}}</h3><p>{{.text3}}</p></li>
</ol></section>{{end}}
</main>
</body></html>{{end}}
`))

// labels are the site's own words, which live in code rather than in Content.
type labels struct{ Contact, Resume, Path, Principles string }

var siteLabels = map[string]labels{
	"ru": {"Связаться", "Резюме PDF", "Путь", "Принципы"},
	"en": {"Contact", "Résumé PDF", "Path", "Principles"},
	"uz": {"Boğlanish", "Rezyume PDF", "Yöl", "Tamoyillar"},
}

type homePage struct {
	Lang       string
	Langs      []string
	Labels     labels
	Hero       fields   // nil until the Hero is published
	Path       []fields // published records marked for the Path, in the owner's order
	Principles fields   // nil until published
	Preview    bool     // a draft shown to the owner, kept out of search
}

// home gathers the Home page in lang from published Content; the entry named by draft shows its newest version instead.
func home(ctx context.Context, c content, lang, draft string) (homePage, error) {
	p := homePage{Lang: lang, Langs: langs, Labels: siteLabels[lang], Preview: draft != ""}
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
	if p.Principles, err = text("principles"); err != nil {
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
	return p, err
}

// renderHome writes the Home page.
func renderHome(w http.ResponseWriter, p homePage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := sitePages.ExecuteTemplate(w, "home", p); err != nil {
		log.Printf("render home: %v", err)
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
		http.Redirect(w, r, "/"+lang+"/", http.StatusFound)
	})
	for _, lang := range langs {
		// Each language page shows itself as it is, whatever the cookie or browser says.
		mux.HandleFunc("GET /"+lang+"/{$}", func(w http.ResponseWriter, r *http.Request) {
			p, err := home(r.Context(), c, lang, "")
			if err != nil {
				log.Printf("home %s: %v", lang, err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			renderHome(w, p)
		})
	}
}
