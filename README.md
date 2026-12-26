# acta

A small HTTP service that turns posted entries into Atom feeds. A script, a cron job or a CI step posts a title and some HTML; a feed reader subscribes to the feed and shows it next to everything else.

It is for reports that have no channel of their own: a weekly capacity summary, the result of a backup, anything a machine produces that a person reads once.

## API

**Post an entry.** Needs the token.

```sh
curl -H "Authorization: Bearer $ACTA_TOKEN" \
  -d '{"id": "2026-w52", "title": "Capacity, week 52", "content": "<p>Nothing to change.</p>"}' \
  http://acta:8080/feeds/capacity/entries
```

| Field | Required | Meaning |
|---|---|---|
| `title` | yes | Entry title |
| `content` | yes | Entry body, HTML |
| `id` | no | `[A-Za-z0-9._-]`, up to 128. Posting the same `id` again replaces the entry and keeps its publication time, so a retried job does not show up twice. Random when omitted |
| `url` | no | Where the entry links to. Without it the entry links to a page acta serves itself |

The feed is created by its first entry; its name is `[a-z0-9-]`, up to 63. The answer is `201` for a new entry and `200` for a replaced one, with the stored entry as JSON.

**Read a feed.** No token: `GET /feeds/{feed}.atom`. Whoever can reach the listener can read every feed, so keep it on a network where that is fine.

`GET /feeds/{feed}/entries/{id}` is the entry as a page, `GET /healthz` answers `204`.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `ACTA_TOKEN` | required | Bearer token for posting |
| `ACTA_DATA_DIR` | `/data` | Directory for the feeds, one JSON file each |
| `ACTA_LISTEN` | `:8080` | Listen address |
| `ACTA_KEEP` | `50` | Entries kept per feed; older ones are dropped |
| `ACTA_BASE_URL` | the request's `Host` | Address readers use, for the links inside a feed |

The image is `ghcr.io/sanchpet/acta`, distroless, user `65532`. Mount a volume at `/data`: without one the feeds are gone with the container. One replica only, the files are not shared between processes.

Exit code `2` means bad configuration, `1` a failure while serving.

## Development

Tools come from [mise](https://mise.jdx.dev): `mise run ci` runs the linter, the tests and the build.
