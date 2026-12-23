//! Everything Pulse remembers, in SQLite. The tables match the Blood version's, so either can open
//! the other's file.

use rusqlite::{Connection, OptionalExtension, Result, Row, params};

pub const MAX_NAME: usize = 80;
pub const MAX_NOTE: usize = 280;

pub struct Thing {
    pub id: i64,
    pub slug: String,
    pub name: String,
    pub every: Option<i64>,
}

impl Thing {
    fn from_row(row: &Row) -> Result<Thing> {
        Ok(Thing { id: row.get(0)?, slug: row.get(1)?, name: row.get(2)?, every: row.get(3)? })
    }
}

pub struct Beat {
    pub id: i64,
    pub thing_id: i64,
    pub at: i64,
    pub note: String,
}

impl Beat {
    fn from_row(row: &Row) -> Result<Beat> {
        Ok(Beat { id: row.get(0)?, thing_id: row.get(1)?, at: row.get(2)?, note: row.get(3)? })
    }
}

pub struct Record {
    pub thing: Thing,
    pub beats: Vec<Beat>,
}

/// Lowercase letters and digits, with single dashes between them.
pub fn slugify(name: &str) -> String {
    let words: Vec<_> = name.split(|c: char| !c.is_ascii_alphanumeric()).filter(|w| !w.is_empty()).collect();
    if words.is_empty() { "thing".into() } else { words.join("-").to_ascii_lowercase() }
}

pub struct Store(Connection);

impl Store {
    pub fn open(path: &str) -> Result<Store> {
        let db = Connection::open(path)?;
        db.set_prepared_statement_cache_capacity(32);
        db.execute_batch(
            "PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL; PRAGMA synchronous = FULL; PRAGMA foreign_keys = ON;
             CREATE TABLE IF NOT EXISTS things(id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, every INTEGER);
             CREATE TABLE IF NOT EXISTS beats(id INTEGER PRIMARY KEY AUTOINCREMENT, thing_id INTEGER NOT NULL REFERENCES things(id) ON DELETE CASCADE, at INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '');
             CREATE INDEX IF NOT EXISTS beats_by_thing ON beats(thing_id, at);
             CREATE TABLE IF NOT EXISTS settings(name TEXT PRIMARY KEY, value TEXT NOT NULL);",
        )?;
        Ok(Store(db))
    }

    pub fn ping(&self) -> Result<()> {
        self.0.prepare_cached("SELECT 1")?.query_row([], |_| Ok(()))
    }

    pub fn all(&self) -> Result<Vec<Record>> {
        let mut records = self
            .0
            .prepare_cached("SELECT id, slug, name, every FROM things ORDER BY id")?
            .query_map([], |row| Ok(Record { thing: Thing::from_row(row)?, beats: Vec::new() }))?
            .collect::<Result<Vec<_>>>()?;
        let mut beats = self.0.prepare_cached("SELECT id, thing_id, at, note FROM beats ORDER BY thing_id, at, id")?;
        // Both lists are in thing order, so one pass pairs them up.
        let mut i = 0;
        for beat in beats.query_map([], Beat::from_row)? {
            let beat = beat?;
            while records.get(i).is_some_and(|r| r.thing.id < beat.thing_id) {
                i += 1;
            }
            if let Some(r) = records.get_mut(i).filter(|r| r.thing.id == beat.thing_id) {
                r.beats.push(beat);
            }
        }
        Ok(records)
    }

    fn thing(&self, slug: &str) -> Result<Option<Thing>> {
        self.0.prepare_cached("SELECT id, slug, name, every FROM things WHERE slug = ?")?.query_row([slug], Thing::from_row).optional()
    }

    pub fn find(&self, slug: &str) -> Result<Option<Record>> {
        let Some(thing) = self.thing(slug)? else { return Ok(None) };
        let mut query = self.0.prepare_cached("SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? ORDER BY at, id")?;
        let beats = query.query_map([thing.id], Beat::from_row)?.collect::<Result<_>>()?;
        Ok(Some(Record { thing, beats }))
    }

    /// Saves a thing and returns its id.
    pub fn add(&self, name: &str, every: Option<i64>) -> Result<i64> {
        let base = slugify(name);
        let mut slug = base.clone();
        let mut n = 2;
        while self.thing(&slug)?.is_some() {
            slug = format!("{base}-{n}");
            n += 1;
        }
        self.0.execute("INSERT INTO things(slug, name, every) VALUES(?, ?, ?)", params![slug, name, every])?;
        Ok(self.0.last_insert_rowid())
    }

    pub fn edit(&self, id: i64, name: &str, every: Option<i64>) -> Result<()> {
        self.0.execute("UPDATE things SET name = ?, every = ? WHERE id = ?", params![name, every, id]).map(drop)
    }

    pub fn remove(&self, id: i64) -> Result<()> {
        self.0.execute("DELETE FROM things WHERE id = ?", [id]).map(drop)
    }

    /// Saves a beat and returns its id.
    pub fn beat(&self, thing_id: i64, at: i64, note: &str) -> Result<i64> {
        self.0.prepare_cached("INSERT INTO beats(thing_id, at, note) VALUES(?, ?, ?)")?.insert(params![thing_id, at, note])
    }

    /// Records "just now" and returns the beat's id and time. A repeat within a minute counts once;
    /// a late note joins its beat.
    pub fn beat_now(&self, thing_id: i64, now: i64, note: &str) -> Result<(i64, i64)> {
        let recent = self
            .0
            .prepare_cached("SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? AND at > ? AND at <= ? ORDER BY at DESC LIMIT 1")?
            .query_row([thing_id, now - 60, now], Beat::from_row)
            .optional()?;
        match recent {
            Some(b) if note.is_empty() || b.note == note => Ok((b.id, b.at)),
            Some(b) if b.note.is_empty() => {
                self.0.execute("UPDATE beats SET note = ? WHERE id = ?", params![note, b.id])?;
                Ok((b.id, b.at))
            }
            _ => Ok((self.beat(thing_id, now, note)?, now)),
        }
    }

    /// The slug and name of the thing a beat belongs to.
    pub fn owner(&self, beat_id: i64) -> Result<Option<(String, String)>> {
        self.0
            .prepare_cached("SELECT t.slug, t.name FROM beats b JOIN things t ON t.id = b.thing_id WHERE b.id = ?")?
            .query_row([beat_id], |row| Ok((row.get(0)?, row.get(1)?)))
            .optional()
    }

    pub fn unbeat(&self, id: i64) -> Result<Option<String>> {
        let owner = self.owner(id)?;
        self.0.execute("DELETE FROM beats WHERE id = ?", [id])?;
        Ok(owner.map(|(slug, _)| slug))
    }

    /// A stored key, made the first time it's asked for.
    pub fn key(&self, name: &str) -> Result<String> {
        let mut query = self.0.prepare_cached("SELECT value FROM settings WHERE name = ?")?;
        if let Some(value) = query.query_row([name], |row| row.get(0)).optional()? {
            return Ok(value);
        }
        let mut fresh = [0u8; 24];
        getrandom::fill(&mut fresh).expect("the system can always give random bytes");
        let value: String = fresh.iter().map(|b| format!("{b:02x}")).collect();
        self.0.execute("INSERT INTO settings(name, value) VALUES(?, ?)", [name, &value])?;
        Ok(value)
    }

    pub fn reset_keys(&self) -> Result<()> {
        self.0.execute("DELETE FROM settings WHERE name IN ('session', 'api', 'calendar')", []).map(drop)
    }
}
