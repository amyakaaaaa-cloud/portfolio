package main

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// siteName ends the page titles and signs the automatic OG pictures.
const siteName = "Amir Yusupov"

// The fonts are static cuts of the variable ones, see README: x/image cannot pick a weight.
var (
	//go:embed fonts/sofia.ttf
	sofiaTTF []byte
	//go:embed fonts/golos.ttf
	golosTTF []byte

	titleFont = mustFont(sofiaTTF)
	nameFont  = mustFont(golosTTF)
)

func mustFont(ttf []byte) *sfnt.Font {
	f, err := opentype.Parse(ttf)
	if err != nil {
		panic(err)
	}
	return f
}

const ogWidth, ogHeight, ogMargin = 1200, 630, 70

// lineStep is the height of a line in sizes: in Sofia the marks of Ğ and Ş take 1.05 of the size together.
const lineStep = 1.1

// fitted is text broken into lines at the biggest size that keeps all of it inside a box.
type fitted struct {
	face  font.Face
	size  float64
	lines []string
}

// fit shrinks the text from size until every line fits w and all of them fit h.
func fit(f *sfnt.Font, text string, size float64, w, h int) (fitted, error) {
	for ; ; size *= 0.95 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return fitted{}, err
		}
		t := fitted{face: face, size: size}
		wide := false
		for _, word := range strings.Fields(text) {
			if n := len(t.lines); n > 0 {
				if longer := t.lines[n-1] + " " + word; font.MeasureString(face, longer).Ceil() <= w {
					t.lines[n-1] = longer
					continue
				}
			}
			t.lines = append(t.lines, word)
			wide = wide || font.MeasureString(face, word).Ceil() > w
		}
		// Under 4 points nothing is readable anyway, so an absurdly long text stops there.
		if !wide && float64(len(t.lines))*size*lineStep <= float64(h) || size < 4 {
			return t, nil
		}
	}
}

// draw writes the lines down from y.
func (t fitted) draw(dst draw.Image, c color.Color, y int) {
	for i, line := range t.lines {
		d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: t.face,
			Dot: fixed.P(ogMargin, y+int(t.size*(float64(i)*lineStep+0.86)))}
		d.DrawString(line)
	}
}

// drawOG draws the automatic OG picture: the title and, under it, the name.
func drawOG(title, name string) ([]byte, error) {
	const nameSize = 44
	w, nameTop := ogWidth-2*ogMargin, ogHeight-ogMargin-nameSize
	big, err := fit(titleFont, strings.ToUpper(title), 210, w, nameTop-ogMargin-20)
	if err != nil {
		return nil, err
	}
	small, err := fit(nameFont, name, nameSize, w, nameSize)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, ogWidth, ogHeight))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0x0b, 0x0b, 0x0b, 0xff}), image.Point{}, draw.Src)
	big.draw(img, color.White, ogMargin)
	small.draw(img, color.RGBA{0xff, 0x3b, 0x24, 0xff}, nameTop)
	var out bytes.Buffer
	err = png.Encode(&out, img)
	return out.Bytes(), err
}

// ownOG is what the owner may put in the field "og": the code of an uploaded picture or its address.
var ownOG = regexp.MustCompile(`^(?:!\[[^\]]*\]\()?(?:` + regexp.QuoteMeta(siteOrigin) + `)?/img/([^/()]+?)\)?$`)

// ownPicture returns the address of the owner's own OG picture; ok is false if the field holds something else.
func ownPicture(f fields) (address string, ok bool) {
	if f["og"] == "" {
		return "", true
	}
	m := ownOG.FindStringSubmatch(f["og"])
	if m == nil || !pictureName.MatchString(m[1]) {
		return "", false
	}
	return "/img/" + m[1], true
}

// ogTitleAndName returns the title and the name on the automatic picture of the published text f.
func ogTitleAndName(f fields) (title, name string) { return f["title"], cmp.Or(f["name"], siteName) }

// ogAddress is the full address of the OG picture of an entry with the published text f.
func ogAddress(entry, lang string, f fields) string {
	if own, _ := ownPicture(f); own != "" {
		return siteOrigin + own
	}
	title, name := ogTitleAndName(f)
	// Social networks keep a picture by its address, so a new text needs a new one.
	return fmt.Sprintf("%s/og/%s/%s.png?v=%08x", siteOrigin, lang, entry, crc32.ChecksumIEEE([]byte(title+"\n"+name)))
}

// blogForOG is what the OG picture of the list of Notes says.
func blogForOG(lang string) fields { return fields{"title": siteLabels[lang].Blog} }

// publishedForOG returns the published text of a page that has an OG picture, nil if there is no such page.
func publishedForOG(ctx context.Context, c content, entry, lang string) (fields, error) {
	if !slices.Contains(langs, lang) {
		return nil, nil
	}
	if entry == "blog" {
		return blogForOG(lang), nil
	}
	if _, _, ok := pageOf(entry); !ok && entry != "hero" {
		return nil, nil
	}
	return c.published(ctx, entry, lang)
}

// ogHandler answers GET /og/{lang}/{name} with the automatic picture, drawn anew each time.
func ogHandler(c content) http.HandlerFunc {
	var one sync.Mutex // one picture in memory at a time
	return func(w http.ResponseWriter, r *http.Request) {
		entry, isPNG := strings.CutSuffix(r.PathValue("name"), ".png")
		if !isPNG {
			http.NotFound(w, r)
			return
		}
		f, err := publishedForOG(r.Context(), c, entry, r.PathValue("lang"))
		if err == nil && f == nil {
			http.NotFound(w, r)
			return
		}
		var picture []byte
		if err == nil {
			picture, err = func() ([]byte, error) {
				one.Lock()
				defer one.Unlock()
				return drawOG(ogTitleAndName(f))
			}()
		}
		if err != nil {
			log.Printf("og %s: %v", r.URL.Path, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Write(picture)
	}
}
