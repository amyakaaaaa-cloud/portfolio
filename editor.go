package main

import (
	"cmp"
	"errors"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

var _ = template.Must(adminPages.Parse(`
{{define "entry"}}{{template "head" (print .Title " — " .LangUpper)}}
<p><a href="/admin/">Админка</a>{{if .Experience}} · <a href="/admin/experience">Опыт</a>{{end}}{{if .Work}} · <a href="/admin/works">Кейсы и Проекты</a>{{end}}{{if .Note}} · <a href="/admin/notes">Заметки</a>{{end}}{{if .Skill}} · <a href="/admin/skills">Навыки</a>{{end}}{{if .Pictures}} · <a href="/admin/images">Картинки</a>{{end}}</p>
<h1>{{.Title}} — {{.LangUpper}}</h1>
<nav>{{range .Statuses}} <a href="/admin/{{.Entry}}/{{.Lang}}"{{if eq .Lang $.Lang}} aria-current="page"{{end}}>{{.LangUpper}}: {{.Status.Short}}</a>{{end}}</nav>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<p>{{.Status}} <a href="/admin/{{.Entry}}/{{.Lang}}/preview">Предпросмотр</a></p>
{{if .RU}}<section aria-label="Текст RU"><h2>RU, последний текст</h2>
{{range .Fields}}<p>{{index $.RU .Name}}</p>{{end}}</section>{{end}}
<form method="post" action="/admin/{{.Entry}}/{{.Lang}}">
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{range .Fields}}<p><label>{{.Label}} {{if .Long}}<textarea name="{{.Name}}" rows="{{if eq .Name "body"}}24{{else}}4{{end}}">{{.Value}}</textarea>{{else}}<input name="{{.Name}}" value="{{.Value}}">{{end}}</label></p>
{{end}}<p><button>Сохранить черновик</button></p>
{{if .Tony}}<fieldset><legend>Tony</legend>
<label>Что сделать{{if ne .Lang "ru"}}; пусто — перевести с RU{{end}} <textarea name="ask" rows="2">{{.Ask}}</textarea></label>
<p><button formaction="/admin/ask/{{.Entry}}/{{.Lang}}" onclick="this.textContent='Tony пишет, это до двух минут…'">Попросить Tony</button></p>
<p>Ответ станет новым черновиком. Ваш текст из полей сохранится в истории версий.</p></fieldset>
{{else}}<p>Tony не подключён: на сервере не задан DEEPSEEK_API_KEY.</p>{{end}}
</form>
<form method="post" action="/admin/{{.Entry}}/publish">
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="lang" value="{{.Lang}}">
<p><button>Опубликовать {{if .Alone}}{{.LangUpper}}{{else}}RU, EN и UZ{{end}}</button></p>
</form>
{{if and .Alone .OnSite}}<form method="post" action="/admin/{{.Entry}}/unpublish">
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="lang" value="{{.Lang}}">
<p><button>Снять с публикации {{.LangUpper}}</button> Страница пропадёт с сайта, текст и версии останутся.</p>
</form>{{end}}
{{with .History}}<section aria-label="История версий"><h2>История версий</h2><ol>
{{range $v := .}}<li><p>{{.Created.Format "02.01.2006 15:04"}}{{if .OnSite}}, на сайте{{end}}</p>
{{range $.Fields}}<p>{{index $v.Fields .Name}}</p>{{end}}
<form method="post" action="/admin/{{$.Entry}}/{{$.Lang}}/restore/{{.ID}}">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Вернуть как черновик</button></form></li>
{{end}}</ol></section>{{end}}
</body></html>{{end}}

{{define "statuses"}}<p>{{range .}}<a href="/admin/{{.Entry}}/{{.Lang}}">{{.LangUpper}}: {{.Status.Short}}</a> {{end}}</p>{{end}}

{{define "experience"}}{{template "head" "Опыт"}}
<p><a href="/admin/">Админка</a></p>
<h1>Опыт</h1>
<p>Запись с отметкой «Показывать в Пути» видна в ленте на Главной, без отметки — только в Резюме PDF. Порядок записей — порядок карточек на Главной.</p>
<form method="post" action="/admin/experience"><input type="hidden" name="csrf" value="{{.CSRF}}"><p><button>Добавить запись</button></p></form>
{{with .Records}}<ol>{{range $i, $e := .}}<li id="exp-{{.ID}}">
<p><a href="/admin/{{.Entry}}/ru">{{or .RU.title "Без текста"}}</a> {{.RU.when}}{{if .InPath}}, в Пути{{end}}</p>
{{template "statuses" $.Statuses.Of .Entry}}
<form method="post" action="/admin/experience/{{.ID}}/path"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label><input type="checkbox" name="in_path" value="1"{{if .InPath}} checked{{end}}> Показывать в Пути</label> <button>Сохранить</button></form>
<form method="post" action="/admin/experience/{{.ID}}/up"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button aria-label="Выше"{{if eq $i 0}} disabled{{end}}>↑</button></form>
<form method="post" action="/admin/experience/{{.ID}}/down"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button aria-label="Ниже"{{if eq $i $.Last}} disabled{{end}}>↓</button></form>
</li>
{{end}}</ol>{{else}}<p>Записей ещё нет.</p>{{end}}
</body></html>{{end}}

{{define "works"}}{{template "head" "Кейсы и Проекты"}}
<p><a href="/admin/">Админка</a></p>
<h1>Кейсы и Проекты</h1>
<p>Кейс — рабочий проект у работодателя, Проект — личный. Порядок здесь — порядок в панели на Главной. Каждый Перевод публикуется отдельно в редакторе записи. Адрес один на все Переводы; старый адрес опубликованной записи ведёт на новый (301).</p>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<form method="post" action="/admin/works"><input type="hidden" name="csrf" value="{{.CSRF}}">
<p><label>Вид <select name="kind"><option value="case">Кейс</option><option value="project">Проект</option></select></label>
<label>Адрес латиницей <input name="slug" required pattern="[a-z0-9]+(-[a-z0-9]+)*" placeholder="service-intelligence"></label> <button>Добавить</button></p></form>
{{with .Works}}<ol>{{range $i, $w := .}}<li id="work-{{.ID}}">
<p>{{if eq .Kind "case"}}Кейс{{else}}Проект{{end}}: <a href="/admin/{{.Entry}}/ru">{{or .RU.title "Без текста"}}</a> — /{{.Kind}}s/{{.Slug}}</p>
{{template "statuses" $.Statuses.Of .Entry}}
<form method="post" action="/admin/works/{{.ID}}/slug"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label>Адрес <input name="slug" value="{{.Slug}}" required pattern="[a-z0-9]+(-[a-z0-9]+)*"></label> <button>Сменить адрес</button></form>
<form method="post" action="/admin/works/{{.ID}}/up"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button aria-label="Выше"{{if eq $i 0}} disabled{{end}}>↑</button></form>
<form method="post" action="/admin/works/{{.ID}}/down"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button aria-label="Ниже"{{if eq $i $.Last}} disabled{{end}}>↓</button></form>
<form method="post" action="/admin/works/{{.ID}}/delete"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label><input type="checkbox" name="confirm" value="1" required> Да, удалить насовсем со всеми языками и версиями</label> <button>Удалить</button></form>
</li>
{{end}}</ol>{{else}}<p>Записей ещё нет.</p>{{end}}
</body></html>{{end}}

{{define "skills"}}{{template "head" "Навыки"}}
<p><a href="/admin/">Админка</a></p>
<h1>Навыки</h1>
<p>Отметьте Кейсы и Проекты, где навык применялся: на Главной нажатие на навык подсветит их в панели. Отметки меняют сайт сразу. Навык виден на сайте, когда опубликован на RU, EN и UZ и отмечена хотя бы одна запись, опубликованная на этом языке.</p>
<form method="post" action="/admin/skills"><input type="hidden" name="csrf" value="{{.CSRF}}"><p><button>Добавить навык</button></p></form>
{{with .Skills}}<ol>{{range $s := .}}<li id="skill-{{.ID}}">
<p><a href="/admin/{{.Entry}}/ru">{{or .RU.skill "Без текста"}}</a></p>
{{template "statuses" $.Statuses.Of .Entry}}
{{if $.Works}}<form method="post" action="/admin/skills/{{.ID}}/works"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<fieldset><legend>Где применялся</legend>
{{range $.Works}}<label><input type="checkbox" name="work" value="{{.ID}}"{{if $s.UsedIn .ID}} checked{{end}}> {{or .RU.title .Slug}}</label>
{{end}}</fieldset> <button>Сохранить</button></form>{{else}}<p>Сначала добавьте Кейс или Проект.</p>{{end}}
</li>
{{end}}</ol>{{else}}<p>Навыков ещё нет.</p>{{end}}
</body></html>{{end}}

{{define "review"}}{{template "head" "Проверить"}}
<p><a href="/admin/">Админка</a></p>
<h1>Проверить</h1>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
{{range $r := .Items}}<section id="{{.Entry}}-{{.Lang}}" aria-label="{{.Title}} — {{.LangUpper}}">
<h2>{{.Title}} — {{.LangUpper}}</h2>
<div><h3>Сейчас на сайте{{if .Source}}: перевода нет, исходный RU{{end}}</h3>
{{if .Now}}{{range .Names}}<p>{{index $r.Now .}}</p>{{end}}{{else}}<p>Ещё не на сайте.</p>{{end}}</div>
<div><h3>Станет</h3>{{range .Names}}<p>{{index $r.Next .}}</p>{{end}}</div>
<form method="post" action="/admin/review/{{.Entry}}/{{.Lang}}/{{.Version}}/publish">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Опубликовать</button></form>
<p><a href="/admin/{{.Entry}}/{{.Lang}}">Править</a> <a href="/admin/{{.Entry}}/{{.Lang}}/preview">Предпросмотр</a></p>
<form method="post" action="/admin/review/{{.Entry}}/{{.Lang}}/{{.Version}}/reject">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Отклонить</button></form>
</section>
{{else}}<p>Нечего проверять.</p>{{end}}
</body></html>{{end}}
`))

// noAltProblem tells the owner how to describe the pictures of the Translation.
func noAltProblem(lang string) string {
	return "Не опубликовано: впишите описание каждой картинки на " + strings.ToUpper(lang) + " в квадратные скобки: ![что на картинке](адрес)."
}

// ownOGProblem tells the owner what the field "og" takes.
const ownOGProblem = "Не опубликовано: в поле «Своя OG-картинка» нужен код картинки со страницы «Картинки» или пустота. Проверьте каждый язык, который публикуете."

// field is one input of the entry editor.
type field struct {
	Name, Label, Value string
	Long               bool // a paragraph, not a line
}

type entryEditor struct {
	Entry, Title, Lang, LangUpper, CSRF, Error string
	Experience, Work, Note, Skill, OnSite      bool
	Alone                                      bool   // each language publishes by itself
	Pictures                                   bool   // some field takes an uploaded picture
	Tony                                       bool   // DeepSeek is connected
	Ask                                        string // the instruction to Tony, kept when he fails
	Status                                     translationStatus
	Statuses                                   []langStatus // of every language
	Fields                                     []field
	RU                                         fields
	History                                    []version
}

type experienceList struct {
	CSRF     string
	Records  []experienceRecord
	Last     int
	Statuses statuses
}

type worksList struct {
	CSRF, Error string
	Works       []work
	Last        int
	Statuses    statuses
}

type skillsList struct {
	CSRF     string
	Skills   []skill
	Works    []work
	Statuses statuses
}

type reviewQueue struct {
	CSRF, Error string
	Items       []review
}

// entryTitles name the entries in the admin.
var entryTitles = map[string]string{"hero": "Герой", "principles": "Принципы", "contacts": "Контакты"}

// fieldLabels name the fields in the editor.
var fieldLabels = map[string]string{
	"name": "Имя", "title": "Заголовок", "subtitle": "Подзаголовок",
	"title1": "Принцип 1", "text1": "Пояснение 1", "title2": "Принцип 2", "text2": "Пояснение 2", "title3": "Принцип 3", "text3": "Пояснение 3",
	"when": "Когда: год или «Дальше»", "text": "Текст",
	"telegram": "Telegram, ссылка https://t.me/…", "email": "Почта", "phone": "Телефон",
	"linkedin": "LinkedIn или hh, ссылка", "github": "GitHub, ссылка",
	"role": "Роль", "years": "Годы", "stack": "Стек", "status": "Статус, честно: в работе, заморожен, закрыт…",
	"summary": "Описание для панели на Главной", "task": "Задача", "actions": "Действия", "result": "Результат",
	"why": "Зачем сделал", "features": "Что умеет", "design": "Как устроен", "skill": "Навык",
	"body": "Текст, Markdown; картинка: ![описание](адрес)", "images": "Картинки, можно без них: ![описание](адрес), каждая с новой строки",
	"og":        "Своя OG-картинка для соцсетей, лучше 1200×630: код со страницы «Картинки»; пусто — сайт нарисует из заголовка",
	"seo_title": "Заголовок для поиска целиком; пусто — сайт соберёт сам", "seo_description": "Описание для поиска, до 160 знаков, без телефона; пусто — сайт возьмёт из текста",
}

// longFields are paragraphs in the editor besides the text… ones.
var longFields = map[string]bool{"summary": true, "task": true, "actions": true, "result": true, "why": true, "features": true, "design": true, "body": true, "images": true, "seo_description": true}

// entryTitle names any entry in the admin.
func entryTitle(entry string) string {
	if id, ok := experienceID(entry); ok {
		return "Опыт, запись " + strconv.FormatInt(id, 10)
	}
	if id, ok := skillID(entry); ok {
		return "Навык, запись " + strconv.FormatInt(id, 10)
	}
	if kind, id, ok := pageOf(entry); ok {
		return map[string]string{"case": "Кейс", "project": "Проект", "note": "Заметка"}[kind] + ", запись " + strconv.FormatInt(id, 10)
	}
	return entryTitles[entry]
}

// Title names the entry in the review queue.
func (r review) Title() string { return entryTitle(r.Entry) }

// editorRoutes serves the Editor: drafts per language, published together or, for Cases, Projects and Notes, one by one,
// and the Experience, Cases and Projects, Notes, and Skills lists.
func editorRoutes(mux *http.ServeMux, a auth, c content, tony agentConfig) {
	page := func(w http.ResponseWriter, r *http.Request, status int, entry, lang, csrf, problem string) {
		draft, st, err := c.draft(r.Context(), entry, lang)
		if errors.Is(err, errUnknown) {
			http.NotFound(w, r)
			return
		}
		_, isExp := experienceID(entry)
		kind, _, alone := pageOf(entry)
		_, isSkill := skillID(entry)
		p := entryEditor{Entry: entry, Title: entryTitle(entry), Lang: lang, LangUpper: strings.ToUpper(lang), CSRF: csrf, Error: problem,
			Experience: isExp, Work: alone && kind != "note", Note: kind == "note", Alone: alone, Pictures: slices.Contains(fieldNames(entry), "og"), Skill: isSkill, OnSite: st.OnSite(), Status: st,
			Tony: tony.deepseekKey != "", Ask: r.PostFormValue("ask")}
		names, _ := fieldsOf(entry)
		for _, n := range names {
			p.Fields = append(p.Fields, field{n, fieldLabels[n], draft[n], strings.HasPrefix(n, "text") || longFields[n]})
		}
		if err == nil && lang != "ru" {
			if p.RU, _, err = c.draft(r.Context(), entry, "ru"); len(p.RU) == 0 {
				p.RU = nil
			}
		}
		if err == nil {
			var all statuses
			all, err = c.statuses(r.Context())
			p.Statuses = all.Of(entry)
		}
		if err == nil {
			p.History, err = c.history(r.Context(), entry, lang)
		}
		if err != nil {
			log.Printf("editor %s: %v", entry, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "entry", p)
	}

	mux.HandleFunc("GET /admin/{entry}/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		page(w, r, http.StatusOK, r.PathValue("entry"), r.PathValue("lang"), csrf, "")
	}))
	mux.HandleFunc("POST /admin/{entry}/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		names, _ := fieldsOf(entry)
		in := fields{}
		for _, name := range names {
			in[name] = r.PostFormValue(name)
		}
		err := c.saveDraft(r.Context(), entry, lang, in)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("save %s: %v", entry, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/"+entry+"/"+lang, http.StatusSeeOther)
		}
	}))
	// Tony answers with a new draft. The text in the fields is saved first, so neither his answer nor his failure loses it.
	mux.HandleFunc("POST /admin/ask/{entry}/{lang}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		fail := func(err error) {
			if errors.Is(err, errUnknown) {
				http.NotFound(w, r)
				return
			}
			log.Printf("ask %s %s: %v", entry, lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		draft, _, err := c.draft(r.Context(), entry, lang)
		if err != nil {
			fail(err)
			return
		}
		names, _ := fieldsOf(entry)
		in, edited := fields{}, false
		for _, name := range names {
			in[name] = normalize(lang, name, strings.ReplaceAll(r.PostFormValue(name), "\r\n", "\n")) // forms send CRLF
			edited = edited || in[name] != strings.ReplaceAll(draft[name], "\r\n", "\n")
		}
		if edited {
			if err := c.saveDraft(r.Context(), entry, lang, in); err != nil {
				fail(err)
				return
			}
		}
		instruction := strings.TrimSpace(r.PostFormValue("ask"))
		task := map[string]any{"язык": lang, "черновик": in}
		if lang != "ru" {
			ru, _, err := c.draft(r.Context(), entry, "ru") // the text the editor shows next to the fields
			if err != nil {
				fail(err)
				return
			}
			if instruction == "" && len(ru) == 0 {
				page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf, "Переводить нечего: сначала сохраните текст RU.")
				return
			}
			task["исходный_ru"] = ru
		}
		if instruction == "" && lang == "ru" {
			page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf, "Напишите, что Tony должен сделать.")
			return
		}
		task["задание"] = cmp.Or(instruction, translateTask(lang))
		answer, err := tony.write(r.Context(), names, task)
		if err != nil {
			log.Printf("ask %s %s: %v", entry, lang, err)
			page(w, r, http.StatusBadGateway, entry, lang, csrf, "Tony не справился, ваш текст сохранён. Причина: "+err.Error())
			return
		}
		if err := c.saveDraft(r.Context(), entry, lang, answer); err != nil {
			fail(err)
			return
		}
		http.Redirect(w, r, "/admin/"+entry+"/"+lang, http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /admin/{entry}/publish", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		entry, lang := r.PathValue("entry"), r.PostFormValue("lang")
		if !slices.Contains(langs, lang) {
			lang = "ru"
		}
		var incomplete incompleteError
		_, _, alone := pageOf(entry)
		err := c.publish(r.Context(), entry, lang)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case errors.As(err, &incomplete) && alone:
			page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf, "Не опубликовано: заполните все поля "+strings.ToUpper(lang)+".")
		case errors.Is(err, errNoAlt):
			page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf, noAltProblem(lang))
		case errors.Is(err, errOwnOG):
			page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf, ownOGProblem)
		case errors.As(err, &incomplete):
			page(w, r, http.StatusUnprocessableEntity, entry, lang, csrf,
				"Не опубликовано: нужны все поля на RU, EN и UZ. Не заполнено: "+strings.ToUpper(strings.Join(incomplete.langs, ", "))+".")
		case err != nil:
			log.Printf("publish %s: %v", entry, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/"+entry+"/"+lang, http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("GET /admin/{entry}/{lang}/preview", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		if !known(entry, lang) {
			http.NotFound(w, r)
			return
		}
		if kind, id, ok := pageOf(entry); ok {
			slug, err := c.slugOf(r.Context(), kind, id)
			var p recordPage
			if err == nil {
				p, err = buildPage(r.Context(), c, lang, entry, slug, true)
			}
			switch {
			case errors.Is(err, errUnknown):
				http.NotFound(w, r)
			case err != nil:
				log.Printf("preview %s: %v", entry, err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			default:
				renderSite(w, p.Template(), p)
			}
			return
		}
		p, err := home(r.Context(), c, lang, entry)
		if err != nil {
			log.Printf("preview %s: %v", entry, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		renderSite(w, "home", p)
	}))
	mux.HandleFunc("POST /admin/{entry}/unpublish", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		entry, lang := r.PathValue("entry"), r.PostFormValue("lang")
		err := c.unpublish(r.Context(), entry, lang)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("unpublish %s %s: %v", entry, lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/"+entry+"/"+lang, http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /admin/{entry}/{lang}/restore/{id}", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		err = c.restore(r.Context(), entry, lang, id)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("restore %s: %v", entry, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/"+entry+"/"+lang, http.StatusSeeOther)
		}
	}))

	mux.HandleFunc("GET /admin/experience", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		list, err := c.experience(r.Context())
		var st statuses
		if err == nil {
			st, err = c.statuses(r.Context())
		}
		if err != nil {
			log.Printf("experience: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, http.StatusOK, "experience", experienceList{CSRF: csrf, Records: list, Last: len(list) - 1, Statuses: st})
	}))
	mux.HandleFunc("POST /admin/experience", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		id, err := c.addExperience(r.Context())
		if err != nil {
			log.Printf("add experience: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/admin/exp-"+strconv.FormatInt(id, 10)+"/ru", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /admin/experience/{id}/{action}", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch r.PathValue("action") {
		case "path":
			err = c.setInPath(r.Context(), id, r.PostFormValue("in_path") != "")
		case "up":
			err = c.move(r.Context(), "experience", id, -1)
		case "down":
			err = c.move(r.Context(), "experience", id, +1)
		default:
			http.NotFound(w, r)
			return
		}
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("experience %d: %v", id, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/experience#exp-"+strconv.FormatInt(id, 10), http.StatusSeeOther)
		}
	}))

	worksPage := func(w http.ResponseWriter, r *http.Request, status int, csrf, problem string) {
		list, err := c.works(r.Context())
		var st statuses
		if err == nil {
			st, err = c.statuses(r.Context())
		}
		if err != nil {
			log.Printf("works: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "works", worksList{CSRF: csrf, Error: problem, Works: list, Last: len(list) - 1, Statuses: st})
	}
	// worksError answers a failed change of the list; false if there was none.
	worksError := func(w http.ResponseWriter, r *http.Request, csrf string, err error) bool {
		switch {
		case err == nil:
			return false
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case errors.Is(err, errSlug):
			worksPage(w, r, http.StatusUnprocessableEntity, csrf, "Адрес — строчные латинские буквы, цифры и дефисы, например service-intelligence.")
		case errors.Is(err, errSlugTaken):
			worksPage(w, r, http.StatusConflict, csrf, "Этот адрес уже занят другой записью.")
		default:
			log.Printf("works: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return true
	}
	mux.HandleFunc("GET /admin/works", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		worksPage(w, r, http.StatusOK, csrf, "")
	}))
	mux.HandleFunc("POST /admin/works", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		entry, err := c.addWork(r.Context(), r.PostFormValue("kind"), r.PostFormValue("slug"))
		if !worksError(w, r, csrf, err) {
			http.Redirect(w, r, "/admin/"+entry+"/ru", http.StatusSeeOther)
		}
	}))
	mux.HandleFunc("POST /admin/works/{id}/{action}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		back := "/admin/works#work-" + strconv.FormatInt(id, 10)
		switch r.PathValue("action") {
		case "slug":
			err = c.setSlug(r.Context(), id, r.PostFormValue("slug"))
		case "up":
			err = c.move(r.Context(), "works", id, -1)
		case "down":
			err = c.move(r.Context(), "works", id, +1)
		case "delete":
			// Deleting is for good, so the server, not only the form, insists on the confirmation.
			if r.PostFormValue("confirm") != "1" {
				worksPage(w, r, http.StatusUnprocessableEntity, csrf, "Не удалено: отметьте «Да, удалить насовсем».")
				return
			}
			err, back = c.deleteWork(r.Context(), id), "/admin/works"
		default:
			http.NotFound(w, r)
			return
		}
		if !worksError(w, r, csrf, err) {
			http.Redirect(w, r, back, http.StatusSeeOther)
		}
	}))

	noteRoutes(mux, a, c, tony)

	mux.HandleFunc("GET /admin/skills", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		list, err := c.skills(r.Context())
		var works []work
		if err == nil {
			works, err = c.works(r.Context())
		}
		var st statuses
		if err == nil {
			st, err = c.statuses(r.Context())
		}
		if err != nil {
			log.Printf("skills: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, http.StatusOK, "skills", skillsList{CSRF: csrf, Skills: list, Works: works, Statuses: st})
	}))
	mux.HandleFunc("POST /admin/skills", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		entry, err := c.addSkill(r.Context())
		if err != nil {
			log.Printf("add skill: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/admin/"+entry+"/ru", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /admin/skills/{id}/works", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil { // an unread form would look like no links and wipe them
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		var works []int64
		for _, v := range r.PostForm["work"] {
			work, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				http.Error(w, "bad work id", http.StatusBadRequest)
				return
			}
			works = append(works, work)
		}
		err = c.setSkillWorks(r.Context(), id, works)
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("skill %d: %v", id, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/skills#skill-"+strconv.FormatInt(id, 10), http.StatusSeeOther)
		}
	}))

	mux.HandleFunc("POST /admin/offers", a.owner(func(w http.ResponseWriter, r *http.Request, _ string) {
		if err := c.setOpenToOffers(r.Context(), r.PostFormValue("open") != ""); err != nil {
			log.Printf("offers: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
	}))

	queue := func(w http.ResponseWriter, r *http.Request, status int, csrf, problem string) {
		items, err := c.queue(r.Context())
		if err != nil {
			log.Printf("review queue: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "review", reviewQueue{CSRF: csrf, Error: problem, Items: items})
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
				"Не опубликовано: «"+entryTitle(entry)+"» впервые выходит сразу на RU, EN и UZ. Опубликуйте из редактора.")
		case errors.As(err, &incomplete):
			queue(w, r, http.StatusUnprocessableEntity, csrf, "Не опубликовано: заполните все поля "+strings.ToUpper(lang)+".")
		case errors.Is(err, errNoAlt):
			queue(w, r, http.StatusUnprocessableEntity, csrf, noAltProblem(lang))
		case errors.Is(err, errOwnOG):
			queue(w, r, http.StatusUnprocessableEntity, csrf, ownOGProblem)
		case err != nil:
			log.Printf("review %s %s: %v", entry, lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			http.Redirect(w, r, "/admin/review", http.StatusSeeOther)
		}
	}))
}
