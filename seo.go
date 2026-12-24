package main

import (
	"context"
	"encoding/xml"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// seo is what a page tells search engines and social networks about itself.
// The phone and the date of birth stay out of it: only the visible text of the page may show them.
type seo struct {
	Description string
	Canonical   string     // the page's full address, empty if it is kept out of search
	Alternates  []langLink // the published Translations, itself included; empty if the page is kept out of search
	Schema      node       // JSON-LD, nil in a preview
}

// node is one schema.org object.
type node map[string]any

func graph(nodes ...node) node {
	return node{"@context": "https://schema.org", "@graph": nodes}
}

// owner is the Person behind the site, as pages in lang refer to them.
func owner(lang string) node {
	return node{"@type": "Person", "@id": siteOrigin + "/#person", "name": siteLabels[lang].Owner, "url": siteOrigin + "/" + lang + "/"}
}

// crumb is one step from the Home page to an inner page.
type crumb struct{ name, path string }

// breadcrumbs lists the way to an inner page, the Home page first.
func breadcrumbs(lang string, steps ...crumb) node {
	var items []node
	for i, s := range append([]crumb{{siteLabels[lang].Owner, "/" + lang + "/"}}, steps...) {
		items = append(items, node{"@type": "ListItem", "position": i + 1, "name": s.name, "item": siteOrigin + s.path})
	}
	return node{"@type": "BreadcrumbList", "itemListElement": items}
}

// schema describes the site and its owner.
func (p homePage) schema() node {
	person := owner(p.Lang)
	if p.Hero != nil {
		person["name"], person["description"] = p.Hero["name"], withoutPhone(p.Hero["subtitle"])
	}
	if c := p.Contacts; c != nil {
		var profiles []string
		for _, name := range []string{"telegram", "linkedin", "github"} {
			if !phoneNumber.MatchString(c[name]) { // t.me/+998… would give the phone away
				profiles = append(profiles, web(c[name]))
			}
		}
		person["sameAs"] = profiles
	}
	return graph(
		node{"@type": "WebSite", "@id": siteOrigin + "/#website", "url": siteOrigin + "/", "name": p.Labels.Owner, "inLanguage": langs},
		node{"@type": "ProfilePage", "url": siteOrigin + "/" + p.Lang + "/", "name": p.Title, "inLanguage": p.Lang, "mainEntity": person})
}

// schema describes the Case, Project or Note and the way to it.
func (p recordPage) schema() node {
	n := node{"url": p.Canonical, "description": p.Description, "inLanguage": p.Lang, "image": p.OG, "author": owner(p.Lang)}
	here := crumb{p.Text["title"], strings.TrimPrefix(p.Canonical, siteOrigin)}
	if p.Kind == "note" {
		n["@type"], n["headline"], n["datePublished"], n["keywords"] = "BlogPosting", p.Text["title"], p.Note.Day.Format(time.DateOnly), p.Tags
		return graph(n, breadcrumbs(p.Lang, crumb{p.Labels.Blog, pagePath(p.Lang, "note", "")}, here))
	}
	n["@type"], n["name"] = "CreativeWork", p.Text["title"]
	return graph(n, breadcrumbs(p.Lang, here))
}

// phoneNumber is a phone in international form, an Uzbek one without the +, or a local one like 90 123-45-67.
var phoneNumber = regexp.MustCompile(`\+\d[\d\s()-]{7,}\d|998\d{9}|(?:\(\d{2,3}\)|\b\d{2,3})[\s-]*\d{3}[\s-]\d{2}[\s-]\d{2}\b`)

// withoutPhone is s in one line without phone numbers, which the owner keeps out of search results.
func withoutPhone(s string) string {
	return strings.Join(strings.Fields(phoneNumber.ReplaceAllString(s, "")), " ")
}

// address fills Canonical and Alternates of the page in lang from its switcher.
func (s *seo) address(lang string, links []langLink) {
	for _, l := range links {
		if l.Missing {
			continue
		}
		s.Alternates = append(s.Alternates, l)
		if l.Lang == lang {
			s.Canonical = siteOrigin + l.Path
		}
	}
}

// snippet is text in one line without phone numbers, cut at a word to the 160 letters search engines show.
func snippet(s string) string {
	const limit = 160
	s = withoutPhone(s)
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	cut := string([]rune(s)[:limit])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	} else {
		cut = string([]rune(s)[:limit-1])
	}
	return cut + "…"
}

// plainText is the words of the Markdown's paragraphs, without headings, code blocks and pictures.
func plainText(src string) string {
	source := []byte(src)
	var out strings.Builder
	ast.Walk(markdown.Parser().Parse(text.NewReader(source)), func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the callback never fails
		switch n := n.(type) {
		case *ast.Heading, *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			if entering {
				out.Write(n.Label(source))
			}
		case *ast.Text:
			if entering {
				out.WriteString(html.UnescapeString(string(util.UnescapePunctuations(n.Segment.Value(source)))))
				if n.SoftLineBreak() || n.HardLineBreak() {
					out.WriteByte(' ')
				}
			}
		}
		if !entering && n.Type() == ast.TypeBlock {
			out.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	return out.String()
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod"`
}

// sitemap lists every published page: the Home, the lists of Notes and the pages of Cases, Projects and Notes.
// shortcut: the Home and the lists of Notes take the newest date of the texts behind them, so an edit they do not show moves it,
// and an unpublished, deleted or reordered text, a Skill's links or the Плашка do not; keep a date per page if robots misjudge them.
func (c content) sitemap(ctx context.Context) ([]byte, error) {
	rows, err := c.pool.Query(ctx, `
		WITH live AS (SELECT * FROM translations WHERE published_version IS NOT NULL)
		SELECT '', '', lang, max(changed_at) FROM live
		WHERE entry NOT LIKE 'exp-%' OR entry IN (SELECT 'exp-' || id FROM experience WHERE in_path)
		GROUP BY lang HAVING bool_or(entry = 'hero')
		UNION ALL
		SELECT 'note', '', lang, max(changed_at) FROM live WHERE entry LIKE 'note-%' GROUP BY lang
		UNION ALL
		SELECT kind, slug, lang, changed_at FROM works JOIN live ON entry = kind || '-' || id
		UNION ALL
		SELECT 'note', slug, lang, changed_at FROM notes JOIN live ON entry = 'note-' || id
		ORDER BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	urls, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (sitemapURL, error) {
		var kind, slug, lang string
		var changed time.Time
		err := row.Scan(&kind, &slug, &lang, &changed)
		path := "/" + lang + "/"
		if kind != "" {
			path = pagePath(lang, kind, slug)
		}
		return sitemapURL{siteOrigin + path, changed.UTC().Format(time.RFC3339)}, err
	})
	if err != nil {
		return nil, err
	}
	out, err := xml.Marshal(struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}{URLs: urls})
	return append([]byte(xml.Header), out...), err
}

// seoRoutes serves the files robots read first.
func seoRoutes(mux *http.ServeMux, c content) {
	mux.HandleFunc("GET /sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		body, err := c.sitemap(r.Context())
		if err != nil {
			log.Printf("sitemap: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Write(body)
	})
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		// Everything is open, AI robots included: a page closed here could not show its noindex.
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "User-agent: *\nAllow: /\n\nSitemap: "+siteOrigin+"/sitemap.xml\n")
	})
}
