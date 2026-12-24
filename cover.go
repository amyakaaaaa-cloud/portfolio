package main

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"html/template"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	errCover   = errors.New("the drawing has no usable shapes or is too long")
	errNoText  = errors.New("the Note has no text to draw")
	errNoDraft = errors.New("there is no drawn cover to put on the site")
)

// defaultCover is a sheet with a pen, for a Note without its own cover.
const defaultCover = `<rect pathLength="1" class="f" x="92" y="26" width="116" height="148" rx="9"/><path pathLength="1" d="M116 62h68M116 90h68M116 118h34"/><path pathLength="1" class="a" d="M164 150l70-70 20 20-70 70-26 6z"/>`

// Art is the cover's shapes; only cleanCover writes them.
func (n note) Art() template.HTML { return template.HTML(cmp.Or(n.Cover, defaultCover)) }

// DraftArt is the shapes that wait for the owner.
func (n note) DraftArt() template.HTML { return template.HTML(n.CoverDraft) }

// Shade picks one of the four backgrounds in coverCSS.
func (n note) Shade() int64 { return n.ID % 4 }

// coverCSS draws a cover on the site and in the admin.
const coverCSS = `.cover{position:relative;display:grid;place-items:center;overflow:hidden;aspect-ratio:1.6;color:#fff;background:radial-gradient(90% 120% at 20% 10%,var(--c1),#0000),radial-gradient(90% 120% at 90% 100%,var(--c2),#0000),var(--c0)}
.k0{--c0:#3b1420;--c1:#b8123a;--c2:#17090d}.k1{--c0:#7d0e2a;--c1:#ff5a6e;--c2:#2b0510}.k2{--c0:#26272b;--c1:#6d7078;--c2:#0b0b0d}.k3{--c0:#4a4643;--c1:#a39c94;--c2:#1c1a19}
.ill{--fill:#fff;display:block;width:62%;max-height:78%;fill:none;stroke:currentColor;stroke-width:4;stroke-linecap:round;stroke-linejoin:round;filter:drop-shadow(0 14px 22px #0007)}.k2 .ill,.k3 .ill{--fill:#f5304f}
.ill .a{fill:var(--fill);transform-box:fill-box;transform-origin:center}.ill .f{fill:#0b0b0b33}
`

const coverPrompt = `Ты рисуешь обложки заметок для личного сайта: простой линейный рисунок одного предмета или сцены, который передаёт мысль заметки.
Ответь одним JSON-объектом с полем %s: строка с SVG-фигурами без тега svg.
Поле рисунка 320×200, рисунок занимает x от 50 до 270 и y от 24 до 176, по центру. Нужно от 4 до 12 фигур.
Разрешены только path, rect, circle, ellipse, line, polyline, polygon с координатами. Без transform, style, цветов, текста и букв.
Линии рисует сайт. class="f" — полупрозрачная заливка для больших частей, class="a" — яркий акцент, ровно на одной главной фигуре; поверх неё ничего не рисуй.
Предмет должен узнаваться с первого взгляда, линии сходятся точно, части не висят отдельно.
Примеры.
Разбор документа: <rect class="f" x="82" y="24" width="116" height="148" rx="9"/><path d="M104 58h72M104 84h72M104 110h36M104 136h28"/><circle class="a" cx="204" cy="116" r="35"/><path d="M229 141l36 36"/>
Рост показателей: <path d="M42 172h236"/><rect class="f" x="62" y="122" width="34" height="50"/><rect class="f" x="112" y="98" width="34" height="74"/><rect class="f" x="162" y="72" width="34" height="100"/><rect class="a" x="212" y="36" width="34" height="136"/><path d="M66 88l48-30 44-6 40-34M180 18h20v20"/>
Команда: <circle class="f" cx="84" cy="84" r="20"/><path d="M46 168a38 38 0 0 1 64-28"/><circle class="f" cx="236" cy="84" r="20"/><path d="M274 168a38 38 0 0 0-64-28"/><circle class="a" cx="160" cy="62" r="27"/><path d="M108 170a52 52 0 0 1 104 0z"/>`

var (
	coverShapes = map[string][]string{
		"path": {"d"}, "polyline": {"points"}, "polygon": {"points"}, "circle": {"cx", "cy", "r"}, "ellipse": {"cx", "cy", "rx", "ry"},
		"rect": {"x", "y", "width", "height", "rx", "ry"}, "line": {"x1", "y1", "x2", "y2"},
	}
	coverNumbers = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZzEe0-9+\-., \n]+$`)
)

// cleanCover rebuilds a drawing from known shapes and coordinates alone: it comes from a model and goes into the page as it is.
func cleanCover(src string) (string, error) {
	d := xml.NewDecoder(strings.NewReader(src))
	d.Strict = false
	var out strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", errCover
		}
		el, ok := tok.(xml.StartElement)
		if !ok || coverShapes[el.Name.Local] == nil {
			continue
		}
		out.WriteString("<" + el.Name.Local + ` pathLength="1"`)
		for _, a := range el.Attr {
			if a.Name.Space != "" {
				continue
			}
			if name := a.Name.Local; name == "class" && (a.Value == "a" || a.Value == "f") ||
				slices.Contains(coverShapes[el.Name.Local], name) && coverNumbers.MatchString(a.Value) {
				out.WriteString(" " + name + `="` + a.Value + `"`)
			}
		}
		out.WriteString("/>")
	}
	if out.Len() == 0 || out.Len() > 8000 {
		return "", errCover
	}
	return out.String(), nil
}

// drawCover asks Tony for a cover from the Note's newest text, RU first; hint may be empty. The site shows it only after useCover.
func (c content) drawCover(ctx context.Context, tony agentConfig, id int64, hint string) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if _, err := c.note(ctx, id); err != nil {
		return err
	}
	text := fields{}
	err := c.pool.QueryRow(ctx, `SELECT fields FROM versions WHERE entry = $1 ORDER BY lang = 'ru' DESC, id DESC LIMIT 1`, note{ID: id}.Entry()).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoText
	}
	if err != nil {
		return err
	}
	answer, err := tony.ask(ctx, coverPrompt, []string{"svg"}, map[string]any{"заголовок": text["title"], "текст": text["body"], "пожелание владельца": hint})
	if err != nil {
		return err
	}
	cover, err := cleanCover(answer["svg"])
	if err != nil {
		return err
	}
	_, err = c.pool.Exec(ctx, `UPDATE notes SET cover_draft = $2 WHERE id = $1`, id, cover)
	return err
}

// useCover puts the drawn cover on the site.
func (c content) useCover(ctx context.Context, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notes SET cover = cover_draft, cover_draft = '' WHERE id = $1 AND cover_draft <> ''`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNoDraft
		}
		return touch(ctx, tx, note{ID: id}.Entry())
	})
}
