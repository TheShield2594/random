package main

import (
	"fmt"
	"strings"
	"time"
)

// The pages. Text that came from a person only reaches HTML through esc.

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func esc(s string) string { return escaper.Replace(s) }

type card struct {
	record
	days    []int
	reading reading
}

func newCard(r record, zone *time.Location, today int) card {
	days := make([]int, len(r.beats))
	for i, b := range r.beats {
		days[i] = dayOf(b.at, zone)
	}
	return card{r, days, readRhythm(days, r.thing.every, today)}
}

// justDone is the beat a page offers to undo.
type justDone struct {
	id   int64
	name string
}

func page(title string, nav bool, body func(*strings.Builder)) string {
	var out strings.Builder
	fmt.Fprintf(&out, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><link rel="stylesheet" href="/style.css"><link rel="icon" href="/icon.svg" type="image/svg+xml"><link rel="manifest" href="/manifest.webmanifest"></head><body>`, esc(title))
	if nav {
		out.WriteString(`<header class="top"><a class="brand" href="/">Pulse</a><nav><a href="/settings">Settings</a></nav></header>`)
	}
	out.WriteString("<main>")
	body(&out)
	out.WriteString("</main></body></html>")
	return out.String()
}

func writeWhen(out *strings.Builder, c card) {
	since := "never yet"
	if c.reading.since != nil {
		since = ago(*c.reading.since)
	}
	fmt.Fprintf(out, `<p class="when"><b>%s</b>`, since)
	switch {
	case c.reading.every != nil && c.thing.every != nil:
		out.WriteString(", aiming for " + everyDays(*c.reading.every))
	case c.reading.every != nil:
		out.WriteString(", usually " + everyDays(*c.reading.every))
	default:
		seen := len(gaps(c.days))
		if len(c.days) > 0 {
			seen++
		}
		if left := 3 - min(2, seen); left == 1 {
			out.WriteString(", once more to learn the rhythm")
		} else {
			fmt.Fprintf(out, ", %d more times to learn the rhythm", left)
		}
	}
	out.WriteString("</p>")
}

func writeStrip(out *strings.Builder, c card, today int) {
	out.WriteString(`<div class="strip">`)
	writeTrace(out, c.days, c.reading.due, today)
	out.WriteString("</div>")
}

func writeNotice(out *strings.Builder, done *justDone, back string) {
	if done != nil {
		fmt.Fprintf(out, `<div class="notice" role="status"><span>Recorded: %s</span><form method="post" action="/beats/%d/delete"><input type="hidden" name="back" value="%s"><button class="plain">Undo</button></form></div>`, esc(done.name), done.id, back)
	}
}

func writeGroup(out *strings.Builder, title, state string, cards []card, today int) {
	count := 0
	for _, c := range cards {
		if c.reading.state == state {
			count++
		}
	}
	if count == 0 {
		return
	}
	fmt.Fprintf(out, `<h2>%s <span>%d</span></h2><ul class="things">`, title, count)
	for _, c := range cards {
		if c.reading.state != state {
			continue
		}
		name := esc(c.thing.name)
		fmt.Fprintf(out, `<li class="thing %s"><div class="what"><a class="name" href="/t/%s">%s</a>`, state, c.thing.slug, name)
		writeWhen(out, c)
		out.WriteString("</div>")
		writeStrip(out, c, today)
		fmt.Fprintf(out, `<form method="post" action="/t/%s/beat"><input type="hidden" name="back" value="home"><button aria-label="Did it: %s">Did it</button></form></li>`, c.thing.slug, name)
	}
	out.WriteString("</ul>")
}

func writeThingFields(out *strings.Builder, name string, every *int) {
	out.WriteString(`<label class="wide">What is it?<input name="name" required maxlength="80" autocomplete="off" placeholder="Change the furnace filter"`)
	if name != "" {
		fmt.Fprintf(out, ` value="%s"`, esc(name))
	}
	out.WriteString(`></label><label>Every how many days? <small>optional</small><input name="every" type="number" inputmode="numeric" min="1" max="3650" placeholder="Learn it"`)
	if every != nil {
		fmt.Fprintf(out, ` value="%d"`, *every)
	}
	out.WriteString("></label>")
}

func homePage(cards []card, done *justDone, today int) string {
	return page("Pulse", true, func(out *strings.Builder) {
		writeNotice(out, done, "home")
		open := ""
		if len(cards) == 0 {
			open = " open"
			out.WriteString("<h1>When did I last…?</h1><p>Add something you do now and then but never on a schedule. Tap <b>Did it</b> whenever you do it. After three different days Pulse knows your usual rhythm and tells you when you've slipped.</p>")
		}
		writeGroup(out, "Overdue", "overdue", cards, today)
		writeGroup(out, "Due about now", "soon", cards, today)
		writeGroup(out, "On rhythm", "steady", cards, today)
		writeGroup(out, "Still learning", "learning", cards, today)
		fmt.Fprintf(out, `<details%s><summary>Add a thing</summary><form class="fields" method="post" action="/things">`, open)
		writeThingFields(out, "", nil)
		fmt.Fprintf(out, `<label>Last done <small>optional</small><input name="on" type="date" max="%s"></label><button>Add</button></form></details>`, iso(today))
	})
}

func thingPage(c card, done *justDone, today int) string {
	slug, now := c.thing.slug, iso(today)
	return page(c.thing.name, true, func(out *strings.Builder) {
		writeNotice(out, done, slug)
		fmt.Fprintf(out, `<div class="big %s"><h1>%s</h1>`, c.reading.state, esc(c.thing.name))
		writeWhen(out, c)
		if due := c.reading.due; due != nil && *due >= today {
			fmt.Fprintf(out, `<p class="when">Next expected %s</p>`, long(*due))
		}
		writeStrip(out, c, today)
		fmt.Fprintf(out, `</div><form class="fields" method="post" action="/t/%s/beat"><label>When<input name="on" type="date" required value="%s" max="%s"></label><label>Note <small>optional</small><input name="note" maxlength="280" autocomplete="off"></label><button>Did it</button></form>`, slug, now, now)
		if len(c.days) > 0 {
			fmt.Fprintf(out, `<h2>History <span>%d</span></h2><table><thead><tr><th>Day</th><th>Gap</th><th>Note</th><th></th></tr></thead><tbody>`, len(c.days))
			for i := len(c.days) - 1; i >= 0; i-- {
				day, gap := long(c.days[i]), ""
				if i > 0 {
					if gap = "same day"; c.days[i] != c.days[i-1] {
						gap = span(c.days[i] - c.days[i-1])
					}
				}
				fmt.Fprintf(out, `<tr><td>%s</td><td>%s</td><td class="note">%s</td><td><form method="post" action="/beats/%d/delete"><input type="hidden" name="back" value="%s"><button class="plain" aria-label="Remove %s">Remove</button></form></td></tr>`, day, gap, esc(c.beats[i].note), c.beats[i].id, slug, day)
			}
			out.WriteString("</tbody></table>")
		}
		fmt.Fprintf(out, `<details><summary>Edit</summary><form class="fields" method="post" action="/t/%s/edit">`, slug)
		writeThingFields(out, c.thing.name, c.thing.every)
		fmt.Fprintf(out, `<button>Save</button></form></details><details><summary>Delete</summary><form method="post" action="/t/%s/delete"><p>This deletes the thing and its whole history. It can't be undone.</p><button class="danger">Delete for good</button></form></details>`, slug)
	})
}

func settingsPage(origin, apiKey, calendarKey string, hasPassword bool) string {
	return page("Settings · Pulse", true, func(out *strings.Builder) {
		calendar := esc(origin + "/calendar.ics?key=" + calendarKey)
		curl := esc("curl -X POST -H 'Authorization: Bearer " + apiKey + "' \\\n  " + origin + "/api/things/furnace-filter/beat")
		fmt.Fprintf(out, `<h1>Settings</h1><h2>Calendar</h2><p>Subscribe to this address in any calendar app to see what's due. Anyone with the address can read it.</p><pre>%s</pre><h2>Shortcuts and scripts</h2><p>Record something from a phone shortcut, a smart button or a script. Swap in the last part of the thing's address.</p><pre>%s</pre><p>The same key reads everything as JSON from <code>/api/things</code>.</p><h2>Your data</h2><p><a href="/export.json" download="pulse.json">Download everything as JSON</a></p><h2>Access</h2><form method="post" action="/settings/reset"><p>Make new keys and sign out every device. Calendars and scripts using the old keys stop working.</p><button class="danger">Reset keys</button></form>`, calendar, curl)
		if hasPassword {
			out.WriteString(`<form method="post" action="/logout"><p></p><button class="quiet">Sign out</button></form>`)
		}
	})
}

func loginPage(to, wrong string) string {
	return page("Sign in · Pulse", false, func(out *strings.Builder) {
		out.WriteString(`<div class="login"><h1>Pulse</h1>`)
		if wrong != "" {
			fmt.Fprintf(out, `<div class="notice bad" role="alert">%s</div>`, esc(wrong))
		}
		fmt.Fprintf(out, `<form method="post" action="/login"><input type="hidden" name="to" value="%s"><label>Password<input name="password" type="password" required autofocus autocomplete="current-password"></label><button>Sign in</button></form></div>`, esc(to))
	})
}

func problemPage(title, detail string) string {
	return page(title, true, func(out *strings.Builder) {
		fmt.Fprintf(out, `<h1>%s</h1><p>%s</p><p><a href="/">Back to everything</a></p>`, esc(title), esc(detail))
	})
}
