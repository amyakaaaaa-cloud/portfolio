package main

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strings"
)

var _ = template.Must(adminPages.Parse(`
{{define "hero"}}{{template "head" (print "Герой — " .LANG)}}
<p><a href="/admin/">Админка</a></p>
<h1>Герой — {{.LANG}}</h1>
<nav>{{range .Langs}} <a href="/admin/hero/{{.}}"{{if eq . $.Lang}} aria-current="page"{{end}}>{{.}}</a>{{end}}</nav>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<p>{{.Status}}</p>
{{with .RU}}<section aria-label="Текст RU"><h2>RU</h2>
<p>{{.name}}</p><p>{{.title}}</p><p>{{.subtitle}}</p></section>{{end}}
<form method="post" action="/admin/hero/{{.Lang}}">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<p><label>Имя <input name="name" value="{{.Draft.name}}"></label></p>
<p><label>Заголовок <input name="title" value="{{.Draft.title}}"></label></p>
<p><label>Подзаголовок <input name="subtitle" value="{{.Draft.subtitle}}"></label></p>
<p><button>Сохранить черновик</button></p>
</form>
<form method="post" action="/admin/hero/publish">
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="lang" value="{{.Lang}}">
<p><button>Опубликовать RU, EN и UZ</button></p>
</form></body></html>{{end}}
`))

type heroEditor struct {
	Lang, LANG, CSRF, Status, Error string
	Langs                           []string
	Draft, RU                       fields
}

// editorRoutes serves the Editor: drafts per language, published together.
func editorRoutes(mux *http.ServeMux, a auth, c content) {
	page := func(w http.ResponseWriter, r *http.Request, status int, lang, csrf, problem string) {
		draft, unpublished, err := c.draft(r.Context(), "hero", lang)
		if errors.Is(err, errUnknown) {
			http.NotFound(w, r)
			return
		}
		p := heroEditor{Lang: lang, LANG: strings.ToUpper(lang), CSRF: csrf, Error: problem, Langs: langs, Draft: draft}
		if err == nil && lang != "ru" {
			p.RU, _, err = c.draft(r.Context(), "hero", "ru")
		}
		if err != nil {
			log.Printf("hero editor: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		switch {
		case draft["name"] == "" && !unpublished:
			p.Status = "Ещё нет текста."
		case unpublished:
			p.Status = "Есть неопубликованный черновик."
		default:
			p.Status = "На сайте."
		}
		render(w, status, "hero", p)
	}

	mux.HandleFunc("GET /admin/hero/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		page(w, r, http.StatusOK, r.PathValue("lang"), csrf, "")
	}))
	mux.HandleFunc("POST /admin/hero/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		lang := r.PathValue("lang")
		err := c.saveDraft(r.Context(), "hero", lang, fields{
			"name": r.PostFormValue("name"), "title": r.PostFormValue("title"), "subtitle": r.PostFormValue("subtitle")})
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("save hero: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/hero/"+lang, http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /admin/hero/publish", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		lang := r.PostFormValue("lang")
		if !slices.Contains(langs, lang) {
			lang = "ru"
		}
		var incomplete incompleteError
		err := c.publish(r.Context(), "hero")
		switch {
		case errors.As(err, &incomplete):
			page(w, r, http.StatusUnprocessableEntity, lang, csrf,
				"Не опубликовано: Герою нужны все поля на RU, EN и UZ. Не заполнено: "+strings.ToUpper(strings.Join(incomplete.langs, ", "))+".")
		case err != nil:
			log.Printf("publish hero: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/hero/"+lang, http.StatusSeeOther)
		}
	}))
}
