package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// foldAt keeps each line, with its line ending, inside the 75 bytes RFC 5545 allows.
const foldAt = 73

// writeLine escapes text and folds it, never inside a character.
func writeLine(out *strings.Builder, name, value string) {
	size := 0
	put := func(s string) {
		for _, c := range s {
			n := utf8.RuneLen(c)
			if size+n > foldAt {
				out.WriteString("\r\n ")
				size = 0
			}
			out.WriteRune(c)
			size += n
		}
	}
	put(name + ":")
	for _, c := range value {
		switch {
		case c == '\\' || c == ';' || c == ',':
			put(`\` + string(c))
		case c < ' ':
			put(" ")
		default:
			put(string(c))
		}
	}
	out.WriteString("\r\n")
}

func feed(cards []card, today int) string {
	compact := func(day int) string { return date(day).Format("20060102") }
	var out strings.Builder
	out.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//pulse//pulse//EN\r\nX-WR-CALNAME:Pulse\r\nREFRESH-INTERVAL;VALUE=DURATION:PT6H\r\nX-PUBLISHED-TTL:PT6H\r\n")
	for _, c := range cards {
		if c.reading.due == nil {
			continue
		}
		day := max(*c.reading.due, today)
		fmt.Fprintf(&out, "BEGIN:VEVENT\r\nUID:thing-%d@pulse\r\nDTSTAMP:%sT000000Z\r\n", c.thing.id, compact(today))
		fmt.Fprintf(&out, "DTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\n", compact(day), compact(day+1))
		writeLine(&out, "SUMMARY", c.thing.name)
		writeLine(&out, "DESCRIPTION", "Last done "+ago(*c.reading.since))
		out.WriteString("TRANSP:TRANSPARENT\r\nEND:VEVENT\r\n")
	}
	out.WriteString("END:VCALENDAR\r\n")
	return out.String()
}
