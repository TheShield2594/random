// Conversions between Unix seconds and the user's local calendar, and the words for them.
const WEEK = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTH = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** Seconds to add to UTC in `zone`. Intl is slow, so each quarter hour is only asked about once. */
export function zoneOffset(zone) {
  if (zone === "UTC") return () => 0;
  const format = new Intl.DateTimeFormat("en-US", {
    timeZone: zone, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric",
    hour: "numeric", minute: "numeric", second: "numeric",
  });
  const seen = new Map();
  return (at) => {
    const slot = Math.floor(at / 900);
    let offset = seen.get(slot);
    if (offset === undefined) {
      const p = {};
      for (const { type, value } of format.formatToParts(slot * 900_000)) p[type] = Number(value);
      offset = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) / 1000 - slot * 900;
      seen.set(slot, offset);
    }
    return offset;
  };
}

export const dayOf = (at, offset) => Math.floor((at + offset(at)) / 86_400);

/** Noon on a local day, as Unix seconds. */
export function noon(day, offset) {
  const local = day * 86_400 + 43_200;
  return local - offset(local);
}

export const iso = (day) => new Date(day * 86_400_000).toISOString().slice(0, 10);

/** Reads the `YYYY-MM-DD` a date input sends. */
export function parseDay(text) {
  if (!/^\d{4}-\d\d-\d\d$/.test(text)) return null;
  const ms = Date.parse(`${text}T00:00:00Z`);
  if (Number.isNaN(ms)) return null;
  const day = ms / 86_400_000;
  return iso(day) === text ? day : null;
}

export function long(day) {
  const d = new Date(day * 86_400_000);
  return `${WEEK[d.getUTCDay()]} ${d.getUTCDate()} ${MONTH[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

export function span(n) {
  if (n === 1) return "1 day";
  if (n < 60) return `${n} days`;
  if (n < 730) return `${Math.trunc((n + 15) / 30)} months`;
  return `${Math.trunc((n + 182) / 365)} years`;
}

export const ago = (n) => (n <= 0 ? "today" : n === 1 ? "yesterday" : `${span(n)} ago`);
export const every = (n) => (n === 1 ? "every day" : n === 7 ? "every week" : `every ${span(n)}`);
