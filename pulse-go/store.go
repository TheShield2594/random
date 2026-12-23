package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

const (
	maxName = 80
	maxNote = 280
	schema  = `
CREATE TABLE IF NOT EXISTS things(id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, every INTEGER);
CREATE TABLE IF NOT EXISTS beats(id INTEGER PRIMARY KEY AUTOINCREMENT, thing_id INTEGER NOT NULL REFERENCES things(id) ON DELETE CASCADE, at INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS beats_by_thing ON beats(thing_id, at);
CREATE TABLE IF NOT EXISTS settings(name TEXT PRIMARY KEY, value TEXT NOT NULL);`
)

type thing struct {
	id         int64
	slug, name string
	every      *int
}

type beat struct {
	id, thingID, at int64
	note            string
}

type record struct {
	thing thing
	beats []beat
}

// store is everything Pulse remembers. The tables match the Blood version's, so either can open
// the other's file.
type store struct {
	db *sql.DB
	// writing makes a change that looks before it writes happen in one piece.
	writing                                                  sync.Mutex
	things, beats, thing, beatsOf, key, owner, insert, first *sql.Stmt
}

func openStore(path string) (*store, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	// The pragmas belong to a connection, so there is only one.
	db.SetMaxOpenConns(1)
	s := &store{db: db}
	if _, err := db.Exec("PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL; PRAGMA synchronous = FULL; PRAGMA foreign_keys = ON;" + schema); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	for stmt, query := range map[**sql.Stmt]string{
		&s.things:  "SELECT id, slug, name, every FROM things ORDER BY id",
		&s.beats:   "SELECT id, thing_id, at, note FROM beats ORDER BY thing_id, at, id",
		&s.thing:   "SELECT id, slug, name, every FROM things WHERE slug = ?",
		&s.beatsOf: "SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? ORDER BY at, id",
		&s.key:     "SELECT value FROM settings WHERE name = ?",
		&s.owner:   "SELECT t.slug, t.name FROM beats b JOIN things t ON t.id = b.thing_id WHERE b.id = ?",
		&s.insert:  "INSERT INTO beats(thing_id, at, note) VALUES(?, ?, ?) RETURNING id",
		&s.first:   "SELECT 1",
	} {
		if *stmt, err = db.Prepare(query); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	return s, nil
}

func (s *store) close() error { return s.db.Close() }

func (s *store) ping() error {
	var one int
	return s.first.QueryRow().Scan(&one)
}

func scanBeats(rows *sql.Rows, err error, each func(beat)) error {
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b beat
		if err := rows.Scan(&b.id, &b.thingID, &b.at, &b.note); err != nil {
			return err
		}
		each(b)
	}
	return rows.Err()
}

func (s *store) allThings() ([]record, error) {
	rows, err := s.things.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []record
	for rows.Next() {
		var t thing
		if err := rows.Scan(&t.id, &t.slug, &t.name, &t.every); err != nil {
			return nil, err
		}
		out = append(out, record{thing: t})
	}
	return out, rows.Err()
}

func (s *store) all() ([]record, error) {
	out, err := s.allThings()
	if err != nil {
		return nil, err
	}
	rows, err := s.beats.Query()
	i := 0
	// Both lists are in thing order, so one pass pairs them up.
	err = scanBeats(rows, err, func(b beat) {
		for i < len(out) && out[i].thing.id < b.thingID {
			i++
		}
		if i < len(out) && out[i].thing.id == b.thingID {
			out[i].beats = append(out[i].beats, b)
		}
	})
	return out, err
}

// find returns sql.ErrNoRows when nothing has that slug.
func (s *store) find(slug string) (record, error) {
	var r record
	t := &r.thing
	if err := s.thing.QueryRow(slug).Scan(&t.id, &t.slug, &t.name, &t.every); err != nil {
		return r, err
	}
	rows, err := s.beatsOf.Query(t.id)
	return r, scanBeats(rows, err, func(b beat) { r.beats = append(r.beats, b) })
}

// slugify keeps lowercase letters and digits, with single dashes between them.
func slugify(name string) string {
	var out strings.Builder
	dash := false
	for _, c := range []byte(name) {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			dash = out.Len() > 0
			continue
		}
		if dash {
			out.WriteByte('-')
			dash = false
		}
		out.WriteByte(c)
	}
	if out.Len() == 0 {
		return "thing"
	}
	return out.String()
}

// add saves a thing, with a first beat when at isn't nil.
func (s *store) add(name string, every *int, at *int64) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	base := slugify(name)
	slug := base
	for n := 2; ; n++ {
		var t thing
		err := s.thing.QueryRow(slug).Scan(&t.id, &t.slug, &t.name, &t.every)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	var id int64
	if err := s.db.QueryRow("INSERT INTO things(slug, name, every) VALUES(?, ?, ?) RETURNING id", slug, name, every).Scan(&id); err != nil {
		return err
	}
	if at == nil {
		return nil
	}
	_, err := s.beat(id, *at, "")
	return err
}

func (s *store) edit(id int64, name string, every *int) error {
	_, err := s.db.Exec("UPDATE things SET name = ?, every = ? WHERE id = ?", name, every, id)
	return err
}

func (s *store) remove(id int64) error {
	_, err := s.db.Exec("DELETE FROM things WHERE id = ?", id)
	return err
}

func (s *store) beat(thingID, at int64, note string) (beat, error) {
	b := beat{thingID: thingID, at: at, note: note}
	return b, s.insert.QueryRow(thingID, at, note).Scan(&b.id)
}

// beatNow records "just now". A repeat within a minute counts once; a late note joins its beat.
func (s *store) beatNow(thingID, now int64, note string) (beat, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	var b beat
	err := s.db.QueryRow("SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? AND at > ? AND at <= ? ORDER BY at DESC LIMIT 1", thingID, now-60, now).
		Scan(&b.id, &b.thingID, &b.at, &b.note)
	switch {
	case errors.Is(err, sql.ErrNoRows) || err == nil && note != "" && b.note != "" && b.note != note:
		return s.beat(thingID, now, note)
	case err != nil || note == "":
		return b, err
	}
	_, err = s.db.Exec("UPDATE beats SET note = ? WHERE id = ?", note, b.id)
	return b, err
}

// ownerOf names the thing a beat belongs to, or gives empty strings when there's no such beat.
func (s *store) ownerOf(beatID int64) (slug, name string, err error) {
	err = s.owner.QueryRow(beatID).Scan(&slug, &name)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return slug, name, err
}

func (s *store) unbeat(id int64) (slug string, err error) {
	if slug, _, err = s.ownerOf(id); err != nil {
		return "", err
	}
	_, err = s.db.Exec("DELETE FROM beats WHERE id = ?", id)
	return slug, err
}

// secret returns a stored key, making it the first time.
func (s *store) secret(name string) (string, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	var value string
	err := s.key.QueryRow(name).Scan(&value)
	if !errors.Is(err, sql.ErrNoRows) {
		return value, err
	}
	fresh := make([]byte, 24)
	rand.Read(fresh)
	value = hex.EncodeToString(fresh)
	_, err = s.db.Exec("INSERT INTO settings(name, value) VALUES(?, ?)", name, value)
	return value, err
}

func (s *store) resetKeys() error {
	_, err := s.db.Exec("DELETE FROM settings WHERE name IN ('session', 'api', 'calendar')")
	return err
}
