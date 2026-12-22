package main

import (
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
<meta name="viewport" content="width=device-width, initial-scale=1">{{if .Preview}}<meta name="robots" content="noindex">{{end}}<title>Amir Yusupov</title></head><body>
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
</main>
</body></html>{{end}}
`))

// labels are the site's own words, which live in code rather than in Content.
type labels struct{ Contact, Resume string }

var siteLabels = map[string]labels{
	"ru": {"Связаться", "Резюме PDF"},
	"en": {"Contact", "Résumé PDF"},
	"uz": {"Boğlanish", "Rezyume PDF"},
}

type homePage struct {
	Lang    string
	Langs   []string
	Labels  labels
	Hero    fields // nil until the Hero is published
	Preview bool   // a draft shown to the owner, kept out of search
}

// renderHome writes the Home page with the given Hero.
func renderHome(w http.ResponseWriter, lang string, hero fields, preview bool) {
	p := homePage{Lang: lang, Langs: langs, Labels: siteLabels[lang], Hero: hero, Preview: preview}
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
			hero, err := c.published(r.Context(), "hero", lang)
			if err != nil {
				log.Printf("home %s: %v", lang, err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			renderHome(w, lang, hero, false)
		})
	}
}
