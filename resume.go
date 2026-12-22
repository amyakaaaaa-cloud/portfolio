package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/signintech/gopdf"
)

const resumeMargin = 50.0

// sheet writes text down A4 pages; the first error stops it and stays in err.
type sheet struct {
	gopdf.GoPdf
	y   float64
	err error
}

// room starts a new page unless h points are left on this one.
func (s *sheet) room(h float64) {
	if s.y+h > gopdf.PageSizeA4.H-resumeMargin {
		s.AddPage()
		s.y = resumeMargin
	}
}

// write puts the text at y in as many lines as it needs, each a link if one is given, and moves y under it.
func (s *sheet) write(font string, size float64, color [3]uint8, text, link string) {
	text = strings.Join(strings.Fields(text), " ")
	if s.err != nil || text == "" {
		return
	}
	if s.err = s.SetFont(font, "", size); s.err != nil {
		return
	}
	s.SetTextColor(color[0], color[1], color[2])
	lines, err := s.SplitTextWithWordWrap(text, gopdf.PageSizeA4.W-2*resumeMargin)
	if err != nil {
		s.err = err
		return
	}
	for _, line := range lines {
		h := size * 1.4
		s.room(h)
		s.SetXY(resumeMargin, s.y)
		if s.err = s.Cell(nil, line); s.err != nil {
			return
		}
		if link != "" {
			s.AddExternalLink(link, resumeMargin, s.y, s.GetX()-resumeMargin, h)
		}
		s.y += h
	}
}

// drawResume draws the Résumé PDF from what the Home page shows, with jobs, the whole Experience, in place of the Path.
func drawResume(p homePage, jobs []fields) ([]byte, error) {
	ink, muted, accent := [3]uint8{0x0b, 0x0b, 0x0b}, [3]uint8{0x56, 0x56, 0x54}, [3]uint8{0xb8, 0x12, 0x3a}
	s := &sheet{y: resumeMargin}
	s.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	s.SetInfo(gopdf.PdfInfo{Title: p.Hero["name"], Author: p.Hero["name"]})
	for name, ttf := range map[string][]byte{"sofia": sofiaTTF, "golos": golosTTF} {
		if err := s.AddTTFFontData(name, ttf); err != nil {
			return nil, err
		}
	}
	s.AddPage()

	s.write("sofia", 44, ink, p.Hero["name"], "")
	s.write("golos", 12, ink, p.Hero["subtitle"], "")
	s.y += 8
	if c := p.Contacts; c != nil {
		s.write("golos", 10, muted, c["phone"], "tel:"+dial(c["phone"]))
		s.write("golos", 10, muted, c["email"], "mailto:"+c["email"])
		for _, name := range []string{"telegram", "linkedin", "github"} {
			_, address, _ := strings.Cut(web(c[name]), "://")
			s.write("golos", 10, muted, address, web(c[name]))
		}
	}
	section := func(title string) {
		s.room(110) // a heading never stays alone at the bottom
		s.y += 18
		s.write("sofia", 24, accent, title, "")
	}
	if len(jobs) > 0 {
		section(p.Labels.Experience)
	}
	for _, job := range jobs {
		s.room(65) // nor does the title of a job
		s.y += 6
		s.write("golos", 10, muted, job["when"], "")
		s.write("golos", 13, ink, job["title"], "")
		s.write("golos", 10.5, ink, job["text"], "")
	}
	if p.Skills != nil {
		section(p.Labels.SkillList)
		var names []string
		for _, skill := range p.Skills {
			names = append(names, skill.Name)
		}
		s.write("golos", 10.5, ink, strings.Join(names, ", "), "")
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.GetBytesPdfReturnErr()
}

// resumePDF builds the Résumé PDF in lang from published Content, nil until the Hero is published.
func resumePDF(ctx context.Context, c content, lang string) ([]byte, error) {
	p, err := home(ctx, c, lang, "")
	if err != nil || p.Hero == nil {
		return nil, err
	}
	jobs, err := c.publishedExperience(ctx, lang)
	if err != nil {
		return nil, err
	}
	return drawResume(p, jobs)
}

// resumeHandler answers GET /{lang}/resume.pdf, built anew each time so it never lags behind the site.
func resumeHandler(c content, lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		file, err := resumePDF(r.Context(), c, lang)
		if err != nil {
			log.Printf("resume %s: %v", lang, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if file == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Amir-Yusupov-%s.pdf"`, lang))
		w.Write(file)
	}
}
