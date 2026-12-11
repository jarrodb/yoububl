# yoububl rebuild

Design canvas: https://claude.ai/artifact/5xi9gsTgwshK43Nab5XaXW (brand, wordmark construction, tail options, builder, funnies, upload).

## Goal and constraints

yoububl turns real comic panels into captioned memes. Someone uploads a panel, marks its speech bubbles, and the app clears the original lettering. Anyone signed in can then type new lines into the bubbles. Finished memes appear in a feed called Funnies.

- Rebuild in place. The 2011 Tornado and MongoDB app is preserved at the `legacy-2011` tag and the `legacy` branch.
- Follow pryr's stack and deployment (`~/.local/me/pryr`, `docs/deploy.md` there): Go API, Vite and React web, CloudNativePG, Auth0, OpenTofu for AWS and Cloudflare, images and chart on GHCR, a wrapper repo for Argo CD, kind and Tilt locally.
- Sign-in is required to save, share, post, like, and report. Viewing, the builder, and Download are open. Auth0 with passwordless email, Google, and Apple, as in pryr.
- Audience is adults. The interface uses familiar controls only: a top bar, a segmented control, a format toolbar, plain forms. Nothing novel.
- Clearing and text fitting are deterministic: the same image and the same inputs give the same pixels on every run, in the browser and on the server.

## Product loop

```mermaid
flowchart LR
  U[Upload panel] --> N[Normalize] --> M[Mark areas]
  M --> C[Clear lettering]
  C --> R[Credit and rights]
  R --> Q{Moderator}
  Q -- approve --> T[Blank panel public]
  Q -- reject --> X[Owner notified]
  T --> B[Builder: type into areas]
  B --> P[Post]
  P --> F[Funnies]
  F --> RX[Remix] --> B
```

Screens: Funnies (New and Top), Make (the builder), Upload. The top bar holds the wordmark, those three, and the account.

## Brand

- Wordmark: `yoububl` in Geist Bold 1.3.1, outlined to one SVG. The o is a speech bubble in blue `#006ce2`; letters are `#0d0d0f`.
- The bubble's geometry comes from Geist Bold's glyph data (1000 units per em):

| Rule | Source | Bubble |
|---|---|---|
| Height | x-height 536; flat shapes do not overshoot | 0 to 536 |
| Width | o ink 544 minus 12 overshoot per side | 520 |
| Top and bottom stroke | o stroke at center, 115 | 115 |
| Side stroke | 115 plus 8.7% optical correction | 125 |
| Spacing | o advance 622, bearings 39 and 39, kerning y-o -27, o-u -12 | unchanged |
| Corners | free parameter, 0.30 of height | outer 160.8, inner concentric 35.8 by 45.8 |
| Tail | solid; base one side stroke; tip on the y descender (-150); left edge vertical from where the bottom-left corner ends | |

- Copying the o's 154.5 side strokes gave a 211 by 306 counter that read as a phone. The single stroke with optical correction gives 270 by 306.
- The generator lives in `brand/` (`npm ci && npm run build`): it measures the font, applies the rules, and writes `wordmark.svg`, `icon.svg`, `construction.svg`, and `metrics.json`. `RF` sets the corner value and `TAIL` the tail; changing either, or the font, means rerunning it. `npm run icons` writes the favicon and app icons into `web/public` from `icon.svg`.
- App icon: the bubble in white on blue. Favicon: the blue bubble.
- Interface type is the system stack. Bubble lettering is set per area (see Lettering).

## Coordinates

Every area is stored relative to its source image: x and y from 0 to 1, origin top left, y down, the same orientation as image pixels and CSS. Coordinates refer to the canonical image: the upload after EXIF orientation is applied and color is converted to sRGB. Areas are marked only after that image exists. The source image's intrinsic width and height are stored beside it, and all rendering happens at intrinsic resolution. The 2011 app stored pixel rectangles (`x1,y1,x2,y2`), which broke at any display size; this replaces them.

An area holds:

| Field | Meaning |
|---|---|
| `kind` | `speech`, `thought`, `caption`, or `free` |
| `outline` | polygon, normalized points, simplified to 0.5 px at intrinsic size |
| `text_box` | the largest axis-aligned rectangle inside `outline`, normalized; places the editor overlay, not used for fitting |
| `seed` | the normalized point the uploader clicked, or null for a drawn area |
| `tolerance` | color distance used by the fill (OKLab delta E), stored so the fill replays |
| `paper` | the area's paper color, sRGB |
| `ink` | the original lettering's color, sRGB |
| `order` | reading order within the panel |
| `id` | stable identifier; meme content references areas by it |

Polygons are validated on save: no self-intersection, at most 512 points, inside the image, at least 2% of the image's shorter side in each dimension. Overlapping areas are allowed and clear in `order`.

## Clearing

The uploader clicks inside a bubble. The fill:

1. Flood fills from the seed over pixels within `tolerance` of the seed color in OKLab, giving the bubble interior with holes where letters are.
2. Fills the holes, then dilates by up to 2 px at intrinsic size to catch anti-aliased letter edges, clamped so it never crosses pixels darker than the outline threshold.
3. Traces the result into `outline`.
4. Samples `paper` as the median of interior pixels that were not letters, and `ink` as the median of the hole pixels.
5. Paints the interior with paper texture, not a flat color: tiles taken from the clean interior, chosen and mirrored by a pseudo-random sequence seeded from the source ID and area order. Clean modern art with a flat interior gets a flat fill.

Found in phase 0:

- Tolerance can be automatic. The fill runs at increasing tolerances; the cleared area grows, settles at the balloon, then jumps when it escapes into the art. The last tolerance before the jump is stored.
- A fill that escapes retries with everything outside tolerance thickened by 2 px, so breaks in hand-drawn outlines narrower than 5 px hold it. Only used after an escape: in dense lettering the thickening also seals the lanes between lines.
- An area whose fill or final mask touches the image edge, covers over a quarter of the image, or is under 64 px is a failure: it is flagged and never painted.
- Ink is the 15th percentile of letter pixels, past their soft edges, not the median.

Drawn areas (`seed` null) skip steps 1 and 2: the polygon the uploader drew is the outline, and lettering pixels are those inside it farther than `tolerance` from the polygon's median color. Steps 4 and 5 then run as for filled areas.

Limits for the first release: speech bubbles, thought balloons, and caption boxes with fairly flat interiors. Text drawn into the art (sound effects, signs) needs generative fill, which is not deterministic, and is out. An area whose fill leaks to the panel edge, or whose text box is under a minimum size, is flagged at upload and the uploader draws it instead.

## Lettering and fit

- Comic conventions: capitals by default, tight leading, every line centered on one axis through the balloon, lines widest in the middle so the text block follows the bubble.
- Every area in a panel is set at one size, the smallest that fits all of them, as lettering on a page is one size. The text block may move up or down from the balloon's centroid to a wider part, at a cost that keeps it near the center.
- Lines reserve the words' real ink extent above and below the baseline, at least the cap height.
- Alignment defaults to centered; the per-area alignment control overrides it. Formatting applies to selected text; font, size mode, and alignment apply to the whole area.
- Line breaking uses the polygon, not the rectangle: at each candidate line's height the available width is the longest chord of the polygon there, inset by a margin. A word wider than every chord is hyphenated by character. Empty areas render as cleared paper. A balanced breaker minimizes raggedness across lines, and a binary search finds the largest size that fits, down to a floor. Fixed-size mode keeps the chosen size and reports overflow; a meme with overflow cannot be posted.
- Text renders in the area's `ink` color, blended by multiply onto the cleared paper so texture shows through. When `ink` is lighter than `paper` (light lettering on a dark caption box) the blend is normal. For scanned sources, a blur and grain measured from the paper match the scan's softness. Clean sources get neither.
- Fonts: a shortlist of two or three comic lettering faces whose licenses allow web embedding and server rendering. Choosing them is an open question; the free Google options are weak.

## Rendering

One Go package, `render`, holds clearing, outline tracing, text shaping, line breaking, and compositing. Text shaping uses `github.com/go-text/typesetting` so measurement matches between targets. Fonts and every other asset the renderer reads are embedded in the package at pinned versions. Floating point math is identical on amd64 and WebAssembly but arm64 may fuse multiply-adds, so the server renders on amd64. Each glyph is rasterized in its own small rasterizer so the rasterizer stays on its integer path. A CI test renders fixture panels with both builds and requires identical bytes. It builds two ways:

- WebAssembly, loaded by the web builder for live preview. Clearing runs once per source; typing re-runs only fitting and compositing.
- Native, inside the API, for the stored result.

A meme is data: the source ID, the text and style per area, and the renderer version. The API renders the PNG on first request and stores it in S3, keyed by meme ID and renderer version. Images are served from S3 through the API (see Safety and limits). Remix copies the data into a new draft. `renderer_version` records which build produced the cached image. A renderer change bumps the version, and old memes re-render under the new version on their next request; changes are expected to be small, and the fixture tests show them before release.

## Editor

- One Lexical editor per area, at the same version as pryr's journal writer.
- Allowed: bold, italic, `:emoji:` shortcodes, alignment, font choice from the shortlist, fit or fixed size, undo. No lists or links.
- The format toolbar sits above the panel. Clicking an area focuses its editor in place, as the 2011 app did with its textarea overlay.

## Added bubbles

Added 2026-12-10. As in the 2011 app, a meme can place its own bubbles anywhere on the panel, over original lettering, signs, or captions. They belong to the meme, not the source, so they need no source review. Remix copies them.

| Field | Meaning |
|---|---|
| `kind` | `oval` or `box` (corners rounded at 18% of the shorter half side) |
| `box` | x0, y0, x1, y1, normalized to the image; each side at least 4% of the image's shorter side |
| `tail` | the tail tip, normalized, or absent; balloon style only |
| `style` | `blend` or `balloon` |
| `text` | the text set into it |

- At most 8 per meme. They paint after the source's areas are lettered, in order, so a later bubble covers an earlier one and both cover the original.
- Blend: the shape is painted with the paper sampled from a ring 12 to 32 px outside it (3% of the shorter side). Ring pixels within delta E 14 of the ring's median count as paper; the fill is grain from them over the local paper color, as in Clearing. When the ring's paper pixels still spread (mean delta E over 4) or are under half the ring, the art is busy: the fill is one paper color with grain, and the result flags it so the builder suggests a balloon.
- Balloon: the panel's balloon paper and grain (the clean paper of every cleared area), inside an outline in the panel's ink. The outline's width is the panel's own: the median run of dark pixels outward from the edges of its cleared balloons, 1.5 to 8 px, or 0.4% of the shorter side when the panel has none. The tail is a triangle from a base on the body, 22% of the shorter radius wide, to the tip.
- Shape edges are antialiased by 4 x 4 supersampling. Only square roots are used for geometry, so pixels match on every target.
- Text fits the body inside the outline, with the panel's lettering size cap, ink, and grain.
- Meme content version 2 carries `added`; version 1 has none.

## Sources and rights

- Upload fields: source (publication or strip), circa year, artist or copyright holder, rights (`public_domain`, `creative_commons`, `own_work`, `fair_use`), optional source link, and a confirmation that the uploader may share it.
- The circa year suggests rights: a year at or before the current US public domain cutoff (published 1930 or earlier as of 2026, 1931 from January 1, 2027) defaults to `public_domain`. The uploader can change it.
- Every upload is private until a moderator approves it. `fair_use` uploads are marked for closer review. A rejection carries a reason; the owner can edit and resubmit.
- Status moves `awaiting_upload` to `processing` to `marking` (areas drawn) to `pending` to `approved` or `rejected`. `failed` ends processing errors. The owner can withdraw; a moderator can take down an approved source.
- An approved source and its areas do not change. Editing areas creates a new revision of the source, reviewed again; existing memes keep the revision they were built on.
- Creative Commons uploads name the license (BY, BY-SA; NC and ND are refused, since memes are derivative and the site may carry ads later) and the credit shown under every meme.
- Characters can be trademarked even when a strip is public domain. Moderation and a takedown process cover this; the takedown contact goes on a legal page.
- Seed library: an admin import from public domain collections (Digital Comic Museum, Comic Book Plus) with credit filled in.

## Safety and limits

Uploads:

- JPEG, PNG, or WebP, one frame, at most 20 MB, 40 megapixels, and 8000 px on a side. Dimensions are read from the header before decoding; decoding runs with a memory and time budget.
- The API issues a presigned POST for `incoming/{source_id}` with a 10 minute expiry and a `content-length-range` condition. The client calls a completion endpoint; `work` checks the object, normalizes it, and writes `originals/{source_id}`. A bucket lifecycle rule deletes `incoming/` objects after 24 hours.

Image access:

- Public images (cleared panels of approved sources, published memes) are served at `/api/v1/i/...` with long cache headers and cached by Cloudflare.
- Everything else (originals, unapproved sources, drafts) is served only to the owner and moderators, with `Cache-Control: private, no-store`.
- Hiding or removing anything purges its public URLs from Cloudflare through the API.

Moderation:

- Sources: reviewed before they are public (see Sources and rights).
- Memes (superseded by Sharing for Funnies): published on post, without review. A meme with three open reports is hidden until a moderator resolves them. Moderators can hide or remove a meme, take down a source, and suspend an account. Every moderator action is recorded.
- A source takedown hides the source and every meme built on it, deletes their renders, and purges the cache.
- Suspended users can sign in and read but cannot upload, post, like, or report.

Rate limits per user, as starting values in config: 20 uploads, 200 posts, 1000 likes, and 50 reports per day. Server renders are limited to one in flight per meme, deduplicated by meme ID and renderer version.

Accounts:

- A handle is chosen at first sign-in: 3 to 20 characters, `a-z`, `0-9`, `_`, unique without regard to case, changeable once every 30 days.
- Deleting an account deletes the user's memes, drafts, likes, and reports. Their approved sources stay, credited to the original artist and owned by a system account, because other memes use them.
- Owners are notified of review results in the app (a notifications list in the account menu). No email beyond Auth0's sign-in mail.

Sharing: a meme's link is `yoububl.com/m/{id}`. That path routes to the API, which returns the SPA's HTML with Open Graph and Twitter tags for the meme image and credit. Anyone can view it. Remix asks the viewer to sign in.

## Sharing

Added 2026-12-10. People make memes mostly to send them to someone. Sharing is the default; the public feed is a slower, reviewed lane.

```mermaid
flowchart LR
  B[Builder] -->|Save to link| L[Link meme /m/id]
  B -->|Save to board| BD[Board meme, members only]
  B -->|Download, no account| D[PNG file]
  L -->|Share sheet, copy link| X[Chat, social]
  L -->|Submit to Funnies| Q[Review queue]
  Q -- approve --> F[Funnies]
  Q -- reject --> L
  BD -->|Remix| B
  F -->|Remix| B
```

Lanes:

| Lane | Who sees it | Gate | Limit per user per day |
|---|---|---|---|
| Download | nobody else | none, no account | none |
| Link | anyone with `/m/{id}` | signed in | 200 saves |
| Board | board members | signed in, member | 200 saves (shared with Link) |
| Funnies | everyone | moderator approval, word filter | 3 submissions |

- The builder and Download stay open to everyone. Save, boards, submit, like, and report need sign-in.
- Save renders on the server and returns the short link. The share sheet uses the Web Share API where present, with Copy link and Download beside it.
- `/m/{id}` is served by the API: the SPA's HTML with Open Graph and Twitter tags for the image and credit. Link memes carry `noindex`; Funnies memes do not.
- Boards: a named group with an owner and members. The owner shares an invite link (random token, revocable, optional expiry). Members post memes to the board and remix each other's; a remix links its parent. Members can leave; the owner can remove a member or delete the board. No live co-editing.
- Submit to Funnies: the meme must be a Link meme of the submitter's. The text passes a word filter (slurs, sexual terms; a hit refuses the submission with a reason). It enters the review queue. A moderator approves (the meme appears in Funnies, `featured_at` is set) or rejects with a reason shown to the author. A rejected meme stays a Link meme. Accounts younger than 24 hours cannot submit.
- Funnies lists memes with `featured_at` set and status `published`. Mix keeps its seeded, recency-weighted shuffle, measured from `featured_at`. New orders by `featured_at`. Top ranks by likes within 7 days. Seed memes belong to the system user `yoububl` and are featured at import; a re-import keeps the first `featured_at`.

Rules:

- A meme's lane is set when it is saved: Link, or one board. It never moves between them, so a link already sent cannot become private and a board meme cannot leak by moving. Remix saves a new meme.
- Save validates the content against the source: schema version, the area IDs are exactly the source's areas, at most 2000 characters per area. The server renders it (the same `render` package and version as the builder) and refuses it when the text overflows. One save in flight per user, and a server-wide render budget; a save carries an idempotency key. A failed render stores nothing.
- Images: library panels keep long immutable caching. Link and Funnies meme images are `public, max-age=3600`, so a hidden meme stops showing within an hour in browsers; the API also purges the meme's URLs from Cloudflare on hide or remove. Board meme images and metadata require membership: the API returns them only to members, and images use a signed URL that expires in 10 minutes with `Cache-Control: private, no-store`.
- Viewers who may see a meme get its content and parent, so Remix opens the builder with the parent's text (`/make/{source}?from={meme}`).
- Invites: 128 random bits, stored as a SHA-256 hash, expire after 7 days by default, any number of uses until expired or revoked. Only the owner issues or revokes them; revoking an invite does not remove members. Membership is unique per user and board.
- Boards: the owner cannot leave; the owner deletes the board, which deletes its memes. A removed member loses access; memes they posted stay in the board. Ownership transfer is out of scope.
- Reports: the reporter's account must be at least 24 hours old; one report per user per meme. After a moderator restores a meme, its earlier reports close and new reports queue it without hiding it again.
- Submissions: one pending submission per meme; a rejected meme cannot be resubmitted. The daily quota is counted in the same transaction as the insert. Approval checks again that the meme is published, its author is active, and its source is approved.
- Hiding keeps `featured_at`; restoring a featured meme returns it to Funnies. Unfeature clears `featured_at`.
- Word filter: Funnies submissions only. Text is folded with NFKC, lowercased, and common letter substitutions mapped back, then matched against an English word list kept in the repo with a version number. The filter refuses on submit; moderators decide everything that passes it.
- Likes: Funnies memes only, by active accounts, not on one's own meme. Top's cursor carries the score and time it started from.
- My memes lists the user's memes in every state, with the moderation reason for hidden or removed ones, and Delete.
- One appeal per moderation action, `pending`, `upheld`, or `reversed`, with the moderator's reason and time. Reversing restores the meme.
- Account deletion removes the user's memes, likes, reports, submissions, appeals, memberships, and boards they own with those boards' memes. Moderation actions keep their record with the actor or target set to null.
- In-app notices for submission results, moderation actions, and appeal decisions ship with E: a list under the account menu.
- Phases A to E ship together: nothing in them is public until E passes. Public sign-in also needs the Auth0 tenant (see Open questions).

Moderation:

- Report: any viewer who is signed in can report a Link, board, or Funnies meme, with a reason (`hateful`, `sexual`, `harassment`, `spam`, `other` with a note). One open report per user per meme.
- Three open reports hide a meme everywhere until a moderator resolves them. A moderator report counts as three.
- Moderator queue at `/mod`: submissions, reported memes, appeals. Actions: approve, reject, hide, restore, remove, unfeature, suspend user, unsuspend. Each action writes `moderation_actions` with actor, target, reason, and time.
- The author of a hidden or removed meme sees why and can appeal once, with a note. The appeal enters the queue; the decision is final.
- Suspended users can sign in and view; they cannot save, post, submit, like, or report.
- Hiding or removing a meme drops its image from the public cache headers: hidden memes return 404 and their image keys are not served.
- The CSAM scan belongs to the upload phase. This pivot adds no image uploads: every panel is a library panel, so text is the only user content.

Data, added to the tables in Data:

| Table | Change |
|---|---|
| `users` | `handle`, `role` mirror, `status`, `created_at` |
| `memes` | `author_id` set, `board_id` (null for Link), `parent_id` for remixes, `featured_at`, `hidden_reason` |
| `boards` | owner, name, created and updated times |
| `board_members` | board, user, role (`owner`, `member`), joined time |
| `board_invites` | board, token hash, created by, expires, revoked |
| `submissions` | meme, submitter, status (`pending`, `approved`, `rejected`), reason, reviewer, review time |
| `likes` | user, meme |
| `reports` | reporter, meme, reason, note, status, resolver, resolution time; replaces `flags` |
| `appeals` | moderation action, author, note, status, decision reason, resolver, resolution time |
| `notifications` | as in Data |
| `moderation_actions` | actor, action, target, reason, time |

A meme's status stays `published`, `hidden`, or `removed`; `draft` is unused until drafts autosave.

## Auth

yoububl has its own Auth0 tenant, one tenant per app as in mdm, managed in `infra/auth0`: custom domain, passwordless email, Google, and Apple connections, one API, one SPA client, and a post-login Action that adds claims under a fixed namespace. Plain users; no Organizations. Roles `moderator` and `admin` come from `app_metadata.role` through that claim, as in pryr's moderation spec. The SPA uses `@auth0/auth0-react`; the API verifies JWTs against a cached JWKS. Locally the Auth0 mock runs the same Action code, rendered by Tilt.

## Architecture

```mermaid
flowchart LR
  W[web SPA] -->|OIDC PKCE| A0[Auth0]
  W -->|Bearer JWT| API[yoububl serve]
  W -->|presigned POST| S3[(S3, private)]
  API --> PG[(Postgres)]
  API -->|enqueue| J[(jobs table)]
  WK[yoububl work] -->|SKIP LOCKED| J
  WK --> S3
  WK --> PG
  CF[Cloudflare tunnel] -->|yoububl.com/api| API
  API -->|images| S3
```

- Upload is asynchronous: the API returns a presigned POST and a source ID; the browser uploads; the client calls the completion endpoint; `work` validates and normalizes the image (orientation, sRGB, metadata stripped); the client polls the source's status, then the uploader marks areas, and `work` clears them on submit.
- Jobs live in a Postgres table claimed with `FOR UPDATE SKIP LOCKED`. This is a task queue, not an event stream, so Kafka is not used.
- Binaries: one `yoububl` (cobra) with `serve`, `work`, `migrate`, `version`.
- The API is served under `/api/v1`. The tunnel and local HTTPRoutes send `/api/*` and `/m/*` to the API and everything else to web.
- Make starts from a browser of approved sources, newest first, searchable by source and circa year. Drafts autosave.
- Funnies opens on Mix: a shuffle keyed by a per-visit seed that leans to recent memes, stable while scrolling. New is newest first; Top ranks by likes within the last 7 days, then by time, and joins Mix once likes exist. All three use cursor pagination and load as the reader scrolls. The first screen is never empty: with no memes yet, Funnies shows panels waiting for a caption.
- Public IDs are 8-character URL-safe strings (`/make/{id}`, `/m/{id}`); UUIDs stay internal.
- Layout: Funnies, the share page, and the builder work on phones. Marking areas at upload is desktop only in the first release.

## Data

| Table | Holds |
|---|---|
| `users` | Auth0 subject, handle, role mirror, status (`active`, `suspended`) |
| `sources` | owner, S3 keys (original, cleared), intrinsic size, credit fields, rights, license, status (see Sources and rights), parent revision, review reason, reviewer, review time |
| `areas` | source, the fields in Coordinates |
| `memes` | author, source, per-area text and style (JSON), renderer version, parent meme for remixes, status (`draft`, `published`, `hidden`, `removed`) |
| `likes` | user, meme, unique per pair; like and unlike are idempotent |
| `flags` | reporter, target type and ID, reason, status, resolver, resolution time |
| `moderation_actions` | actor, action, target, reason, time |
| `notifications` | user, kind, target, read time |
| `jobs` | kind, payload, dedupe key, status, attempts, max attempts, last error, run after, claimed until |

Every table has a UUID key and created and updated times. The meme content JSON carries a schema version and is validated against it, at most 2000 characters per area.

## Deployment

Same shape as pryr and mdm (`~/.local/dev/mdm`, AGENTS.md "Hard rules"):

- This repo builds `ghcr.io/jarrodb/yoububl/api` and `.../web` on `main` and `v*` tags (`build.yml`), and the `yoububl` chart as OCI on `oci-v*` tags (`release-oci.yml`).
- A `k8s-yoububl` repo pins the chart version and image tags with digests for Argo CD. The platform repo holds only the app registration. Release: merge to main, push signed `vX` and `oci-vX` tags, bump `k8s-yoububl` by PR, Argo syncs.
- API operations are declared in Go and generate the OpenAPI document; the web client is generated from it.
- Chart `helm/yoububl`: api, work, web (unprivileged nginx with a runtime `config.json`), CNPG cluster, CiliumNetworkPolicies, cloudflared, and a SecretStore for External Secrets over the app's AWS account. HTTPRoutes are local only. `values.yaml` holds production defaults with requests and limits; `values-local.yaml` sets none. Containers run as non-root with read-only root filesystems.
- Production traffic enters through the app's own Cloudflare tunnel, with cloudflared in the namespace. No Gateway in production.
- `infra/` is OpenTofu run by hand; CI runs only `fmt -check` and `validate`.
  - `infra/aws`: state bucket bootstrap, the private bucket with `originals/`, `cleared/`, and `renders/` prefixes, its KMS key, the CNPG backup bucket, Secrets Manager, and IRSA roles for `api` and `work` scoped to the bucket.
  - `infra/cloudflare`: tunnel, routes, DNS, and cache rules for the image paths under `/api`, with dev and prod states.
  - `infra/auth0`: see Auth.
- Locally: kind cluster `yoububl` on its own LAN address (`172.31.255.228`, overridable at creation) and Tilt on its own port (10364), so it runs beside the pryr and mdm clusters. Tilt uses `dev/.kubeconfig` with only the kind context and installs Cilium (Gateway API), cert-manager with a self-signed dev CA, CNPG, `helm/aws` (moto) for S3 at `aws.yoububl.test` through the gateway so presigned URLs resolve in the browser (the API uses path-style addressing when `YOUBUBL_S3_ENDPOINT` is set), and the Auth0 mock at `auth.yoububl.test`. CoreDNS is patched so `*.yoububl.test` resolves in the cluster. Infra versions are pinned in `dev/versions.env`. The justfile follows mdm's: check, kind, hosts, up, down, tilt, status, lint, test, e2e, gen.

## Phases

0. Prototype (done).
1. Scaffold (done).
2. Seed library, read-only builder, Funnies with examples (done, 2026-12-09).
3. Added bubbles (renderer 0.5.0, builder tools), then sharing, in order:
   - A. Sign-in: Auth0 mock in Tilt, token verification, `users`, handles, `/api/v1/me`, the account menu.
   - B. Save and share: `featured_at` and the Funnies filter, the system user, `POST /api/v1/memes` with validation and server render, `/m/{id}` with preview tags, share sheet, Remix from a link, My memes with Delete, Report with auto-hide, account deletion.
   - C. Boards: create, invite link, join, save to board, remix, leave, remove member, delete board, signed image URLs.
   - D. Funnies lane: submit, word filter, likes, Top.
   - E. Moderation: `/mod` queue for submissions, reports, and appeals; actions and their log; suspend; notifications; cache purge.
4. Uploads: presigned upload and limits, the jobs table and `work`, areas and clearing, the upload screen, source review, CSAM scan, notifications.
5. Editor: Lexical per bubble, keep-original toggle, the font shortlist, typeface matching.
6. Production: `infra/aws`, `infra/auth0`, the wrapper repo, legal pages, first release.
7. Docs: README, AGENTS.md, DESIGN.md.

Each phase of 3 ships with Go and web unit tests, Playwright tests of every path it adds, a Lighthouse run on the pages it touches, screenshots at phone and desktop width, and a Codex review, before its commit. Tests cover the refusals as well as the paths: another account's meme or board, a revoked invite, a removed member, a suspended account, quotas under concurrency, duplicate submissions and reports, and a hidden meme's image.

Every phase ships with its unit and integration tests (testcontainers for Postgres, moto for S3) and passes lint before review.

## Open questions

- The lettering font shortlist: Shantell Sans, Comic Neue, Bangers, Patrick Hand, and Kalam (all SIL OFL) are chosen; Comic Neue Bold is the only one embedded so far.
- Whether the seed library import needs per-collection terms beyond public domain status.
- Sign-in on yoububl.com needs the real Auth0 tenant (`infra/auth0`): the mock at `auth.yoububl.test` does not resolve for the public, and a public mock would let anyone sign in as anyone. Until the tenant exists, sign-in works only on `yoububl.test`.
- Whether the post-login Action enforces MFA, as mdm's does. Passwordless email and social sign-in already avoid passwords; MFA adds a step for a caption app.

## Decisions

- Rebuild in place; legacy code at `legacy-2011` and `legacy`.
- Visual direction: system interface type, black and one blue, familiar controls. Newsprint, cobalt, dashed-outline, and pastel directions were rejected as busy or juvenile.
- Wordmark: the bubble as the o, built from Geist Bold metrics; outline box, single stroke with optical side correction, vertical tail.
- Uploads by any signed-in user, private until a moderator approves.
- Coordinates normalized to the source image; polygons, not rectangles.
- Clearing is deterministic flood fill with texture fill; generative inpainting is out.
- One `render` package compiled to WebAssembly and native, so preview and result match.
- A meme is stored as data and rendered on demand.
- Postgres jobs table instead of Kafka.
- Domain `yoububl.com`. One public host for the app: the tunnel sends `yoububl.com/api/*` and `/m/*` to the API service and everything else to web, so the API has no hostname of its own and is reached only through the cluster. Locally the same split by HTTPRoute path match on `yoububl.test`. The only other hostname is `auth.yoububl.com`, which Auth0 needs for its custom domain. No image or CDN hostname: the bucket is private and images go through `/api`.
- Memes publish without review; reports hide them. Sources are reviewed first.
- Legacy users, panels, and captions are not migrated.
- Own Auth0 tenant with plain users, no Organizations; own Cloudflare tunnel in production; deployment layout copied from mdm, minus its device-management parts.
- The seed library and the read-only builder came before sign-in (2026-12-09): `sources`, `areas` and `memes` tables, `yoububl seed` loading a bundle from `api/cmd/corpus`, panel and meme endpoints, Make, and Funnies with example memes. Posting, likes, and uploads still wait on sign-in.
- Seed panels come from public domain pages on Wikimedia Commons (1930 or earlier). A panel enters the library only when every bubble clears cleanly and no lettering is left: the corpus tool finds lettering by its shape (rows of letter-sized marks) as well as by enclosed light regions, and rejects a panel when any lettering is uncovered or left at a bubble's edge. `api/cmd/corpus/curated.json` lists the panels checked by eye and their example captions.
- Example captions are clean, everyday humor, including present-day concepts on old art. No politicians, elections, or wars.
- Renderer 0.2.0: a fill escapes when it is far from convex (solidity under 0.75), or reaches the image edge without being balloon-shaped (under 0.88); this also triggers the gap-closing retry. Lettering is sized per bubble, capped near the original lettering's height (measured from the glyphs it clears). A wider closing near the letters clears glyphs that touch the outline. Paint lays tile grain over a smooth local paper color, so aged paper shows no patchwork.
- yoububl.com is served from the local cluster through the production tunnel (`just tunnel up`) until production exists; `infra/cloudflare` holds the tunnel, routes, and DNS.
- Sharing first (2026-12-10): saving gives a link, boards share among invited members, and Funnies takes submissions through a moderator queue at 3 per user per day. Download and the builder stay open without an account.
<<<<<<< sharing
||| codex gap: Link memes would appear in Funnies as soon as Save exists; feed filtering must come before Save, not with submissions.
||| codex gap: posting a Link meme to a board contradicts board privacy; board images were anonymous and cached immutable.
||| codex gap: reports before moderation, submissions before approval, and late suspension leave states nobody can resolve.
||| claude accept-partial: `featured_at`, the feed filter, and account deletion move into B; a meme's lane is fixed at save; board images use signed expiring URLs; A to E release together so no lane is public without moderation.
=======
- A meme's lane (Link or one board) is fixed at save. Funnies shows only featured memes. A to E ship as one release.
>>>>>>> claude+codex
- Added bubbles before sharing (2026-12-10): balloon, box, and cover shapes placed anywhere, filled from the surrounding paper or the panel's balloon look, deterministically (renderer 0.5.0).
