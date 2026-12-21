// PROTOTYPE: throwaway check for issue 13, not production code.
package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/signintech/gopdf"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/*.ttf
var fonts embed.FS

var texts = map[string][3]string{
	"ru": {"Амир Юсупов", "Автоматизирую всё, что повторяется дважды", "Ёлка, съёмка, объём, щётка, эхо, цифры № 1–2, «кавычки» — тире…"},
	"en": {"Amir Yusupov", "I automate everything that happens twice", "Quotes “like this”, a dash — and an ellipsis… 100% & more"},
	"uz": {"Özbekiston Öğşç", "Töğri boşqaruv, maʼlumot, çiroyli iş", "ÖöĞğŞşÇçʼ: Öğil, şahar, çoy, bağ, sanʼat, eʼlon, tuğma, küç — «iqtibos»"},
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ttf(n string) []byte { return must(fonts.ReadFile("fonts/" + n + ".ttf")) }

func pdf(w http.ResponseWriter, _ *http.Request) {
	p := gopdf.GoPdf{}
	p.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	for _, f := range []string{"sofia", "golos"} {
		if err := p.AddTTFFontDataWithOption(f, ttf(f), gopdf.TtfOption{UseKerning: true}); err != nil {
			panic(err)
		}
	}
	p.AddPage()
	y := 40.0
	line := func(f string, size float64, s string) {
		if err := p.SetFont(f, "", size); err != nil {
			panic(err)
		}
		p.SetXY(40, y)
		if err := p.Cell(nil, s); err != nil {
			panic(err)
		}
		y += size * 1.4
	}
	for _, l := range []string{"ru", "en", "uz"} {
		t := texts[l]
		line("sofia", 54, strings.ToUpper(t[0]))
		line("golos", 18, t[1])
		line("golos", 12, t[2])
		y += 40
	}
	w.Header().Set("Content-Type", "application/pdf")
	if _, err := p.WriteTo(w); err != nil {
		panic(err)
	}
}

func og(w http.ResponseWriter, r *http.Request) {
	t := texts[r.URL.Query().Get("lang")]
	img := image.NewRGBA(image.Rect(0, 0, 1200, 630))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{11, 11, 11, 255}), image.Point{}, draw.Src)
	text := func(f string, size float64, y int, c color.Color, s string) {
		face := must(opentype.NewFace(must(opentype.Parse(ttf(f))), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone}))
		d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(70, y)}
		d.DrawString(s)
	}
	text("sofia", 210, 270, color.White, strings.ToUpper(t[0]))
	text("golos", 46, 390, color.RGBA{245, 48, 79, 255}, t[1])
	text("golos", 28, 480, color.RGBA{163, 163, 163, 255}, t[2])
	w.Header().Set("Content-Type", "image/png")
	png.Encode(w, img)
}

// Every rune we print must have a real glyph, not .notdef.
func checkGlyphs() {
	for _, f := range []string{"sofia", "golos"} {
		ft := must(sfnt.Parse(ttf(f)))
		missing := ""
		for _, t := range texts {
			s := strings.Join(t[:], "")
			for _, c := range s + strings.ToUpper(s) {
				if must(ft.GlyphIndex(nil, c)) == 0 {
					missing += string(c)
				}
			}
		}
		log.Printf("GLYPHS %s missing=%q", f, missing)
	}
}

var page = template.Must(template.New("").Parse(`<!doctype html><title>{{.N}}</title>{{range .T}}<h1>{{index . 0}}</h1><p>{{index . 1}}</p>{{end}}`))

// CatmullRom allocates dstWidth*srcHeight*32 bytes (205 MB for 24 MP), so average k*k blocks first.
func box(src image.Image, k int) image.Image {
	s, ok := src.(*image.YCbCr)
	if !ok || k < 2 {
		return src
	}
	b := s.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()/k, b.Dy()/k))
	n := k * k
	for y := 0; y < b.Dy()/k; y++ {
		for x := 0; x < b.Dx()/k; x++ {
			var r, g, bl int
			for j := 0; j < k; j++ {
				for i := 0; i < k; i++ {
					c := s.YCbCrAt(b.Min.X+x*k+i, b.Min.Y+y*k+j)
					cr, cg, cb := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
					r, g, bl = r+int(cr), g+int(cg), bl+int(cb)
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return dst
}

func main() {
	checkGlyphs()
	ctx := context.Background()
	db := must(pgxpool.New(ctx, os.Getenv("DATABASE_URL")))
	must(db.Exec(ctx, `CREATE TABLE IF NOT EXISTS hits(id bigserial PRIMARY KEY, body text NOT NULL)`))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var n int64
		if err := db.QueryRow(ctx, `INSERT INTO hits(body) VALUES($1) RETURNING id`, texts["uz"][2]).Scan(&n); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		page.Execute(w, map[string]any{"N": n, "T": texts})
	})
	http.HandleFunc("/pdf", pdf)
	http.HandleFunc("/og", og)
	// Worst case in the admin: resize a phone photo. ?plain=1 skips the pre-shrink.
	var one sync.Mutex
	http.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		one.Lock()
		defer one.Unlock()
		src, err := jpeg.Decode(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if r.URL.Query().Get("plain") == "" {
			src = box(src, src.Bounds().Dx()/1600)
		}
		b := src.Bounds()
		dst := image.NewRGBA(image.Rect(0, 0, 1600, 1600*b.Dy()/b.Dx()))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		jpeg.Encode(w, dst, nil)
	})
	http.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%x", must(pbkdf2.Key(sha256.New, "prototype-only", []byte("salt"), 600000, 32)))
	})
	log.Fatal(http.ListenAndServe(":8080", nil))
}
