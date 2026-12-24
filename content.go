package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

// fields is the text of one version of a Translation, by field name.
type fields map[string]string

// entryFields lists each entry's fields; every one but optionalFields must be filled to publish.
var entryFields = map[string][]string{
	"hero":       {"name", "title", "subtitle", "og", "seo_title", "seo_description"},
	"principles": {"title1", "text1", "title2", "text2", "title3", "text3"},
	// shortcut: the links repeat in every language, as publishing needs all fields; move them to a language-free record if that annoys the owner.
	"contacts": {"text", "telegram", "email", "phone", "linkedin", "github"},
}

// experienceFields are the fields of one Experience record, entry "exp-<id>".
var experienceFields = []string{"when", "title", "text"}

// skillFields are the fields of a Skill, entry "skill-<id>".
var skillFields = []string{"skill"}

// pageFields are the fields of a Case ("case-<id>"), a Project ("project-<id>") and a Note ("note-<id>"), by kind:
// the records with a page of their own.
var pageFields = map[string][]string{
	"case":    {"title", "role", "years", "stack", "status", "summary", "task", "actions", "result", "images", "og", "seo_title", "seo_description"},
	"project": {"title", "role", "years", "stack", "status", "summary", "why", "features", "design", "images", "og", "seo_title", "seo_description"},
	"note":    {"title", "body", "og", "seo_title", "seo_description"},
}

// optionalFields may stay empty: a Case or Project without pictures, a page with the automatic OG picture, search title and description.
var optionalFields = map[string]bool{"images": true, "og": true, "seo_title": true, "seo_description": true}

// markdownFields are written in Markdown; the rest is plain text.
var markdownFields = map[string]bool{"body": true, "images": true}

// numberedID returns the record id of an entry "<prefix>-<id>"; only the canonical form counts.
func numberedID(entry, prefix string) (int64, bool) {
	s, ok := strings.CutPrefix(entry, prefix+"-")
	id, err := strconv.ParseInt(s, 10, 64)
	return id, ok && err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

// experienceID returns the record id of an Experience entry "exp-<id>".
func experienceID(entry string) (int64, bool) { return numberedID(entry, "exp") }

// skillID returns the record id of a Skill entry "skill-<id>".
func skillID(entry string) (int64, bool) { return numberedID(entry, "skill") }

// pageOf returns the kind and record id of a Case, Project or Note entry. Each of its Translations publishes alone.
func pageOf(entry string) (kind string, id int64, ok bool) {
	for kind := range pageFields {
		if id, ok := numberedID(entry, kind); ok {
			return kind, id, true
		}
	}
	return "", 0, false
}

// fieldsOf returns the entry's fields, false for an unknown entry.
func fieldsOf(entry string) ([]string, bool) {
	if _, ok := experienceID(entry); ok {
		return experienceFields, true
	}
	if _, ok := skillID(entry); ok {
		return skillFields, true
	}
	if kind, _, ok := pageOf(entry); ok {
		return pageFields[kind], true
	}
	f, ok := entryFields[entry]
	return f, ok
}

// incompleteError says which languages block a publish.
type incompleteError struct{ langs []string }

func (e incompleteError) Error() string {
	return "fill every field on " + strings.ToUpper(strings.Join(e.langs, ", "))
}

var (
	errUnknown = errors.New("unknown entry or language")
	// errNoAlt says a picture of the Translation has no description in its language.
	errNoAlt = errors.New("describe every picture")
	// errOwnOG says the field "og" holds something other than an uploaded picture.
	errOwnOG = errors.New("the OG picture must be an uploaded one")
)

// unfilled says a field needed to publish is empty.
func unfilled(entry string, f fields) bool {
	return slices.ContainsFunc(fieldNames(entry), func(n string) bool { return !optionalFields[n] && f[n] == "" })
}

// badPicture says why the pictures of a filled Translation keep it off the site, nil if they do not.
func (c content) badPicture(f fields) error {
	if lacksAlt(f) {
		return errNoAlt
	}
	if own, ok := ownPicture(f); !ok || own != "" && !c.pictures.has(own) {
		return errOwnOG
	}
	return nil
}

// lacksAlt says a picture in the Translation has no description.
func lacksAlt(f fields) bool {
	for name := range markdownFields {
		if pictureWithoutAlt(f[name]) {
			return true
		}
	}
	return false
}

// typedTutuq is an apostrophe typed between two letters, standing in for the tutuq; quotes around words do not match.
var typedTutuq = regexp.MustCompile(`(\pL)['’` + "`" + `](\pL)`)

// normalize trims the text of the field name and stores it in NFC; in Uzbek a typed apostrophe becomes the tutuq U+02BC.
func normalize(lang, name, s string) string {
	s = norm.NFC.String(strings.TrimSpace(s))
	if lang == "uz" && markdownFields[name] {
		s = markdownTutuq(s)
	} else if lang == "uz" {
		s = typedTutuq.ReplaceAllString(s, "${1}ʼ${2}")
	}
	return s
}

// status is the state of a Translation as the owner sees it.
type translationStatus string

const (
	statusNone      translationStatus = "Ещё нет текста."
	statusDraft     translationStatus = "Черновик, ещё не на сайте."
	statusOnSite    translationStatus = "На сайте."
	statusEdited    translationStatus = "На сайте, есть неопубликованная правка."
	statusWithdrawn translationStatus = "Снято с сайта, текст сохранён."
)

// Short is the status in the lists.
func (s translationStatus) Short() string {
	return map[translationStatus]string{statusNone: "нет", statusDraft: "черновик", statusOnSite: "на сайте",
		statusEdited: "есть правка", statusWithdrawn: "снят"}[s]
}

// OnSite says visitors see some text of the Translation.
func (s translationStatus) OnSite() bool { return s == statusOnSite || s == statusEdited }

// statusOf derives the status from the ids of the newest version, the one on the site and the one last taken off it, 0 for none.
func statusOf(newest, published, withdrawn int64) translationStatus {
	switch {
	case newest == 0:
		return statusNone
	case newest == published:
		return statusOnSite
	case published != 0:
		return statusEdited
	case newest == withdrawn:
		return statusWithdrawn
	default:
		return statusDraft
	}
}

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
	pool     *pgxpool.Pool
	role     role
	pictures images // to check that a picture is uploaded
}

// ownerOnly guards every action that changes the site or rewrites what the owner reviewed.
func (c content) ownerOnly() error {
	if c.role != roleOwner {
		return errForbidden
	}
	return nil
}

func known(entry, lang string) bool {
	_, ok := fieldsOf(entry)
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
	names, _ := fieldsOf(entry)
	f := fields{}
	for _, name := range names {
		f[name] = normalize(lang, name, in[name])
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		for prefix, table := range map[string]string{"exp": "experience", "skill": "skills"} {
			id, ok := numberedID(entry, prefix)
			if !ok {
				continue
			}
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1)`, id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return errUnknown
			}
		}
		if kind, id, ok := pageOf(entry); ok {
			// The lock keeps a delete from leaving this draft behind without its record.
			q, args := `SELECT 1 FROM works WHERE id = $1 AND kind = $2 FOR KEY SHARE`, []any{id, kind}
			if kind == "note" {
				q, args = `SELECT 1 FROM notes WHERE id = $1 FOR KEY SHARE`, []any{id}
			}
			err := tx.QueryRow(ctx, q, args...).Scan(new(int))
			if errors.Is(err, pgx.ErrNoRows) {
				return errUnknown
			}
			if err != nil {
				return err
			}
		}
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
	var newest, published, withdrawn int64
	err := c.pool.QueryRow(ctx, `
		SELECT v.fields, v.id, coalesce(t.published_version, 0), coalesce(t.withdrawn_version, 0)
		FROM versions v JOIN translations t USING (entry, lang)
		WHERE v.entry = $1 AND v.lang = $2 ORDER BY v.id DESC LIMIT 1`, entry, lang).Scan(&f, &newest, &published, &withdrawn)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	return f, statusOf(newest, published, withdrawn), nil
}

// statuses holds the status of every Translation that was ever saved, by entry and language.
type statuses map[string]map[string]translationStatus

// langStatus is the status of one Translation in a list.
type langStatus struct {
	Entry, Lang string
	Status      translationStatus
}

// LangUpper names the language as the admin shows it.
func (l langStatus) LangUpper() string { return strings.ToUpper(l.Lang) }

// Of lists the entry's status in every language.
func (s statuses) Of(entry string) []langStatus {
	var list []langStatus
	for _, lang := range langs {
		list = append(list, langStatus{entry, lang, cmp.Or(s[entry][lang], statusNone)})
	}
	return list
}

// statuses reads the status of every Translation.
func (c content) statuses(ctx context.Context) (statuses, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT t.entry, t.lang, coalesce(max(v.id), 0), coalesce(t.published_version, 0), coalesce(t.withdrawn_version, 0)
		FROM translations t LEFT JOIN versions v USING (entry, lang) GROUP BY t.entry, t.lang`)
	if err != nil {
		return nil, err
	}
	all := statuses{}
	var entry, lang string
	var newest, published, withdrawn int64
	_, err = pgx.ForEachRow(rows, []any{&entry, &lang, &newest, &published, &withdrawn}, func() error {
		if all[entry] == nil {
			all[entry] = map[string]translationStatus{}
		}
		all[entry][lang] = statusOf(newest, published, withdrawn)
		return nil
	})
	return all, err
}

// entries lists every entry the owner has, with texts or without.
func (c content) entries(ctx context.Context) ([]string, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT 'exp-' || id FROM experience
		UNION ALL SELECT kind || '-' || id FROM works
		UNION ALL SELECT 'skill-' || id FROM skills
		UNION ALL SELECT 'note-' || id FROM notes`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return slices.AppendSeq(list, maps.Keys(entryFields)), err
}

// publish puts the newest version on the site, only if it is filled in: of lang alone for a Case, Project or Note,
// of every language at once for the rest, where lang is ignored.
func (c content) publish(ctx context.Context, entry, lang string) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if _, ok := fieldsOf(entry); !ok {
		return errUnknown
	}
	targets := langs
	if _, _, one := pageOf(entry); one {
		if !slices.Contains(langs, lang) {
			return errUnknown
		}
		targets = []string{lang}
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		// Lock the Translations so a draft saved meanwhile is not half-published.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM translations WHERE entry = $1 FOR UPDATE`, entry); err != nil {
			return err
		}
		var missing []string
		latest := map[string]int64{}
		for _, lang := range targets {
			var id int64
			f := fields{}
			err := tx.QueryRow(ctx, `SELECT id, fields FROM versions WHERE entry = $1 AND lang = $2 ORDER BY id DESC LIMIT 1`,
				entry, lang).Scan(&id, &f)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if unfilled(entry, f) {
				missing = append(missing, lang)
			} else if err := c.badPicture(f); err != nil {
				return err
			}
			latest[lang] = id
		}
		if missing != nil {
			return incompleteError{missing}
		}
		for lang, id := range latest {
			if err := putOnSite(ctx, tx, entry, lang, id); err != nil {
				return fmt.Errorf("publish %s %s: %w", entry, lang, err)
			}
		}
		return nil
	})
}

// putOnSite points the Translation at the version; the page changed now, unless it already shows the same text.
func putOnSite(ctx context.Context, tx pgx.Tx, entry, lang string, id int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE translations SET published_version = $3,
			changed_at = CASE WHEN (SELECT fields FROM versions WHERE id = published_version) = (SELECT fields FROM versions WHERE id = $3)
				THEN changed_at ELSE $4 END
		WHERE entry = $1 AND lang = $2`, entry, lang, id, now())
	return err
}

// touch says the pages of the entry changed now without a new text: another address, date or tags.
func touch(ctx context.Context, tx pgx.Tx, entry string) error {
	_, err := tx.Exec(ctx, `UPDATE translations SET changed_at = $2 WHERE entry = $1 AND published_version IS NOT NULL`, entry, now())
	return err
}

// telegram returns the Telegram link of the published Contacts, empty if there are none.
func (c content) telegram(ctx context.Context, lang string) (string, error) {
	f, err := c.published(ctx, "contacts", lang)
	return f["telegram"], err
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

// lockDraft locks the Translation against new drafts and returns the ids of its newest version and of the one below the draft:
// on the site or, if none is, taken off it; 0 for none.
func lockDraft(ctx context.Context, tx pgx.Tx, entry, lang string) (newest, base int64, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(published_version, withdrawn_version, 0) FROM translations WHERE entry = $1 AND lang = $2 FOR UPDATE`,
		entry, lang).Scan(&base)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, errStale
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM versions WHERE entry = $1 AND lang = $2`, entry, lang).Scan(&newest)
	}
	return newest, base, err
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
		newest, base, err := lockDraft(ctx, tx, entry, lang)
		if err != nil {
			return err
		}
		if newest != id || base == id {
			return errStale
		}
		f := fields{}
		if err := tx.QueryRow(ctx, `SELECT fields FROM versions WHERE id = $1`, id).Scan(&f); err != nil {
			return err
		}
		if unfilled(entry, f) {
			return incompleteError{[]string{lang}}
		}
		if err := c.badPicture(f); err != nil {
			return err
		}
		if _, _, one := pageOf(entry); !one {
			var others int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM translations WHERE entry = $1 AND lang <> $2 AND published_version IS NOT NULL`,
				entry, lang).Scan(&others); err != nil {
				return err
			}
			if others < len(langs)-1 {
				return errPublishAllFirst
			}
		}
		return putOnSite(ctx, tx, entry, lang, id)
	})
}

// reject removes the reviewed draft, every version saved after the published or withdrawn one; the site does not change.
func (c content) reject(ctx context.Context, entry, lang string, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if !known(entry, lang) {
		return errUnknown
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		newest, base, err := lockDraft(ctx, tx, entry, lang)
		if err != nil {
			return err
		}
		if newest != id || base == id {
			return errStale
		}
		_, err = tx.Exec(ctx, `DELETE FROM versions WHERE entry = $1 AND lang = $2 AND id > $3 AND id <= $4`, entry, lang, base, id)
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
	Saved       time.Time
	Next, Now   fields // Now: the text on the site, or the source RU for a new Translation
	Source      bool   // Now is the source RU, not this Translation
}

// LangUpper names the language as the admin shows it.
func (r review) LangUpper() string { return strings.ToUpper(r.Lang) }

// queue lists every draft: the newest version of a Translation, neither on the site nor taken off it.
func (c content) queue(ctx context.Context) ([]review, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT entry, lang, id, created_at, fields, now_fields FROM (
			SELECT DISTINCT ON (v.entry, v.lang) v.entry, v.lang, v.id, v.created_at, v.fields, coalesce(t.published_version, t.withdrawn_version) AS base, p.fields AS now_fields
			FROM versions v JOIN translations t USING (entry, lang) LEFT JOIN versions p ON p.id = t.published_version
			ORDER BY v.entry, v.lang, v.id DESC) d
		WHERE id IS DISTINCT FROM base
		ORDER BY entry, array_position(ARRAY['ru', 'en', 'uz'], lang)`)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (review, error) {
		var r review
		err := row.Scan(&r.Entry, &r.Lang, &r.Version, &r.Saved, &r.Next, &r.Now)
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

// Names lists the entry's fields in order, for the admin.
func (r review) Names() []string { return fieldNames(r.Entry) }

// fieldNames lists the entry's fields, none for an unknown entry.
func fieldNames(entry string) []string {
	n, _ := fieldsOf(entry)
	return n
}

// experienceRecord is one Experience record as the admin lists it.
type experienceRecord struct {
	ID     int64
	InPath bool
	RU     fields // the newest RU text, empty if none
}

// Entry names the record's Translations.
func (e experienceRecord) Entry() string { return "exp-" + strconv.FormatInt(e.ID, 10) }

// addExperience appends an empty record at the end of the list and returns its id.
func (c content) addExperience(ctx context.Context) (int64, error) {
	if err := c.ownerOnly(); err != nil {
		return 0, err
	}
	var id int64
	err := pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		// The lock keeps two adds from taking the same position.
		if _, err := tx.Exec(ctx, `LOCK TABLE experience IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO experience (position) SELECT coalesce(max(position), 0) + 1 FROM experience RETURNING id`).Scan(&id)
	})
	return id, err
}

// setInPath says whether the record shows in the Path on the Home page or only in the Résumé PDF.
func (c content) setInPath(ctx context.Context, id int64, inPath bool) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	tag, err := c.pool.Exec(ctx, `UPDATE experience SET in_path = $2 WHERE id = $1`, id, inPath)
	if err == nil && tag.RowsAffected() == 0 {
		return errUnknown
	}
	return err
}

// move swaps a record of a table ("experience" or "works") with its neighbour above (by -1) or below (by +1);
// at either end nothing changes.
func (c content) move(ctx context.Context, table string, id int64, by int) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if table != "experience" && table != "works" {
		return errUnknown
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, position FROM `+table+` ORDER BY position FOR UPDATE`)
		if err != nil {
			return err
		}
		type rec struct{ ID, Position int64 }
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[rec])
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(r rec) bool { return r.ID == id })
		if i < 0 {
			return errUnknown
		}
		j := i + by
		if j < 0 || j >= len(list) {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE `+table+` SET position = CASE id WHEN $1 THEN $4::bigint ELSE $3::bigint END WHERE id IN ($1, $2)`,
			list[i].ID, list[j].ID, list[i].Position, list[j].Position)
		return err
	})
}

// experience lists every record in order with its newest RU text.
func (c content) experience(ctx context.Context) ([]experienceRecord, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT e.id, e.in_path, coalesce((SELECT fields FROM versions WHERE entry = 'exp-' || e.id AND lang = 'ru' ORDER BY id DESC LIMIT 1), '{}')
		FROM experience e ORDER BY e.position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[experienceRecord])
}

// openToOffers says whether the Плашка «Открыт к предложениям» is on.
func (c content) openToOffers(ctx context.Context) (bool, error) {
	var open bool
	err := c.pool.QueryRow(ctx, `SELECT open_to_offers FROM site_flags`).Scan(&open)
	return open, err
}

// setOpenToOffers turns the Плашка on or off in every language at once.
func (c content) setOpenToOffers(ctx context.Context, open bool) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `UPDATE site_flags SET open_to_offers = $1`, open)
	return err
}

// pathEntries lists the entries of the records shown in the Path, in order.
func (c content) pathEntries(ctx context.Context) ([]string, error) {
	rows, err := c.pool.Query(ctx, `SELECT 'exp-' || id FROM experience WHERE in_path ORDER BY position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// publishedExperience lists the texts of every record published in lang, in the Path or not, in the owner's order.
func (c content) publishedExperience(ctx context.Context, lang string) ([]fields, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT v.fields FROM experience e
		JOIN translations t ON t.entry = 'exp-' || e.id AND t.lang = $1
		JOIN versions v ON v.id = t.published_version
		ORDER BY e.position`, lang)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[fields])
}

var (
	// errSlug says the address is not lowercase Latin letters, digits and single hyphens.
	errSlug = errors.New("the address must be lowercase Latin letters, digits and hyphens")
	// errSlugTaken says another record of the same kind has this address.
	errSlugTaken = errors.New("the address is taken")
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// cleanSlug lowercases and trims the address, errSlug if it is not Latin.
func cleanSlug(slug string) (string, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if len(slug) > 100 || !slugPattern.MatchString(slug) {
		return "", errSlug
	}
	return slug, nil
}

// taken turns a unique-key clash into errSlugTaken.
func taken(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return errSlugTaken
	}
	return err
}

// work is one Case or Project as the admin lists it.
type work struct {
	ID         int64
	Kind, Slug string
	RU         fields // the newest RU text, empty if none
}

// Entry names the record's Translations.
func (w work) Entry() string { return w.Kind + "-" + strconv.FormatInt(w.ID, 10) }

// addWork appends a Case or Project with the address slug at the end of the list and returns its entry.
func (c content) addWork(ctx context.Context, kind, slug string) (string, error) {
	if err := c.ownerOnly(); err != nil {
		return "", err
	}
	if kind != "case" && kind != "project" {
		return "", errUnknown
	}
	slug, err := cleanSlug(slug)
	if err != nil {
		return "", err
	}
	var id int64
	err = pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		// The lock keeps two adds from taking the same position.
		if _, err := tx.Exec(ctx, `LOCK TABLE works IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO works (kind, slug, position) SELECT $1, $2, coalesce(max(position), 0) + 1 FROM works RETURNING id`,
			kind, slug).Scan(&id)
		if err != nil {
			return taken(err)
		}
		// A live record takes the address over from an old redirect.
		_, err = tx.Exec(ctx, `DELETE FROM work_redirects WHERE kind = $1 AND slug = $2`, kind, slug)
		return err
	})
	if err != nil {
		return "", err
	}
	return work{ID: id, Kind: kind}.Entry(), nil
}

// setSlug changes the record's address. If any Translation is on the site, the old address answers with a 301.
func (c content) setSlug(ctx context.Context, id int64, slug string) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	slug, err := cleanSlug(slug)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		var kind, old string
		var onSite bool
		err := tx.QueryRow(ctx, `
			SELECT kind, slug, EXISTS (SELECT 1 FROM translations WHERE entry = kind || '-' || id AND published_version IS NOT NULL)
			FROM works WHERE id = $1 FOR UPDATE`, id).Scan(&kind, &old, &onSite)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnknown
		}
		if err != nil || old == slug {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE works SET slug = $2 WHERE id = $1`, id, slug); err != nil {
			return taken(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM work_redirects WHERE kind = $1 AND slug = $2`, kind, slug); err != nil {
			return err
		}
		if !onSite {
			return nil
		}
		if err := touch(ctx, tx, work{ID: id, Kind: kind}.Entry()); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO work_redirects (kind, slug, work_id) VALUES ($1, $2, $3)
			ON CONFLICT (kind, slug) DO UPDATE SET work_id = excluded.work_id`, kind, old, id)
		return err
	})
}

// unpublish takes one Translation of a Case, Project or Note off the site; its versions stay, and publishing brings it back.
func (c content) unpublish(ctx context.Context, entry, lang string) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	if _, _, ok := pageOf(entry); !ok || !known(entry, lang) {
		return errUnknown
	}
	_, err := c.pool.Exec(ctx, `
		UPDATE translations SET withdrawn_version = published_version, published_version = NULL
		WHERE entry = $1 AND lang = $2 AND published_version IS NOT NULL`, entry, lang)
	return err
}

// deleteWork removes the record for good with every Translation, version and old address.
func (c content) deleteWork(ctx context.Context, id int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, `DELETE FROM works WHERE id = $1 RETURNING kind`, id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnknown
		}
		if err != nil {
			return err
		}
		return deleteTexts(ctx, tx, work{ID: id, Kind: kind}.Entry())
	})
}

// deleteTexts removes every Translation and version of the entry.
func deleteTexts(ctx context.Context, tx pgx.Tx, entry string) error {
	for _, q := range []string{
		`UPDATE translations SET published_version = NULL, withdrawn_version = NULL WHERE entry = $1`,
		`DELETE FROM versions WHERE entry = $1`,
		`DELETE FROM translations WHERE entry = $1`,
	} {
		if _, err := tx.Exec(ctx, q, entry); err != nil {
			return err
		}
	}
	return nil
}

// works lists every Case and Project in order with its newest RU text.
func (c content) works(ctx context.Context) ([]work, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT w.id, w.kind, w.slug,
			coalesce((SELECT fields FROM versions WHERE entry = w.kind || '-' || w.id AND lang = 'ru' ORDER BY id DESC LIMIT 1), '{}')
		FROM works w ORDER BY w.position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[work])
}

// slugOf returns the current address of a Case, Project or Note.
func (c content) slugOf(ctx context.Context, kind string, id int64) (string, error) {
	if kind == "note" {
		n, err := c.note(ctx, id)
		return n.Slug, err
	}
	var slug string
	err := c.pool.QueryRow(ctx, `SELECT slug FROM works WHERE id = $1`, id).Scan(&slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errUnknown
	}
	return slug, err
}

// findPage returns the entry and current address of the record a Case, Project or Note address points at,
// the old address of a record included. errUnknown if none.
func (c content) findPage(ctx context.Context, kind, slug string) (entry, current string, err error) {
	var id int64
	q, args := `
		SELECT id, slug FROM works WHERE kind = $1 AND slug = $2
		UNION ALL
		SELECT w.id, w.slug FROM work_redirects r JOIN works w ON w.id = r.work_id WHERE r.kind = $1 AND r.slug = $2`, []any{kind, slug}
	if kind == "note" {
		q, args = `
		SELECT id, slug FROM notes WHERE slug = $1
		UNION ALL
		SELECT n.id, n.slug FROM note_redirects r JOIN notes n ON n.id = r.note_id WHERE r.slug = $1`, []any{slug}
	}
	err = c.pool.QueryRow(ctx, q, args...).Scan(&id, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", errUnknown
	}
	return work{ID: id, Kind: kind}.Entry(), current, err
}

// workCard is one published record in the Home panel.
type workCard struct {
	ID         int64
	Kind, Slug string
	Text       fields
}

// publishedWorks lists the records published in lang, in the owner's order.
func (c content) publishedWorks(ctx context.Context, lang string) ([]workCard, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT w.id, w.kind, w.slug, v.fields FROM works w
		JOIN translations t ON t.entry = w.kind || '-' || w.id AND t.lang = $1
		JOIN versions v ON v.id = t.published_version
		ORDER BY w.position`, lang)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[workCard])
}

// skill is one Skill with the Cases and Projects where it was used.
type skill struct {
	ID    int64
	RU    fields  // the newest RU text, empty if none
	Works []int64 // ids of the records
}

// Entry names the Skill's Translations.
func (s skill) Entry() string { return "skill-" + strconv.FormatInt(s.ID, 10) }

// UsedIn says whether the Skill is tied to the record.
func (s skill) UsedIn(work int64) bool { return slices.Contains(s.Works, work) }

// addSkill adds an empty Skill at the end of the list and returns its entry.
func (c content) addSkill(ctx context.Context) (string, error) {
	if err := c.ownerOnly(); err != nil {
		return "", err
	}
	var s skill
	err := c.pool.QueryRow(ctx, `INSERT INTO skills DEFAULT VALUES RETURNING id`).Scan(&s.ID)
	return s.Entry(), err
}

// setSkillWorks ties the Skill to exactly these Cases and Projects; one deleted meanwhile is skipped.
func (c content) setSkillWorks(ctx context.Context, id int64, works []int64) error {
	if err := c.ownerOnly(); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT 1 FROM skills WHERE id = $1 FOR UPDATE`, id).Scan(new(int))
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnknown
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM skill_works WHERE skill_id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO skill_works (skill_id, work_id) SELECT $1, id FROM works WHERE id = ANY($2) FOR KEY SHARE`, id, works)
		return err
	})
}

// skills lists every Skill in order with its newest RU text and its Cases and Projects.
func (c content) skills(ctx context.Context) ([]skill, error) {
	rows, err := c.pool.Query(ctx, `
		SELECT s.id, coalesce((SELECT fields FROM versions WHERE entry = 'skill-' || s.id AND lang = 'ru' ORDER BY id DESC LIMIT 1), '{}'),
			ARRAY(SELECT work_id FROM skill_works WHERE skill_id = s.id)
		FROM skills s ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[skill])
}
