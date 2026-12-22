package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

// fields is the text of one version of a Translation, by field name.
type fields map[string]string

// entryFields lists each entry's fields; every one must be filled to publish.
var entryFields = map[string][]string{
	"hero": {"name", "title", "subtitle"},
}

// incompleteError says which languages block a publish.
type incompleteError struct{ langs []string }

func (e incompleteError) Error() string {
	return "fill every field on " + strings.ToUpper(strings.Join(e.langs, ", "))
}

var errUnknown = errors.New("unknown entry or language")

// typedTutuq is an apostrophe typed between two letters, standing in for the tutuq; quotes around words do not match.
var typedTutuq = regexp.MustCompile(`(\pL)['’` + "`" + `](\pL)`)

// normalize trims the text and stores it in NFC; in Uzbek a typed apostrophe becomes the tutuq U+02BC.
func normalize(lang, s string) string {
	s = norm.NFC.String(strings.TrimSpace(s))
	if lang == "uz" {
		s = typedTutuq.ReplaceAllString(s, "${1}ʼ${2}")
	}
	return s
}

// status is the state of a Translation as the owner sees it.
type translationStatus string

const (
	statusNone   translationStatus = "Ещё нет текста."
	statusDraft  translationStatus = "Черновик, ещё не на сайте."
	statusOnSite translationStatus = "На сайте."
	statusEdited translationStatus = "На сайте, есть неопубликованная правка."
)

// content owns Translations, their versions and publishing.
type content struct{ pool *pgxpool.Pool }

func known(entry, lang string) bool {
	_, ok := entryFields[entry]
	return ok && slices.Contains(langs, lang)
}

// saveDraft adds a version on top of the Translation; the site keeps showing the published one.
func (c content) saveDraft(ctx context.Context, entry, lang string, in fields) error {
	if !known(entry, lang) {
		return errUnknown
	}
	f := fields{}
	for _, name := range entryFields[entry] {
		f[name] = normalize(lang, in[name])
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO translations (entry, lang) VALUES ($1, $2) ON CONFLICT DO NOTHING`, entry, lang); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO versions (entry, lang, fields) VALUES ($1, $2, $3)`, entry, lang, f)
		return err
	})
}

// draft returns the newest version and the Translation's status. No version: empty fields.
func (c content) draft(ctx context.Context, entry, lang string) (fields, translationStatus, error) {
	if !known(entry, lang) {
		return nil, "", errUnknown
	}
	f := fields{}
	var onSite, isPublished bool
	err := c.pool.QueryRow(ctx, `
		SELECT v.fields, t.published_version IS NOT NULL, t.published_version IS NOT DISTINCT FROM v.id
		FROM versions v JOIN translations t USING (entry, lang)
		WHERE v.entry = $1 AND v.lang = $2 ORDER BY v.id DESC LIMIT 1`, entry, lang).Scan(&f, &onSite, &isPublished)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return f, statusNone, nil
	case err != nil:
		return nil, "", err
	case isPublished:
		return f, statusOnSite, nil
	case onSite:
		return f, statusEdited, nil
	default:
		return f, statusDraft, nil
	}
}

// publish puts the newest version of every language on the site at once, only if all of them are filled in.
// shortcut: every entry needs all three languages, as the Hero does; Notes, Cases and Projects will publish one language.
func (c content) publish(ctx context.Context, entry string) error {
	names, ok := entryFields[entry]
	if !ok {
		return errUnknown
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		// Lock the Translations so a draft saved meanwhile is not half-published.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM translations WHERE entry = $1 FOR UPDATE`, entry); err != nil {
			return err
		}
		var missing []string
		latest := map[string]int64{}
		for _, lang := range langs {
			var id int64
			f := fields{}
			err := tx.QueryRow(ctx, `SELECT id, fields FROM versions WHERE entry = $1 AND lang = $2 ORDER BY id DESC LIMIT 1`,
				entry, lang).Scan(&id, &f)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if slices.ContainsFunc(names, func(n string) bool { return f[n] == "" }) {
				missing = append(missing, lang)
			}
			latest[lang] = id
		}
		if missing != nil {
			return incompleteError{missing}
		}
		for lang, id := range latest {
			if _, err := tx.Exec(ctx, `UPDATE translations SET published_version = $3 WHERE entry = $1 AND lang = $2`, entry, lang, id); err != nil {
				return fmt.Errorf("publish %s %s: %w", entry, lang, err)
			}
		}
		return nil
	})
}

// published returns the Translation as it is on the site, or nil if it is not published.
func (c content) published(ctx context.Context, entry, lang string) (fields, error) {
	f := fields{}
	err := c.pool.QueryRow(ctx, `
		SELECT v.fields FROM translations t JOIN versions v ON v.id = t.published_version
		WHERE t.entry = $1 AND t.lang = $2`, entry, lang).Scan(&f)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return f, err
}
