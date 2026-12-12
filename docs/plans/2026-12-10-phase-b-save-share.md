# Phase B: save and share

Spec: `docs/specs/2026-12-08-yoububl-rebuild-design.md`, sections Sharing and Phases (3.B). This file fixes the contract between the API and the web app for this phase. Boards, Funnies submissions, likes and the moderator queue are later phases.

## Data (`api/internal/migrations/sql/00005_sharing.sql`)

- `memes`: add `featured_at timestamptz`, `parent_id uuid REFERENCES memes(id) ON DELETE SET NULL`, `hidden_reason text`, `idempotency_key uuid`, unique `(author_id, idempotency_key)`. Index for Funnies: `(featured_at DESC, id DESC) WHERE status = 'published' AND featured_at IS NOT NULL`. Index `(author_id, created_at DESC, id DESC)`.
- System user: `issuer = 'yoububl'`, `subject = 'system'`, handle `yoububl`. No token issuer is ever `yoububl`, so no one signs in as it. Backfill: seed memes get `author_id` = system user and `featured_at = published_at`.
- `reports`: `id`, `meme_id` (cascade), `reporter_id` (users, cascade), `reason` in (`hateful`, `sexual`, `harassment`, `spam`, `other`), `note text` (at most 500 characters, required for `other`), `weight int` (1, or 3 for a moderator or admin), `status` in (`open`, `closed`), `created_at`, `resolved_at`, `resolver_id` (users, set null). Unique `(meme_id, reporter_id)`.

## Rules

- Funnies (`order=new`, `order=mix`) lists memes with `featured_at` set, status `published`, a stored image and an approved source. New orders by `featured_at`; Mix measures recency from `featured_at`. A re-import of seeds keeps the first `featured_at` and sets the author to the system user.
- A Link meme is any published meme. Anyone with its ID can view it and its image.
- Hidden and removed memes: 404 to everyone but the author. The author sees them in My memes and at `GET /memes/{id}` with `status` and `hidden_reason`. Their image is 404 to everyone.
- Meme images: a versioned request (`?v=`) must name the current version; meme images are `Cache-Control: public, max-age=3600` (not immutable), so a hidden meme stops showing within an hour.
- Image widths: `GET /memes/{id}/image?w=480|960|1200` returns a JPEG (quality 85) scaled to that width (never upscaled), made on first request and stored beside the PNG (`{key}-w{w}.jpg`). Without `w` the PNG is served. The feed and the meme page use `srcset`; Open Graph uses `w=1200`.

## API

All under `/api/v1`. Errors are problem+json; the `code` field names the refusal.

| Operation | Auth | Result |
|---|---|---|
| `POST /memes` | active user | `201` MemeDetail; `200` with the same meme when the idempotency key was used before |
| `GET /memes/{id}` | none | MemeDetail |
| `DELETE /memes/{id}` | author | `204`; `404` for anyone else |
| `POST /memes/{id}/reports` | active user | `204` |
| `GET /me/memes?cursor&limit` | user | `{items: MemeDetail[], next_cursor}` newest first, every status |
| `GET /memes`, `GET /memes/{id}/image` | none | as before, with the rules above |
| `DELETE /me` | user | as before; also deletes the user's reports and their memes' stored images |

`POST /memes` body:

```json
{
  "source_id": "8-char short ID",
  "content": { "version": 2, "areas": [{ "area_id": "uuid", "text": "..." }], "added": [] },
  "parent_id": "8-char short ID, optional",
  "idempotency_key": "uuid"
}
```

Save validation, in order, each a `422` with `code` unless noted:

1. Source exists and is approved (`404` otherwise).
2. `content.version` is 1 or 2 (`bad_version`).
3. The area IDs are exactly the source's areas, each once (`bad_areas`).
4. Each text is at most 2000 characters (`text_too_long`).
5. Added bubbles pass the renderer's validation (`bad_added`).
6. At least one text is not blank, or there is at least one added bubble (`empty`).
7. `parent_id`, when set, is a meme the user may view (`bad_parent`).
8. Quota: 200 saves per user per rolling 24 hours, counted in the insert's transaction (`429`, `code: save_quota`).
9. One save in flight per user (`429`, `code: save_in_flight`). A server-wide render budget of 2 concurrent renders; past it, `503` with `Retry-After: 2` (`code: busy`).
10. The server renders with `render.Render` (spec `SourceID` = the source's short ID, as the builder passes it). Any area or added bubble with `overflow` refuses the save (`text_overflow`, with `area` = the 0-based index in the render's areas list: source areas first, then added). A failed render stores nothing.

The image is stored at `renders/memes/{author uuid}/{content sha256 first 16 hex}-{render.Version}.png`. The prepared panel (`render.Prepare`) is cached per source short ID and renderer version in a small in-process LRU.

MemeDetail = MemeView plus:

```json
{
  "content": { "version": 2, "areas": [...], "added": [...] },
  "author": { "handle": "string or null" },
  "parent_id": "short ID or null",
  "featured": true,
  "mine": false,
  "status": "published | hidden | removed",
  "hidden_reason": "string or null, only when mine",
  "created_at": "RFC 3339"
}
```

Report body: `{ "reason": "hateful|sexual|harassment|spam|other", "note": "optional, required for other, at most 500" }`. Refusals: `403 account_too_new` (account younger than 24 hours), `409 already_reported`, `422 own_meme`, `422 note_required`, `404` for a meme the reporter cannot view. In the insert's transaction: when the sum of `weight` over open reports reaches 3, the meme becomes `hidden` with `hidden_reason = 'reports'`.

## Share page `GET /m/{id}`

Served by the API (the routes already send `/m/*` to it). The API fetches the SPA's `index.html` from `YOUBUBL_WEB_ORIGIN` (in cluster `http://web:8080`), caches it for 60 seconds, and inserts before `</head>`, escaped with `html/template`:

- `<title>`, `description` (the meme's text, first 200 characters, or the panel credit), `og:type=website`, `og:title`, `og:description`, `og:url`, `og:image` (absolute, `YOUBUBL_PUBLIC_URL` + image path with `w=1200`), `og:image:width`, `og:image:height`, `og:image:alt`, `twitter:card=summary_large_image`.
- `<meta name="robots" content="noindex">` unless the meme is featured.
- An unknown, hidden or removed meme: the same HTML with status 404, a generic title and `noindex`.
- `Cache-Control: public, max-age=300`.

The SPA then renders its `/m/:id` route.

## Web

- Builder: a **Save and share** button beside Download. Signed out: the draft (texts, added bubbles, parent) goes to `sessionStorage` under `yoububl:draft:{sourceId}` and the button starts sign-in that returns to the builder; on return the draft is restored and removed. The idempotency key is a `crypto.randomUUID()` made per draft state (a new one after any edit). Errors show inline: overflow names the bubble and focuses its field; quota, in flight, and busy give a short sentence; busy retries once after `Retry-After`.
- After a save: navigate to `/m/{id}`, with the share sheet open: **Share** (Web Share API with title and URL, only where `navigator.share` exists), **Copy link** (shows "Copied"), **Download**.
- `/m/:id`: the image (`srcset` of 480/960/1200 and the PNG, width and height set, eager and `fetchpriority="high"`), the panel credit and source link, "by @handle", the share actions, **Remix** (to `/make/{source}?from={id}`), **Report** for a signed-in viewer who is not the author (an inline form, not a modal: reason radios, note, submit; shows each refusal in plain words), **Delete** for the author with an inline confirm. Not found shows the NotFound page.
- Builder with `?from={id}`: loads the meme, fills its texts and added bubbles, and saves with `parent_id`.
- Funnies cards link to `/m/{id}` and use `srcset`; the first row loads eagerly.
- My memes at `/account/memes` (sign-in required), linked from the account menu: newest first, infinite scroll, status and reason for hidden or removed memes, Delete with an inline confirm.

## Tests

- Go: table tests for every validation step and refusal; testcontainers for the repo (quota under concurrency, idempotency, auto-hide at weight 3, a moderator report hiding at once, a second report refused, reports from a 23-hour-old account refused using the repo clock, cascade on account deletion, Funnies filter, seed re-import keeping `featured_at`); handler tests for the share page HTML (escaping, noindex, 404) and image cache headers and widths.
- Web: vitest for the draft store, the share sheet, the report form, the meme page states, My memes.
- Playwright on desktop and phone: save signed in and land on the share page; copy link; open the link signed out in a new context and see the meme; the share page HTML carries the Open Graph tags (request the raw HTML); Remix fills the builder; save signed out keeps the draft through sign-in; delete from the meme page and from My memes; report refused for a new account; overflow refusal names the bubble; a deleted meme's link shows not found.
