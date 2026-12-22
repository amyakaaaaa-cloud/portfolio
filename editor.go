package main

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

var _ = template.Must(adminPages.Parse(`
{{define "hero"}}{{template "head" (print "Герой — " .LangUpper)}}
<p><a href="/admin/">Админка</a></p>
<h1>Герой — {{.LangUpper}}</h1>
<nav>{{range .Langs}} <a href="/admin/hero/{{.}}"{{if eq . $.Lang}} aria-current="page"{{end}}>{{.}}</a>{{end}}</nav>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<p>{{.Status}} <a href="/admin/hero/{{.Lang}}/preview">Предпросмотр</a></p>
{{with .RU}}<section aria-label="Текст RU"><h2>RU, последний текст</h2>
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
</form>
{{with .History}}<section aria-label="История версий"><h2>История версий</h2><ol>
{{range .}}<li><p>{{.Created.Format "02.01.2006 15:04"}}{{if .OnSite}}, на сайте{{end}}</p>
<p>{{.Fields.name}}</p><p>{{.Fields.title}}</p><p>{{.Fields.subtitle}}</p>
<form method="post" action="/admin/hero/{{$.Lang}}/versions/{{.ID}}/restore">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Вернуть как черновик</button></form></li>
{{end}}</ol></section>{{end}}
</body></html>{{end}}

{{define "review"}}{{template "head" "Проверить"}}
<p><a href="/admin/">Админка</a></p>
<h1>Проверить</h1>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
{{range $r := .Items}}<section aria-label="{{index $.Titles .Entry}} — {{.LangUpper}}">
<h2>{{index $.Titles .Entry}} — {{.LangUpper}}</h2>
<div><h3>Сейчас на сайте{{if .Source}}: перевода нет, исходный RU{{end}}</h3>
{{if .Now}}{{range index $.Fields .Entry}}<p>{{index $r.Now .}}</p>{{end}}{{else}}<p>Ещё не на сайте.</p>{{end}}</div>
<div><h3>Станет</h3>{{range index $.Fields .Entry}}<p>{{index $r.Next .}}</p>{{end}}</div>
<form method="post" action="/admin/review/{{.Entry}}/{{.Lang}}/{{.Version}}/publish">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Опубликовать</button></form>
<p><a href="/admin/{{.Entry}}/{{.Lang}}">Править</a> <a href="/admin/{{.Entry}}/{{.Lang}}/preview">Предпросмотр</a></p>
<form method="post" action="/admin/review/{{.Entry}}/{{.Lang}}/{{.Version}}/reject">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Отклонить</button></form>
</section>
{{else}}<p>Нечего проверять.</p>{{end}}
</body></html>{{end}}
`))

type heroEditor struct {
	Lang, LangUpper, CSRF, Error string
	Status                       translationStatus
	Langs                        []string
	Draft, RU                    fields
	History                      []version
}

type reviewQueue struct {
	CSRF, Error string
	Items       []review
	Fields      map[string][]string
	Titles      map[string]string
}

// entryTitles name the entries in the admin.
var entryTitles = map[string]string{"hero": "Герой"}

// editorRoutes serves the Editor: drafts per language, published together.
func editorRoutes(mux *http.ServeMux, a auth, c content) {
	page := func(w http.ResponseWriter, r *http.Request, status int, lang, csrf, problem string) {
		draft, st, err := c.draft(r.Context(), "hero", lang)
		if errors.Is(err, errUnknown) {
			http.NotFound(w, r)
			return
		}
		p := heroEditor{Lang: lang, LangUpper: strings.ToUpper(lang), CSRF: csrf, Error: problem, Status: st, Langs: langs, Draft: draft}
		if err == nil && lang != "ru" {
			p.RU, _, err = c.draft(r.Context(), "hero", "ru")
		}
		if err == nil {
			p.History, err = c.history(r.Context(), "hero", lang)
		}
		if err != nil {
			log.Printf("hero editor: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "hero", p)
	}

	mux.HandleFunc("GET /admin/hero/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		page(w, r, http.StatusOK, r.PathValue("lang"), csrf, "")
	}))
	mux.HandleFunc("POST /admin/hero/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		lang := r.PathValue("lang")
		in := fields{}
		for _, name := range entryFields["hero"] {
			in[name] = r.PostFormValue(name)
		}
		err := c.saveDraft(r.Context(), "hero", lang, in)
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
	mux.HandleFunc("GET /admin/hero/{lang}/preview", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		lang := r.PathValue("lang")
		draft, _, err := c.draft(r.Context(), "hero", lang)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("preview hero: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			renderHome(w, lang, draft, true)
		}
	}))
	mux.HandleFunc("POST /admin/hero/{lang}/versions/{id}/restore", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		lang := r.PathValue("lang")
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		err = c.restore(r.Context(), "hero", lang, id)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("restore hero: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/hero/"+lang, http.StatusSeeOther)
		}
	}))

	queue := func(w http.ResponseWriter, r *http.Request, status int, csrf, problem string) {
		items, err := c.queue(r.Context())
		if err != nil {
			log.Printf("review queue: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "review", reviewQueue{CSRF: csrf, Error: problem, Items: items, Fields: entryFields, Titles: entryTitles})
	}
	mux.HandleFunc("GET /admin/review", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		queue(w, r, http.StatusOK, csrf, "")
	}))
	mux.HandleFunc("POST /admin/review/{entry}/{lang}/{id}/{action}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch r.PathValue("action") {
		case "publish":
			err = c.publishDraft(r.Context(), entry, lang, id)
		case "reject":
			err = c.reject(r.Context(), entry, lang, id)
		default:
			http.NotFound(w, r)
			return
		}
		var incomplete incompleteError
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case errors.Is(err, errStale):
			queue(w, r, http.StatusConflict, csrf, "Черновик изменился, пока вы его смотрели. Проверьте его ещё раз.")
		case errors.Is(err, errPublishAllFirst):
			queue(w, r, http.StatusUnprocessableEntity, csrf,
				"Не опубликовано: "+entryTitles[entry]+" впервые выходит сразу на RU, EN и UZ. Опубликуйте его из редактора.")
		case errors.As(err, &incomplete):
			queue(w, r, http.StatusUnprocessableEntity, csrf, "Не опубликовано: заполните все поля "+strings.ToUpper(lang)+".")
		case err != nil:
			log.Printf("review %s %s: %v", entry, lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/review", http.StatusSeeOther)
		}
	}))
}
