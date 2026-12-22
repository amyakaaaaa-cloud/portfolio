package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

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

// role is who calls the Content module. The zero role, a visitor, can only read.
type role int

const (
	roleVisitor role = iota
	roleAgent        // creates and edits drafts, reads
	roleOwner        // also publishes, rejects and restores
)

// errForbidden says the action belongs to someone with more rights than the caller.
var errForbidden = errors.New("not allowed for this role")

// content owns Translations, their versions and publishing.
type content struct {
	pool *pgxpool.Pool
	role role
}

// ownerOnly guards every action that changes the site or rewrites what the owner reviewed.
// shortcut: unpublish, delete and address change do not exist yet; each must call this first when it arrives (#28).
func (c content) ownerOnly() error {
	if c.role != roleOwner {
		return errForbidden
	}
	return nil
}

func known(entry, lang string) bool {
	_, ok := entryFields[entry]
	return ok && slices.Contains(langs, lang)
}

// saveDraft adds a version on top of the Translation; the site keeps showing the published one.
func (c content) saveDraft(ctx context.Context, entry, lang string, in fields) error {
	if c.role == roleVisitor {
		return errForbidden
	}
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
	if err := c.ownerOnly(); err != nil {
		return err
	}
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

var (
	// errStale says the draft is no longer the one the owner reviewed.
	errStale = errors.New("the draft changed or is gone")
	// errPublishAllFirst says the entry first goes on the site in every language at once.
	errPublishAllFirst = errors.New("publish every language together first")
)

// lockDraft locks the Translation against new drafts and returns its newest and published version ids, 0 for none.
func lockDraft(ctx context.Context, tx pgx.Tx, entry, lang string) (newest, published int64, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(published_version, 0) FROM translations WHERE entry = $1 AND lang = $2 FOR UPDATE`,
		entry, lang).Scan(&published)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, errStale
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM versions WHERE entry = $1 AND lang = $2`, entry, lang).Scan(&newest)
	}
	return newest, published, err
}

// publishDraft puts the reviewed draft of one Translation on the site, if it is still the newest version.
func (c content) publishDraft(ctx context.Context, entry, lang string, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if !known(entry, lang) {
		return errUnknown
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		newest, published, err := lockDraft(ctx, tx, entry, lang)
		if err != nil {
			return err
		}
		if newest != id || published == id {
			return errStale
		}
		f := fields{}
		if err := tx.QueryRow(ctx, `SELECT fields FROM versions WHERE id = $1`, id).Scan(&f); err != nil {
			return err
		}
		if slices.ContainsFunc(entryFields[entry], func(n string) bool { return f[n] == "" }) {
			return incompleteError{[]string{lang}}
		}
		// shortcut: like publish, assumes every entry needs all languages; one-language entries will skip this.
		var others int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM translations WHERE entry = $1 AND lang <> $2 AND published_version IS NOT NULL`,
			entry, lang).Scan(&others); err != nil {
			return err
		}
		if others < len(langs)-1 {
			return errPublishAllFirst
		}
		_, err = tx.Exec(ctx, `UPDATE translations SET published_version = $3 WHERE entry = $1 AND lang = $2`, entry, lang, id)
		return err
	})
}

// reject removes the reviewed draft, every version saved after the published one; the site does not change.
func (c content) reject(ctx context.Context, entry, lang string, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if !known(entry, lang) {
		return errUnknown
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		newest, published, err := lockDraft(ctx, tx, entry, lang)
		if err != nil {
			return err
		}
		if newest != id || published == id {
			return errStale
		}
		_, err = tx.Exec(ctx, `DELETE FROM versions WHERE entry = $1 AND lang = $2 AND id > $3 AND id <= $4`, entry, lang, published, id)
		return err
	})
}

// version is one saved text of a Translation.
type version struct {
	ID      int64
	Created time.Time
	Fields  fields
	OnSite  bool
}

// history lists every version of the Translation, newest first.
func (c content) history(ctx context.Context, entry, lang string) ([]version, error) {
	if !known(entry, lang) {
		return nil, errUnknown
	}
	rows, err := c.pool.Query(ctx, `
		SELECT v.id, v.created_at, v.fields, v.id IS NOT DISTINCT FROM t.published_version
		FROM versions v JOIN translations t USING (entry, lang)
		WHERE v.entry = $1 AND v.lang = $2 ORDER BY v.id DESC`, entry, lang)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[version])
}

// restore copies an old version as the new draft; history is never rewritten.
func (c content) restore(ctx context.Context, entry, lang string, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if !known(entry, lang) {
		return errUnknown
	}
	tag, err := c.pool.Exec(ctx, `
		INSERT INTO versions (entry, lang, fields)
		SELECT entry, lang, fields FROM versions WHERE id = $3 AND entry = $1 AND lang = $2`, entry, lang, id)
	if err == nil && tag.RowsAffected() == 0 {
		return errUnknown
	}
	return err
}

// review is a draft waiting for the owner, shown next to what it replaces.
type review struct {
	Entry, Lang string
	Version     int64
	Next, Now   fields // Now: the text on the site, or the source RU for a new Translation
	Source      bool   // Now is the source RU, not this Translation
}

// LangUpper names the language as the admin shows it.
func (r review) LangUpper() string { return strings.ToUpper(r.Lang) }

// queue lists every Translation whose newest version is not on the site.
func (c content) queue(ctx context.Context) ([]review, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT entry, lang, id, fields, now_fields FROM (
			SELECT DISTINCT ON (v.entry, v.lang) v.entry, v.lang, v.id, v.fields, t.published_version, p.fields AS now_fields
			FROM versions v JOIN translations t USING (entry, lang) LEFT JOIN versions p ON p.id = t.published_version
			ORDER BY v.entry, v.lang, v.id DESC) d
		WHERE id IS DISTINCT FROM published_version
		ORDER BY entry, array_position(ARRAY['ru', 'en', 'uz'], lang)`)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (review, error) {
		var r review
		err := row.Scan(&r.Entry, &r.Lang, &r.Version, &r.Next, &r.Now)
		return r, err
	})
	for i := range items {
		if err != nil || items[i].Now != nil || items[i].Lang == "ru" {
			continue
		}
		r := &items[i]
		r.Source = true
		if r.Now, err = c.published(ctx, r.Entry, "ru"); err == nil && r.Now == nil {
			r.Now, _, err = c.draft(ctx, r.Entry, "ru")
		}
	}
	return items, err
}
