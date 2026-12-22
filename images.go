package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

const (
	maxPixels    = 50_000_000
	maxDecoded   = 190_000_000 // bytes one picture may take in memory; the site's container has 256 MB
	maxUpload    = 40 << 20    // bytes of the file
	pictureWidth = 1600        // the widest picture on the site
)

// images owns the uploaded pictures: files in dir, already shrunk, named by their content and mark.
type images struct {
	dir string
	one *sync.Mutex // one picture in memory at a time
}

// pictureName is the only kind of file served. The mark lives in the name, so no Translation can lose it.
var pictureName = regexp.MustCompile(`^[0-9a-f]{16}(-demo|-concept)?\.(jpg|png)$`)

var errNotPicture = errors.New("not a JPEG or PNG picture")

// tooManyPixels refuses a picture by its size, tooHeavy by the memory it needs. Both hold its megapixels.
type (
	tooManyPixels float64
	tooHeavy      float64
)

func (e tooManyPixels) Error() string { return fmt.Sprintf("%.1f megapixels is too many", float64(e)) }
func (e tooHeavy) Error() string {
	return fmt.Sprintf("this kind of file at %.1f megapixels needs too much memory", float64(e))
}

// add shrinks the picture and stores it. The mark is "", "demo" or "concept".
func (s images) add(file io.ReadSeeker, mark string) error {
	switch mark {
	case "":
	case "demo", "concept":
		mark = "-" + mark
	default:
		return errUnknown
	}
	s.one.Lock()
	defer s.one.Unlock()
	defer debug.FreeOSMemory() // tens of megabytes should not wait for the next collection
	data, ext, err := shrink(file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "upload.tmp") // a half-written file never gets a public name
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	hash := sha256.Sum256(data)
	return os.Rename(tmp, filepath.Join(s.dir, fmt.Sprintf("%x%s.%s", hash[:8], mark, ext)))
}

// pictureCaption is the caption of an uploaded picture in lang, empty for an unmarked or outside one.
func pictureCaption(address, lang string) string {
	name, ok := strings.CutPrefix(strings.TrimPrefix(address, siteOrigin), "/img/")
	if !ok {
		return ""
	}
	switch m := pictureName.FindStringSubmatch(name); {
	case m == nil:
		return ""
	case m[1] == "-demo":
		return siteLabels[lang].Demo
	case m[1] == "-concept":
		return siteLabels[lang].Concept
	}
	return ""
}

// has says a picture with this address is uploaded.
func (s images) has(address string) bool {
	_, err := os.Stat(filepath.Join(s.dir, strings.TrimPrefix(address, "/img/")))
	return err == nil
}

// list returns the names of the pictures, newest first.
func (s images) list() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var files []os.FileInfo
	for _, e := range entries {
		if info, err := e.Info(); err == nil && pictureName.MatchString(e.Name()) {
			files = append(files, info)
		}
	}
	slices.SortStableFunc(files, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	return names, nil
}

// shrink checks the size of a JPEG or PNG before decoding it and returns it at most pictureWidth wide, turned
// upright and without metadata such as the place of a phone photo.
func shrink(file io.ReadSeeker) (data []byte, ext string, err error) {
	cfg, format, err := image.DecodeConfig(file)
	if err != nil {
		return nil, "", errNotPicture
	}
	w, h := cfg.Width, cfg.Height
	mp := float64(w) * float64(h) / 1e6
	if mp > maxPixels/1e6 {
		return nil, "", tooManyPixels(mp)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	head := jpegHead{orientation: 1}
	perPixel, peak := 4.0, 0.0 // bytes of the decoded picture, and of the decoder at its fullest
	switch {
	case format == "jpeg":
		head = readJPEGHead(file)
		perPixel, peak = head.samples, head.samples
		if head.progressive { // a 4-byte coefficient for every sample
			peak *= 5
		}
		if cfg.ColorModel == color.RGBAModel || cfg.ColorModel == color.CMYKModel { // converted into a second copy
			perPixel = 4
			peak += 4
		}
	case cfg.ColorModel == color.RGBA64Model || cfg.ColorModel == color.NRGBA64Model:
		perPixel = 8
	case cfg.ColorModel == color.Gray16Model:
		perPixel = 2
	case cfg.ColorModel == color.GrayModel:
		perPixel = 1
	default:
		if _, ok := cfg.ColorModel.(color.Palette); ok {
			perPixel = 1
		}
	}
	shown := w // the width once turned upright
	if head.orientation >= 5 {
		shown = h
	}
	// Averaging whole blocks first keeps CatmullRom fast and small. A 1-pixel-high line has no blocks.
	k := max(1, min(shown/pictureWidth, w, h))
	tw, th := w, h
	if shown > pictureWidth {
		tw, th = max(1, w*pictureWidth/shown), max(1, h*pictureWidth/shown)
	}
	need := mp*1e6*perPixel + 4*float64(tw*th)
	if k > 1 {
		need += 4 * mp * 1e6 / float64(k*k)
	}
	need = max(need, mp*1e6*peak)
	// shortcut: an interlaced PNG takes up to half as much again; count it if the owner ever uploads a huge one.
	if need > maxDecoded {
		return nil, "", tooHeavy(mp)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	src, _, err := image.Decode(file)
	if err != nil {
		return nil, "", errNotPicture
	}
	debug.FreeOSMemory() // drop the decoder's own buffers before the next big ones
	if k > 1 {
		src = average(src.(image.RGBA64Image), k) // every type of image/jpeg and image/png is one
	}
	src = turnAndScale(src, tw, th, head.orientation)

	var asJPEG, asPNG bytes.Buffer
	opaque := src.(interface{ Opaque() bool }).Opaque()
	if opaque {
		if err := jpeg.Encode(&asJPEG, src, &jpeg.Options{Quality: 85}); err != nil {
			return nil, "", err
		}
	}
	if format == "png" { // a screenshot is often smaller as PNG, a generated picture as JPEG
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&asPNG, src); err != nil {
			return nil, "", err
		}
		if !opaque || asPNG.Len() <= asJPEG.Len() {
			return asPNG.Bytes(), "png", nil
		}
	}
	return asJPEG.Bytes(), "jpg", nil
}

// average makes one pixel of every k×k block.
func average(src image.RGBA64Image, k int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()/k, b.Dy()/k))
	n := uint32(k * k)
	for y := range b.Dy() / k {
		for x := range b.Dx() / k {
			var r, g, bl, a uint32 // k*k is at most maxPixels/pictureWidth, so the sums fit
			for j := range k {
				for i := range k {
					c := src.RGBA64At(b.Min.X+x*k+i, b.Min.Y+y*k+j)
					r, g, bl, a = r+uint32(c.R), g+uint32(c.G), bl+uint32(c.B), a+uint32(c.A)
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), uint8(a / n >> 8)})
		}
	}
	return dst
}

// turnAndScale resizes the picture to w×h and then turns it as the EXIF orientation says.
func turnAndScale(src image.Image, w, h, orientation int) image.Image {
	b := src.Bounds()
	if b.Dx() == w && b.Dy() == h && orientation == 1 {
		return src
	}
	x := [3]float64{float64(w) / float64(b.Dx()), 0, 0}
	y := [3]float64{0, float64(h) / float64(b.Dy()), 0}
	if slices.Contains([]int{2, 3, 7, 8}, orientation) {
		x[0], x[2] = -x[0], float64(w)
	}
	if slices.Contains([]int{3, 4, 6, 7}, orientation) {
		y[1], y[2] = -y[1], float64(h)
	}
	if orientation >= 5 {
		x, y, w, h = y, x, h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// Transform, not Scale: Scale keeps 32 bytes for every target column of every source row.
	draw.CatmullRom.Transform(dst, f64.Aff3{x[0], x[1], x[2], y[0], y[1], y[2]}, src, b, draw.Src, nil)
	return dst
}

// jpegHead is what a JPEG says before its pixels and image.DecodeConfig leaves out.
type jpegHead struct {
	orientation int     // EXIF, 1 to 8
	samples     float64 // bytes for every pixel once decoded
	progressive bool
}

// readJPEGHead walks the segments up to the frame header. What it cannot read it takes at its heaviest.
func readJPEGHead(file io.Reader) jpegHead {
	head := jpegHead{orientation: 1, samples: 4, progressive: true}
	r := bufio.NewReader(file)
	r.Discard(2)
	for {
		if c, err := r.ReadByte(); err != nil || c != 0xff {
			return head
		}
		marker := byte(0xff)
		for marker == 0xff { // any number of fill bytes
			var err error
			if marker, err = r.ReadByte(); err != nil {
				return head
			}
		}
		var size [2]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return head
		}
		seg := make([]byte, max(2, int(binary.BigEndian.Uint16(size[:])))-2)
		if _, err := io.ReadFull(r, seg); err != nil {
			return head
		}
		switch marker {
		case 0xe1:
			if tiff, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00")); ok {
				head.orientation = exifOrientation(tiff)
			}
		case 0xc0, 0xc1, 0xc2:
			if len(seg) < 6 || len(seg) < 6+3*int(seg[5]) {
				return head
			}
			total, most := 0, 1
			for i := range int(seg[5]) {
				hv := seg[7+3*i]
				n := int(hv>>4) * int(hv&15)
				total, most = total+n, max(most, n)
			}
			head.samples, head.progressive = float64(total)/float64(most), marker == 0xc2
			return head
		case 0xda:
			return head
		}
	}
}

// exifOrientation reads tag 0x0112 of the first directory, 1 if there is none.
func exifOrientation(tiff []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(tiff, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(tiff) < 8 {
		return 1
	}
	at := uint64(order.Uint32(tiff[4:]))
	if at+2 > uint64(len(tiff)) {
		return 1
	}
	count := uint64(order.Uint16(tiff[at:]))
	for i := range count {
		e := at + 2 + 12*i
		if e+12 > uint64(len(tiff)) {
			break
		}
		if v := order.Uint16(tiff[e+8:]); order.Uint16(tiff[e:]) == 0x0112 && v >= 1 && v <= 8 {
			return int(v)
		}
	}
	return 1
}

var _ = template.Must(adminPages.Parse(`
{{define "images"}}{{template "head" "Картинки"}}
<p><a href="/admin/">Админка</a></p>
<h1>Картинки</h1>
<p>JPEG или PNG до 50 Мп и 40 МБ; цветной PNG — примерно до 40 Мп, прогрессивный JPEG — до 12–24 Мп: им нужно больше памяти. Сайт сам уменьшит картинку до 1600 точек в ширину. Скопируйте код картинки в текст Заметки или в поле «Картинки» Кейса и Проекта и впишите в квадратные скобки, что на ней, на языке этого текста: без описания Перевод не опубликуется.</p>
{{with .Error}}<p role="alert">{{.}}</p>{{end}}
<form method="post" action="/admin/images" enctype="multipart/form-data"><input type="hidden" name="csrf" value="{{.CSRF}}">
<p><label>Файл <input type="file" name="file" accept="image/jpeg,image/png" required></label></p>
<p><label>Подпись под картинкой <select name="mark"><option value="">нет</option><option value="demo">демо-данные</option><option value="concept">концепт</option></select></label></p>
<p><button>Загрузить</button></p></form>
{{with .Names}}<ul>{{range .}}<li><p><img src="/img/{{.}}" alt="" loading="lazy" style="max-width:320px;height:auto"></p>
<p><label>Код картинки <input readonly size="50" value="![](/img/{{.}})"></label></p></li>
{{end}}</ul>{{else}}<p>Картинок ещё нет.</p>{{end}}
</body></html>{{end}}
`))

// imageRoutes serves the Images page of the admin.
func imageRoutes(mux *http.ServeMux, a auth, s images) {
	list := func(w http.ResponseWriter, status int, csrf, problem string) {
		names, err := s.list()
		if err != nil {
			log.Printf("images: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		render(w, status, "images", struct {
			CSRF, Error string
			Names       []string
		}{csrf, problem, names})
	}
	mux.HandleFunc("GET /admin/images", a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		list(w, http.StatusOK, csrf, "")
	}))
	add := a.owner(func(w http.ResponseWriter, r *http.Request, csrf string) {
		file, _, err := r.FormFile("file")
		if err != nil {
			list(w, http.StatusUnprocessableEntity, csrf, "Выберите файл.")
			return
		}
		defer file.Close()
		err = s.add(file, r.PostFormValue("mark"))
		var pixels tooManyPixels
		var heavy tooHeavy
		switch {
		case err == nil:
			http.Redirect(w, r, "/admin/images", http.StatusSeeOther)
		case errors.As(err, &pixels):
			list(w, http.StatusUnprocessableEntity, csrf, fmt.Sprintf("Не загружено: в картинке %.1f Мп, а сайт принимает до 50 Мп. Уменьшите её и загрузите снова.", float64(pixels)))
		case errors.As(err, &heavy):
			list(w, http.StatusUnprocessableEntity, csrf, fmt.Sprintf("Не загружено: для такого файла %.1f Мп — слишком много памяти. Сохраните картинку как обычный, не прогрессивный JPEG или уменьшите до 12 Мп.", float64(heavy)))
		case errors.Is(err, errNotPicture):
			list(w, http.StatusUnprocessableEntity, csrf, "Не загружено: это не JPEG и не PNG, или файл повреждён.")
		case errors.Is(err, errUnknown):
			http.Error(w, "bad mark", http.StatusBadRequest)
		default:
			log.Printf("add image: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("POST /admin/images", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
		add(w, r)
	})
}

// serve answers GET /img/{name}. A name follows the content, so browsers may keep the picture for good.
func (s images) serve(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !pictureName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(s.dir, name)) // drops Cache-Control from a 404
}
