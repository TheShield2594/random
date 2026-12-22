// Everything Pulse remembers, in SQLite. The tables match the Blood version, so either can open
// the other's file.
import { DatabaseSync } from "node:sqlite";
import { randomBytes } from "node:crypto";

export const MAX_NAME = 80;
export const MAX_NOTE = 280;

/** Lowercase letters and digits with single dashes between them. */
export const slugify = (name) =>
  name.replace(/[^A-Za-z0-9]+/g, "-").replace(/^-|-$/g, "").toLowerCase() || "thing";

export function openStore(path) {
  const db = new DatabaseSync(path);
  db.exec("PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL; PRAGMA synchronous = FULL; PRAGMA foreign_keys = ON");
  db.exec(`
    CREATE TABLE IF NOT EXISTS things(id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, every INTEGER);
    CREATE TABLE IF NOT EXISTS beats(id INTEGER PRIMARY KEY AUTOINCREMENT, thing_id INTEGER NOT NULL REFERENCES things(id) ON DELETE CASCADE, at INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '');
    CREATE INDEX IF NOT EXISTS beats_by_thing ON beats(thing_id, at);
    CREATE TABLE IF NOT EXISTS settings(name TEXT PRIMARY KEY, value TEXT NOT NULL);
  `);
  const q = {
    things: db.prepare("SELECT id, slug, name, every FROM things ORDER BY id"),
    beats: db.prepare("SELECT id, thing_id, at, note FROM beats ORDER BY thing_id, at, id"),
    thing: db.prepare("SELECT id, slug, name, every FROM things WHERE slug = ?"),
    beatsOf: db.prepare("SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? ORDER BY at, id"),
    add: db.prepare("INSERT INTO things(slug, name, every) VALUES(?, ?, ?) RETURNING id, slug, name, every"),
    edit: db.prepare("UPDATE things SET name = ?, every = ? WHERE id = ?"),
    remove: db.prepare("DELETE FROM things WHERE id = ?"),
    beat: db.prepare("INSERT INTO beats(thing_id, at, note) VALUES(?, ?, ?) RETURNING id, thing_id, at, note"),
    recent: db.prepare("SELECT id, thing_id, at, note FROM beats WHERE thing_id = ? AND at > ? AND at <= ? ORDER BY at DESC LIMIT 1"),
    note: db.prepare("UPDATE beats SET note = ? WHERE id = ? RETURNING id, thing_id, at, note"),
    owner: db.prepare("SELECT t.slug, t.name FROM beats b JOIN things t ON t.id = b.thing_id WHERE b.id = ?"),
    unbeat: db.prepare("DELETE FROM beats WHERE id = ?"),
    key: db.prepare("SELECT value FROM settings WHERE name = ?"),
    setKey: db.prepare("INSERT INTO settings(name, value) VALUES(?, ?)"),
    resetKeys: db.prepare("DELETE FROM settings WHERE name IN ('session', 'api', 'calendar')"),
    ping: db.prepare("SELECT 1"),
  };

  const store = {
    all() {
      const records = q.things.all().map((thing) => ({ thing, beats: [] }));
      // Both lists are in thing order, so one pass pairs them up.
      let i = 0;
      for (const beat of q.beats.all()) {
        while (i < records.length && records[i].thing.id < beat.thing_id) i++;
        if (i < records.length && records[i].thing.id === beat.thing_id) records[i].beats.push(beat);
      }
      return records;
    },
    find(slug) {
      const thing = q.thing.get(slug);
      return thing && { thing, beats: q.beatsOf.all(thing.id) };
    },
    add(name, every) {
      const base = slugify(name);
      let slug = base;
      for (let n = 2; q.thing.get(slug); n++) slug = `${base}-${n}`;
      return q.add.get(slug, name, every);
    },
    edit: (id, name, every) => q.edit.run(name, every, id),
    remove: (id) => q.remove.run(id),
    beat: (thingId, at, note) => q.beat.get(thingId, at, note),
    /** Records "just now". A repeat within a minute counts once; a late note joins its beat. */
    beatNow(thingId, now, note) {
      const b = q.recent.get(thingId, now - 60, now);
      if (b && (!note || !b.note || b.note === note)) return note ? q.note.get(note, b.id) : b;
      return store.beat(thingId, now, note);
    },
    owner: (beatId) => q.owner.get(beatId),
    unbeat(id) {
      const owner = q.owner.get(id);
      q.unbeat.run(id);
      return owner?.slug;
    },
    key(name) {
      const row = q.key.get(name);
      if (row) return row.value;
      const fresh = randomBytes(24).toString("hex");
      q.setKey.run(name, fresh);
      return fresh;
    },
    resetKeys: () => q.resetKeys.run(),
    ping: () => q.ping.get(),
    close: () => db.close(),
  };
  return store;
}
