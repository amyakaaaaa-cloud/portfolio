package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// siteOrigin is the site's public address, for texts read away from it.
const siteOrigin = "https://amiryusupov.uz"

var (
	errDay  = errors.New("the date must be YYYY-MM-DD")
	errTags = errors.New("a Note needs 3 or 4 different Latin tags")
)

// note is one Note in a list. Text is the published text on the site and the newest RU text in the admin.
type note struct {
	ID   int64
	Slug string
	Day  time.Time
	Tags []string

	Cover, CoverDraft string // SVG shapes: on the site, and drawn but not yet there

	Text fields
}

// Entry names the Note's Translations.
func (n note) Entry() string { return "note-" + strconv.FormatInt(n.ID, 10) }

// TagList is the tags as the owner types them.
func (n note) TagList() string { return strings.Join(n.Tags, ", ") }

// newNote checks the address, date and comma-separated tags as typed.
func newNote(slug, day, tags string) (n note, err error) {
	if n.Slug, err = cleanSlug(slug); err != nil {
		return n, err
	}
	if n.Day, err = time.Parse(time.DateOnly, strings.TrimSpace(day)); err != nil {
		return n, errDay
	}
	for t := range strings.SplitSeq(tags, ",") {
		tag, err := cleanSlug(t)
		if err != nil {
			return n, errTags
		}
		if !slices.Contains(n.Tags, tag) {
			n.Tags = append(n.Tags, tag)
		}
	}
	if len(n.Tags) < 3 || len(n.Tags) > 4 {
		return n, errTags
	}
	return n, nil
}

// addNote adds a Note without texts and returns its entry.
func (c content) addNote(ctx context.Context, slug, day, tags string) (string, error) {
	if err := c.ownerOnly(); err != nil {
		return "", err
	}
	n, err := newNote(slug, day, tags)
	if err != nil {
		return "", err
	}
	err = pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO notes (slug, day, tags) VALUES ($1, $2, $3) RETURNING id`, n.Slug, n.Day, n.Tags).Scan(&n.ID)
		if err != nil {
			return taken(err)
		}
		// A live Note takes the address over from an old redirect.
		_, err = tx.Exec(ctx, `DELETE FROM note_redirects WHERE slug = $1`, n.Slug)
		return err
	})
	return n.Entry(), err
}

// setNote changes the address, date and tags of the Note, on the site at once.
// If any Translation is on the site, the old address answers with a 301.
func (c content) setNote(ctx context.Context, id int64, slug, day, tags string) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	n, err := newNote(slug, day, tags)
	if err != nil {
		return err
	}
	n.ID = id
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		var old string
		var onSite, same bool
		err := tx.QueryRow(ctx, `
			SELECT slug, (slug, day, tags) = ($2, $3::date, $4), EXISTS (SELECT 1 FROM translations WHERE entry = 'note-' || id AND published_version IS NOT NULL)
			FROM notes WHERE id = $1 FOR UPDATE`, n.ID, n.Slug, n.Day, n.Tags).Scan(&old, &same, &onSite)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnknown
		}
		if err != nil {
			return err
		}
		if same {
			return nil
		}
		if err := touch(ctx, tx, n.Entry()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE notes SET slug = $2, day = $3, tags = $4 WHERE id = $1`, n.ID, n.Slug, n.Day, n.Tags); err != nil {
			return taken(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM note_redirects WHERE slug = $1`, n.Slug); err != nil {
			return err
		}
		if !onSite || old == n.Slug {
			return nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO note_redirects (slug, note_id) VALUES ($1, $2)
			ON CONFLICT (slug) DO UPDATE SET note_id = excluded.note_id`, old, n.ID)
		return err
	})
}

// deleteNote removes the Note for good with every Translation, version and old address.
func (c content) deleteNote(ctx context.Context, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM notes WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errUnknown
		}
		return deleteTexts(ctx, tx, note{ID: id}.Entry())
	})
}

// note returns the Note without its text.
func (c content) note(ctx context.Context, id int64) (note, error) {
	n := note{ID: id}
	err := c.pool.QueryRow(ctx, `SELECT slug, day, tags, cover FROM notes WHERE id = $1`, id).Scan(&n.Slug, &n.Day, &n.Tags, &n.Cover)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, errUnknown
	}
	return n, err
}

// notes lists every Note, newest first, with its newest RU text.
func (c content) notes(ctx context.Context) ([]note, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT n.id, n.slug, n.day, n.tags, n.cover, n.cover_draft,
			coalesce((SELECT fields FROM versions WHERE entry = 'note-' || n.id AND lang = 'ru' ORDER BY id DESC LIMIT 1), '{}')
		FROM notes n ORDER BY n.day DESC, n.id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[note])
}

// publishedNotes lists the Notes published in lang, newest first; a tag, if not empty, keeps only the Notes with it.
// shortcut: callers that need three titles or a yes/no still read every text; add a limit when there are hundreds of Notes.
func (c content) publishedNotes(ctx context.Context, lang, tag string) ([]note, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT n.id, n.slug, n.day, n.tags, n.cover, '', v.fields FROM notes n
		JOIN translations t ON t.entry = 'note-' || n.id AND t.lang = $1
		JOIN versions v ON v.id = t.published_version
		WHERE $2 = '' OR $2 = ANY (n.tags)
		ORDER BY n.day DESC, n.id DESC`, lang, tag)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[note])
}

// markdown drops raw HTML and javascript: links, as goldmark does by default: the agent writes drafts too.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// renderMarkdown turns Markdown into HTML with captions in lang under marked pictures;
// origin is put before links and images that start at the site's root.
func renderMarkdown(src, lang, origin string) (template.HTML, error) {
	source := []byte(src)
	doc := markdown.Parser().Parse(text.NewReader(source))
	absolute := func(dest []byte) []byte {
		if bytes.HasPrefix(dest, []byte("/")) && !bytes.HasPrefix(dest, []byte("//")) {
			return append([]byte(origin), dest...)
		}
		return dest
	}
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n := n.(type) {
			case *ast.Link:
				n.Destination = absolute(n.Destination)
			case *ast.Image:
				if caption := pictureCaption(string(n.Destination), lang); caption != "" {
					small := ast.NewString([]byte(`<small class="mark" style="display:block">` + caption + `</small>`))
					small.SetCode(true) // written as it is
					n.Parent().InsertAfter(n.Parent(), n, small)
				}
				n.Destination = absolute(n.Destination)
			}
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err == nil {
		err = markdown.Renderer().Render(&out, source, doc)
	}
	return template.HTML(out.String()), err
}

// pictureWithoutAlt says the Markdown has a picture without a description.
func pictureWithoutAlt(src string) bool {
	source := []byte(src)
	found := false
	ast.Walk(markdown.Parser().Parse(text.NewReader(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the callback never fails
		if n.Kind() != ast.KindImage || !entering {
			return ast.WalkContinue, nil
		}
		described := false
		ast.Walk(n, func(n ast.Node, _ bool) (ast.WalkStatus, error) {
			t, ok := n.(*ast.Text)
			described = described || ok && len(bytes.TrimSpace(t.Segment.Value(source))) > 0
			return ast.WalkContinue, nil
		})
		found = found || !described
		return ast.WalkSkipChildren, nil
	})
	return found
}

// markdownTutuq applies typedTutuq to the text of Markdown and leaves code and link addresses as typed.
func markdownTutuq(src string) string {
	source := []byte(src)
	var out strings.Builder
	at := 0
	ast.Walk(markdown.Parser().Parse(text.NewReader(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the callback never fails
		if n.Kind() == ast.KindCodeSpan {
			return ast.WalkSkipChildren, nil
		}
		if t, ok := n.(*ast.Text); ok && entering && t.Segment.Start >= at {
			out.WriteString(src[at:t.Segment.Start])
			out.WriteString(typedTutuq.ReplaceAllString(src[t.Segment.Start:t.Segment.Stop], "${1}ʼ${2}"))
			at = t.Segment.Stop
		}
		return ast.WalkContinue, nil
	})
	return out.String() + src[at:]
}

// blogPage is the list of Notes in one language, or of those with Tag.
type blogPage struct {
	seo
	Lang, Title, Tag string
	Switch           []langLink
	Labels           labels
	Notes            []note
	Board            board
	Blog             bool   // the menu leads to the blog: the language has Notes
	OG               string // the address of the OG picture
	NoIndex          bool
}

// Template names the template of the page.
func (blogPage) Template() string { return "blog" }

// blog gathers the list; for a tag without published Notes in lang it returns errUnknown.
func blog(ctx context.Context, c content, lang, tag string) (blogPage, error) {
	p := blogPage{Lang: lang, Tag: tag, Labels: siteLabels[lang]}
	path := "/blog/"
	p.Title = p.Labels.Blog
	if tag != "" {
		path += "tag/" + tag
		p.Title = "#" + tag
	}
	p.Title += " — " + p.Labels.Owner
	p.OG = ogAddress("blog", lang, blogForOG(lang))
	for _, l := range langs {
		notes, err := c.publishedNotes(ctx, l, tag)
		if err != nil {
			return p, err
		}
		if l == lang {
			p.Notes = notes
		}
		p.Switch = append(p.Switch, langLink{Lang: l, Href: "/lang/" + l + "?next=/" + l + path, Path: "/" + l + path, Missing: len(notes) == 0})
	}
	if tag != "" && len(p.Notes) == 0 {
		return p, errUnknown
	}
	telegram, err := c.telegram(ctx, lang)
	if err != nil {
		return p, err
	}
	p.Board = newBoard(lang, p.Notes, telegram, true)
	p.Blog = len(p.Notes) > 0
	p.NoIndex = tag != "" || !p.Blog
	if !p.NoIndex {
		p.address(lang, p.Switch)
	}
	var titles []string
	for _, n := range p.Notes {
		titles = append(titles, n.Text["title"])
	}
	p.Description = snippet(strings.Join(titles, " · "))
	steps := []crumb{{p.Labels.Blog, pagePath(lang, "note", "")}}
	if tag != "" {
		steps = append(steps, crumb{"#" + tag, "/" + lang + path})
	}
	p.Schema = graph(breadcrumbs(lang, steps...))
	return p, nil
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link"`
	GUID        rssGUID `xml:"guid"`
	PubDate     string  `xml:"pubDate"`
	Description string  `xml:"description"` // the full text as HTML
}

// rssGUID is not the address, so a new address does not show an old Note as unread.
type rssGUID struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssFeed struct {
	XMLName     xml.Name  `xml:"rss"`
	Version     string    `xml:"version,attr"`
	Title       string    `xml:"channel>title"`
	Link        string    `xml:"channel>link"`
	Description string    `xml:"channel>description"`
	Language    string    `xml:"channel>language"`
	Items       []rssItem `xml:"channel>item"`
}

// feed is the RSS of lang with the full text of every published Note.
func feed(ctx context.Context, c content, lang string) ([]byte, error) {
	title := siteLabels[lang].Blog + " — " + siteLabels[lang].Owner
	f := rssFeed{Version: "2.0", Title: title, Description: title, Link: siteOrigin + "/" + lang + "/blog/", Language: lang}
	notes, err := c.publishedNotes(ctx, lang, "")
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		body, err := renderMarkdown(n.Text["body"], lang, siteOrigin)
		if err != nil {
			return nil, err
		}
		f.Items = append(f.Items, rssItem{Title: n.Text["title"], Link: siteOrigin + pagePath(lang, "note", n.Slug),
			GUID: rssGUID{Value: n.Entry() + "-" + lang}, PubDate: n.Day.Format(time.RFC1123Z), Description: string(body)})
	}
	out, err := xml.Marshal(f)
	return append([]byte(xml.Header), out...), err
}

// blogRoutes serves the blog, its tag pages and the RSS in lang. The page of one Note is served with Cases and Projects.
func blogRoutes(mux *http.ServeMux, c content, lang string) {
	list := func(w http.ResponseWriter, r *http.Request) {
		p, err := blog(r.Context(), c, lang, r.PathValue("tag"))
		switch {
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case err != nil:
			log.Printf("blog %s: %v", lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			renderSite(w, "blog", p)
		}
	}
	mux.HandleFunc("GET /"+lang+"/blog/{$}", list)
	mux.HandleFunc("GET /"+lang+"/blog/tag/{tag}", list)
	mux.HandleFunc("GET /"+lang+"/blog/rss.xml", func(w http.ResponseWriter, r *http.Request) {
		body, err := feed(r.Context(), c, lang)
		if err != nil {
			log.Printf("rss %s: %v", lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Write(body)
	})
}

var _ = template.Must(adminPages.Parse(`
{{define "notes"}}{{template "head" "Заметки"}}
<p><a href="/admin/">Админка</a></p>
<h1>Заметки</h1>
<p>На сайте Заметки идут по дате, новые сверху. Каждый Перевод публикуется отдельно в редакторе. Адрес, дата и теги одни на все Переводы и меняют сайт сразу; старый адрес опубликованной Заметки ведёт на новый (301).</p>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<form method="post" action="/admin/notes"><input type="hidden" name="csrf" value="{{.CSRF}}">
<p><label>Адрес латиницей <input name="slug" required pattern="[a-z0-9]+(-[a-z0-9]+)*" placeholder="audit-first"></label>
<label>Дата <input type="date" name="day" value="{{.Today}}" required></label>
<label>3–4 тега латиницей через запятую <input name="tags" required placeholder="agents, tonyos, support"></label> <button>Добавить</button></p></form>
{{with .Notes}}<ol>{{range .}}<li id="note-{{.ID}}">
<p><a href="/admin/{{.Entry}}/ru">{{or .Text.title "Без текста"}}</a> — /blog/{{.Slug}}</p>
{{template "statuses" $.Statuses.Of .Entry}}
<form method="post" action="/admin/notes/{{.ID}}/settings"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label>Адрес <input name="slug" value="{{.Slug}}" required pattern="[a-z0-9]+(-[a-z0-9]+)*"></label>
<label>Дата <input type="date" name="day" value="{{.Day.Format "2006-01-02"}}" required></label>
<label>Теги <input name="tags" value="{{.TagList}}" required></label> <button>Сохранить</button></form>
<fieldset><legend>Обложка</legend>
<div class="cover k{{.Shade}}"><svg class="ill" viewBox="30 10 260 180" role="img" aria-label="Обложка на сайте">{{.Art}}</svg></div>
<p>{{if .Cover}}Сейчас на сайте.{{else}}Своей обложки нет, на сайте стоит обычный рисунок.{{end}}</p>
{{if .CoverDraft}}<div class="cover k{{.Shade}}"><svg class="ill" viewBox="30 10 260 180" role="img" aria-label="Новая обложка">{{.DraftArt}}</svg></div>
<p>Tony нарисовал новую. На сайте её ещё нет.</p>
<form method="post" action="/admin/notes/{{.ID}}/cover/publish"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button>Поставить на сайт</button></form>{{end}}
{{if $.Tony}}<form method="post" action="/admin/notes/{{.ID}}/cover"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label>Что нарисовать, можно оставить пустым <input name="hint" placeholder="Робот складывает кубики"></label>
<button onclick="this.textContent='Tony рисует, это до двух минут…'">{{if .CoverDraft}}Нарисовать заново{{else}}Нарисовать обложку{{end}}</button></form>
{{else}}<p>Tony не подключён: на сервере не задан DEEPSEEK_API_KEY.</p>{{end}}</fieldset>
<form method="post" action="/admin/notes/{{.ID}}/delete"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label><input type="checkbox" name="confirm" value="1" required> Да, удалить насовсем со всеми языками и версиями</label> <button>Удалить</button></form>
</li>
{{end}}</ol>{{else}}<p>Заметок ещё нет.</p>{{end}}
</body></html>{{end}}
`))

type notesList struct {
	CSRF, Error, Today string
	Tony               bool // DeepSeek is connected
	Notes              []note
	Statuses           statuses
}

// noteRoutes serves the Notes list in the admin; the texts are edited in the Editor.
func noteRoutes(mux *http.ServeMux, a auth, c content, tony agentConfig) {
	list := func(w http.ResponseWriter, r *http.Request, status int, csrf, problem string) {
		notes, err := c.notes(r.Context())
		var st statuses
		if err == nil {
			st, err = c.statuses(r.Context())
		}
		if err != nil {
			log.Printf("notes: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "notes", notesList{CSRF: csrf, Error: problem, Today: now().Format(time.DateOnly), Tony: tony.deepseekKey != "", Notes: notes, Statuses: st})
	}
	// done answers a change of the list: back to the page, or the list with the problem.
	done := func(w http.ResponseWriter, r *http.Request, csrf, back string, err error) {
		switch {
		case err == nil:
			http.Redirect(w, r, back, http.StatusSeeOther)
		case errors.Is(err, errUnknown):
			http.NotFound(w, r)
		case errors.Is(err, errSlug):
			list(w, r, http.StatusUnprocessableEntity, csrf, "Адрес — строчные латинские буквы, цифры и дефисы, например audit-first.")
		case errors.Is(err, errDay):
			list(w, r, http.StatusUnprocessableEntity, csrf, "Укажите дату в виде ГГГГ-ММ-ДД.")
		case errors.Is(err, errTags):
			list(w, r, http.StatusUnprocessableEntity, csrf, "Нужны 3 или 4 разных тега через запятую: строчные латинские буквы, цифры и дефисы.")
		case errors.Is(err, errSlugTaken):
			list(w, r, http.StatusConflict, csrf, "Этот адрес уже занят другой Заметкой.")
		default:
			log.Printf("notes: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}
	mux.HandleFunc("GET /admin/notes", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		list(w, r, http.StatusOK, csrf, "")
	}))
	mux.HandleFunc("POST /admin/notes", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		entry, err := c.addNote(r.Context(), r.PostFormValue("slug"), r.PostFormValue("day"), r.PostFormValue("tags"))
		done(w, r, csrf, "/admin/"+entry+"/ru", err)
	}))
	mux.HandleFunc("POST /admin/notes/{id}/cover", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || tony.deepseekKey == "" {
			http.NotFound(w, r)
			return
		}
		switch err := c.drawCover(r.Context(), tony, id, strings.TrimSpace(r.PostFormValue("hint"))); {
		case err == nil, errors.Is(err, errUnknown):
			done(w, r, csrf, "/admin/notes#note-"+strconv.FormatInt(id, 10), err)
		case errors.Is(err, errNoText):
			list(w, r, http.StatusUnprocessableEntity, csrf, "Сначала напишите текст Заметки: Tony рисует по нему.")
		default:
			log.Printf("cover of note %d: %v", id, err)
			list(w, r, http.StatusBadGateway, csrf, "Tony не нарисовал обложку, прежняя на месте. Попробуйте ещё раз. Причина: "+err.Error())
		}
	}))
	mux.HandleFunc("POST /admin/notes/{id}/cover/publish", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if err = c.useCover(r.Context(), id); errors.Is(err, errNoDraft) { // pressed twice: it is on the site already
			err = nil
		}
		done(w, r, csrf, "/admin/notes#note-"+strconv.FormatInt(id, 10), err)
	}))
	mux.HandleFunc("POST /admin/notes/{id}/{action}", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch r.PathValue("action") {
		case "settings":
			err := c.setNote(r.Context(), id, r.PostFormValue("slug"), r.PostFormValue("day"), r.PostFormValue("tags"))
			done(w, r, csrf, "/admin/notes#note-"+strconv.FormatInt(id, 10), err)
		case "delete":
			// Deleting is for good, so the server, not only the form, insists on the confirmation.
			if r.PostFormValue("confirm") != "1" {
				list(w, r, http.StatusUnprocessableEntity, csrf, "Не удалено: отметьте «Да, удалить насовсем».")
				return
			}
			done(w, r, csrf, "/admin/notes", c.deleteNote(r.Context(), id))
		default:
			http.NotFound(w, r)
		}
	}))
}
