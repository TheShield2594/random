# Pulse

*When did I last change the furnace filter?*

Pulse is for the things you do now and then but never put on a schedule: water the fig, call Grandma, descale the coffee machine. Tap **Did it** when you do one. After three different days Pulse knows your usual rhythm, draws it as a heartbeat, and flags it when you've slipped.

![Pulse listing eight chores, each with a heartbeat trace. The furnace filter is overdue and its line has gone flat and red.](docs/pulse.png)

It's one 6 MB program and one SQLite file, written in [Blood](https://github.com/anomalyco/blood). The pages use no JavaScript and load nothing from other sites.

## Run it

With Docker:

```sh
cd pulse
printf 'PULSE_PASSWORD=pick-something-long\nTZ=America/New_York\n' > .env
docker compose up -d
```

Then open <http://localhost:4747>. On a phone, use "Add to Home Screen".

Without Docker, install Blood 0.0.19 and Clang 16 or newer, then:

```sh
blood pkg fetch
blood build -o pulse.bin
./pulse.bin
```

| Variable | Default | Meaning |
|---|---|---|
| `PULSE_PASSWORD` | none | Password for the pages, 8 characters or more |
| `PULSE_HOST` | `127.0.0.1` | IPv4 address to listen on. The Docker image uses `0.0.0.0` |
| `PULSE_PORT` | `4747` | Port to listen on |
| `PULSE_DB` | `pulse.db` | Database file. The Docker image uses `/data/pulse.db` |
| `PULSE_OPEN` | none | `1` lets other machines in without a password |
| `TZ` | `UTC` | Your time zone, which decides when a day starts |

Pulse won't listen beyond your own machine without a password unless you set `PULSE_OPEN=1`.

**Put it behind HTTPS before exposing it to the internet.** Pulse speaks plain HTTP, so use Caddy, nginx, Tailscale or similar in front, and have the proxy send `X-Forwarded-Proto: https` (Caddy does this by itself).

## How it decides

- Pulse counts whole days, so doing something twice in a day is one beat.
- Your rhythm is the median of the last eight gaps. One long holiday doesn't change it.
- A learned rhythm gets a quarter of itself as slack before it's overdue. If you set the number of days yourself, there's no slack.

## Connect it

**Settings** shows your personal addresses and keys for these:

- **Calendar:** subscribe to `/calendar.ics?key=…` to see what's due in any calendar app.
- **Shortcuts, buttons, scripts:** `POST /api/things/<name>/beat` records something. `GET /api/things` lists everything as JSON. Both take `Authorization: Bearer <key>`.
- **NFC tags:** write a thing's page address, such as `/t/furnace-filter`, to a tag and stick it on the furnace.

Renaming a thing doesn't change its address.

## Back it up

Blood calls itself early pre-alpha, and so is the SQLite engine it brings. Keep backups. Either download the JSON from **Settings**, or stop Pulse and copy the database file. Any SQLite tool can read it. There's no JSON import yet.

## Work on it

```sh
blood test
blood check
blood lint
```

| File | What's in it |
|---|---|
| `rhythm.blood` | Learning a rhythm and deciding what's overdue |
| `store.blood` | The database |
| `trace.blood` | The heartbeat drawing |
| `views.blood`, `assets.blood` | Pages, styles and icon |
| `calendar.blood` | The calendar feed |
| `app.blood` | Routes, sign-in and the JSON endpoints |
| `main.blood` | Settings and startup |
