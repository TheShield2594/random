// The iCalendar feed (RFC 5545).
import { ago, iso } from "./days.js";

const LINE = 73;

/** Escapes text and folds it into lines of at most 75 bytes, never inside a character. */
function line(name, value) {
  const whole = `${name}:${value.replace(/[\\;,]/g, "\\$&").replace(/[\x00-\x1f]/g, " ")}`;
  let out = "", size = 0;
  for (const c of whole) {
    const n = Buffer.byteLength(c);
    if (size + n > LINE) {
      out += "\r\n ";
      size = 0;
    }
    out += c;
    size += n;
  }
  return `${out}\r\n`;
}

const compact = (day) => iso(day).replaceAll("-", "");

export function feed(cards, today) {
  let out = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//pulse//pulse//EN\r\nX-WR-CALNAME:Pulse\r\nREFRESH-INTERVAL;VALUE=DURATION:PT6H\r\nX-PUBLISHED-TTL:PT6H\r\n";
  for (const { thing, reading } of cards) {
    if (reading.due === null) continue;
    const day = Math.max(reading.due, today);
    out += `BEGIN:VEVENT\r\nUID:thing-${thing.id}@pulse\r\nDTSTAMP:${compact(today)}T000000Z\r\n`;
    out += `DTSTART;VALUE=DATE:${compact(day)}\r\nDTEND;VALUE=DATE:${compact(day + 1)}\r\n`;
    out += line("SUMMARY", thing.name) + line("DESCRIPTION", `Last done ${ago(reading.since)}`);
    out += "TRANSP:TRANSPARENT\r\nEND:VEVENT\r\n";
  }
  return `${out}END:VCALENDAR\r\n`;
}
