package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// upload sends a picture through the admin form; mark is "", "demo" or "concept".
func upload(t *testing.T, base string, session *http.Cookie, csrf, mark string, file []byte) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("csrf", csrf)
	form.WriteField("mark", mark)
	part, err := form.CreateFormFile("file", "photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(file)
	form.Close()
	req, err := http.NewRequest("POST", base+"/admin/images", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.AddCookie(session)
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(answer)
}

var imageAddress = regexp.MustCompile(`/img/[a-z0-9-]+\.(jpg|png)`)

// uploaded uploads a picture and returns its address on the site, the first on the Images page.
func uploaded(t *testing.T, base string, session *http.Cookie, csrf, mark string, file []byte) string {
	t.Helper()
	if res, body := upload(t, base, session, csrf, mark, file); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("upload = %d, want 303:\n%s", res.StatusCode, body)
	}
	_, list := send(t, "GET", base+"/admin/images", session, nil)
	address := imageAddress.FindString(list)
	if address == "" {
		t.Fatalf("the Images page lacks the picture:\n%s", list)
	}
	return address
}

// served fetches a picture as a visitor.
func served(t *testing.T, target string) image.Image {
	t.Helper()
	res, body := send(t, "GET", target, nil, nil)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/") {
		t.Fatalf("GET %s = %d %q", target, res.StatusCode, res.Header.Get("Content-Type"))
	}
	img, _, err := image.Decode(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// halves is a picture with a red left half and a blue right one.
func halves(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{220, 0, 0, 255}
			if x >= w/2 {
				c = color.NRGBA{0, 0, 220, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func jpegOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func isRed(c color.Color) bool  { r, _, b, _ := c.RGBA(); return r > 0xa000 && b < 0x4000 }
func isBlue(c color.Color) bool { r, _, b, _ := c.RGBA(); return b > 0xa000 && r < 0x4000 }

func TestUploadedPictureIsShrunkAndServed(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	photo := jpegOf(t, halves(4000, 3000))
	// A phone held upright writes the turn into EXIF instead of turning the pixels: 6 is a quarter turn clockwise.
	exif := append([]byte("\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"), photo[2:]...)
	upright := append([]byte("\xff\xd8"), exif...)
	glass := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
	glass.SetNRGBA(1, 1, color.NRGBA{255, 0, 0, 255})

	for _, c := range []struct {
		name          string
		file          []byte
		width, height int
	}{
		{"a photo", photo, 1600, 1200},
		{"an upright phone photo", upright, 1600, 2133},
		{"a transparent PNG", pngOf(t, glass), 1600, 800},
		{"a small picture", pngOf(t, halves(300, 200)), 300, 200},
		{"a long screenshot", pngOf(t, halves(1700, 6000)), 1600, 5647},
	} {
		img := served(t, base+uploaded(t, base, session, csrf, "", c.file))
		b := img.Bounds()
		if b.Dx() != c.width || b.Dy() != c.height {
			t.Errorf("%s is served %dx%d, want %dx%d", c.name, b.Dx(), b.Dy(), c.width, c.height)
			continue
		}
		first, last := img.At(5, 5), img.At(b.Dx()-5, b.Dy()-5)
		if c.name == "a transparent PNG" {
			if _, _, _, a := last.RGBA(); a != 0 {
				t.Errorf("%s lost its transparency", c.name)
			}
		} else if !isRed(first) || !isBlue(last) {
			t.Errorf("%s has wrong colours: %v and %v", c.name, first, last)
		}
	}
	for _, path := range []string{"/img/none.jpg", "/img/0123456789abcdef.jpg", "/img/..%2fmain.go", "/img/"} {
		if code, _ := page(t, base+path); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, code)
		}
	}
}

// pngHead is a PNG that only claims its size: decoding it fails, so a refusal by size came before decoding.
func pngHead(w, h uint32, depth, colorType byte) []byte {
	chunk := append([]byte("IHDR"), binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)...)
	chunk = append(chunk, depth, colorType, 0, 0, 0)
	out := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"), chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func TestPictureIsRefusedBeforeDecoding(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	// A progressive 4:2:0 JPEG header, 6000x5000.
	progressive := []byte("\xff\xd8\xff\xc2\x00\x11\x08\x13\x88\x17\x70\x03\x01\x22\x00\x02\x11\x01\x03\x11\x01\xff\xda\x00\x02")
	// A baseline 4:4:4 JPEG header, 8000x6000, that Adobe marks as RGB: the decoder makes a second copy of it.
	rgb := []byte("\xff\xd8\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00\x00\xff\xc0\x00\x11\x08\x17\x70\x1f\x40\x03\x01\x11\x00\x02\x11\x00\x03\x11\x00\xff\xda\x00\x02")
	for _, c := range []struct {
		name string
		file []byte
		code int
		want string
	}{
		{"a picture over 50 megapixels", pngHead(10000, 5001, 8, 2), http.StatusUnprocessableEntity, "до 50 Мп"},
		{"a 16-bit PNG too heavy for the server", pngHead(6000, 5000, 16, 2), http.StatusUnprocessableEntity, "слишком много памяти"},
		{"a progressive JPEG too heavy for the server", progressive, http.StatusUnprocessableEntity, "слишком много памяти"},
		{"an RGB JPEG too heavy for the server", rgb, http.StatusUnprocessableEntity, "слишком много памяти"},
		{"exactly 50 gray megapixels, let through to decoding,", pngHead(10000, 5000, 8, 0), http.StatusUnprocessableEntity, "файл повреждён"},
		{"a text", []byte("hello"), http.StatusUnprocessableEntity, "не JPEG и не PNG"},
		{"a file over 40 MB", make([]byte, 41<<20), http.StatusRequestEntityTooLarge, "до 40 МБ"},
	} {
		res, body := upload(t, base, session, csrf, "", c.file)
		if res.StatusCode != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s = %d, want %d with %q:\n%.600s", c.name, res.StatusCode, c.code, c.want, body)
		}
	}
	if _, list := send(t, "GET", base+"/admin/images", session, nil); imageAddress.MatchString(list) {
		t.Errorf("a refused picture is listed:\n%s", list)
	}
	picture := jpegOf(t, halves(30, 20))
	if res, _ := upload(t, base, session, "wrong", "", picture); res.StatusCode != http.StatusForbidden {
		t.Errorf("upload without the CSRF token = %d, want 403", res.StatusCode)
	}
	if res, _ := upload(t, base, &http.Cookie{Name: "session", Value: "x"}, csrf, "", picture); res.Header.Get("Location") != "/admin/login" {
		t.Errorf("a visitor's upload = %d to %q, want the login page", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestPublishNeedsAltOnEveryPictureOfTheTranslation(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	address := uploaded(t, base, session, csrf, "demo", jpegOf(t, halves(30, 20)))

	note := addNote(t, base, session, csrf, "alt", "2026-03-05", "a, b, c")
	publishNote(t, base, session, csrf, note, "ru", "Заметка", "![Экран заявок]("+address+")")
	for _, body := range []string{"![](" + address + ")", "![Ticket screen](" + address + ")\n\n![ ](https://img.example/a.png)"} {
		writeNote(t, base, session, csrf, note, "en", "Note", body)
		res, answer := send(t, "POST", base+"/admin/"+note+"/publish", session, url.Values{"csrf": {csrf}, "lang": {"en"}})
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(answer, "описание") || !strings.Contains(answer, `role="alert"`) {
			t.Errorf("publish %q = %d, want 422 that asks for the description:\n%s", body, res.StatusCode, answer)
		}
		_, queue := send(t, "GET", base+"/admin/review", session, nil)
		action := regexp.MustCompile(`/admin/review/` + note + `/en/\d+/publish`).FindString(queue)
		if res, answer := post(t, base, action, session, csrf); res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(answer, "описание") {
			t.Errorf("publish %q from the queue = %d, want 422", body, res.StatusCode)
		}
		if code, _ := page(t, base+"/en/blog/alt"); code != http.StatusNotFound {
			t.Errorf("the refused Translation = %d, want 404", code)
		}
	}
	// A picture inside code is not a picture.
	publishNote(t, base, session, csrf, note, "en", "Note", "![Ticket screen]("+address+")\n\n`![](x)`")

	work := addWork(t, base, session, csrf, "case", "alt")
	writeWork(t, base, session, csrf, work, "ru", "Кейс")
	if got := publishWork(t, base, session, csrf, work, "ru"); got != http.StatusSeeOther {
		t.Fatalf("publish a Case without pictures = %d, want 303", got)
	}
	writeWork(t, base, session, csrf, work, "ru", "Кейс", "![]("+address+")")
	if got := publishWork(t, base, session, csrf, work, "ru"); got != http.StatusUnprocessableEntity {
		t.Errorf("publish a Case with an undescribed picture = %d, want 422", got)
	}
}

func TestCaptionShowsUnderThePictureInItsLanguage(t *testing.T) {
	base, _ := ownerApp(t)
	session, csrf := editor(t, base)
	demo := uploaded(t, base, session, csrf, "demo", jpegOf(t, halves(30, 20)))
	concept := uploaded(t, base, session, csrf, "concept", jpegOf(t, halves(40, 20)))
	plain := uploaded(t, base, session, csrf, "", jpegOf(t, halves(50, 20)))

	note := addNote(t, base, session, csrf, "captions", "2026-03-05", "a, b, c")
	work := addWork(t, base, session, csrf, "project", "captions")
	for lang, want := range map[string][2]string{"ru": {"демо-данные", "концепт"}, "en": {"demo data", "concept"}, "uz": {"demo maʼlumotlar", "konsept"}} {
		pictures := "![One](" + demo + ")\n![Two](" + concept + ")"
		publishNote(t, base, session, csrf, note, lang, "Note", pictures+"\n\n![Three]("+plain+")\n\n![Four](https://amiryusupov.uz"+demo+")")
		writeWork(t, base, session, csrf, work, lang, "Project", pictures)
		if got := publishWork(t, base, session, csrf, work, lang); got != http.StatusSeeOther {
			t.Fatalf("publish the Project in %s = %d, want 303", lang, got)
		}
		for _, path := range []string{"/blog/captions", "/projects/captions", "/blog/rss.xml"} {
			_, body := page(t, base+"/"+lang+path)
			body = html.UnescapeString(body) // the RSS holds the HTML escaped
			inOrder(t, body, demo, ">"+want[0]+"<", concept, ">"+want[1]+"<")
			if path == "/projects/captions" {
				continue
			}
			// The owner may paste the full address; the unmarked picture before it has no caption.
			_, after, _ := strings.Cut(body, plain)
			unmarked, full, _ := strings.Cut(after, "https://amiryusupov.uz"+demo)
			if strings.Contains(unmarked, ">"+want[0]+"<") || strings.Contains(unmarked, ">"+want[1]+"<") || !strings.Contains(full, ">"+want[0]+"<") {
				t.Errorf("%s: wrong captions after the unmarked picture:\n%s", path, after)
			}
		}
	}
}
