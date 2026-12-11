# Phase C: boards

Spec: `docs/specs/2026-12-08-yoububl-rebuild-design.md`, sections Sharing and Phases (3.C). This file fixes the contract between the API and the web app for this phase. It builds on `docs/plans/2026-12-10-phase-b-save-share.md`. Funnies submissions, likes and the moderator queue are later phases.

## Data (`api/internal/migrations/sql/00006_boards.sql`)

- `boards`: `id uuid`, `short_id text` unique (8 characters, same alphabet as memes), `owner_id` (users, cascade), `name text` (1 to 60 characters after trimming), `created_at`, `updated_at`.
- `board_members`: `board_id` (cascade), `user_id` (users, cascade), `role` in (`owner`, `member`), `joined_at`. Primary key `(board_id, user_id)`. Index `(user_id, joined_at DESC)`. The owner is a member row with role `owner`, written in the board's insert transaction.
- `board_invites`: `id uuid`, `board_id` (cascade), `token_hash bytea` unique (SHA-256 of the token), `created_by` (users, set null), `created_at`, `expires_at`, `revoked_at`.
- `memes`: add `board_id uuid REFERENCES boards(id) ON DELETE CASCADE`. Check `board_id IS NULL OR featured_at IS NULL`. Index `(board_id, created_at DESC, id DESC) WHERE board_id IS NOT NULL`.

## Rules

- A meme's lane is fixed at save: Link (`board_id` null) or one board. No operation changes `board_id`.
- A board meme is visible only to members of its board, in every read: `GET /memes/{id}`, board lists, My memes, reports, Remix, and the parent check. A hidden or removed board meme is visible only to its author while the author is still a member. An author removed from the board loses access to their own board memes. My memes still lists them in a restricted form: `id`, `status`, `created_at`, `board` and `restricted: true`, with no content, image, source, parent or author fields; the author can delete them.
- Every `parent_id` in a response is null unless the viewer can view the parent.
- Funnies never lists a board meme.
- The share page `/m/{id}` reads as an anonymous viewer, so a board meme gets the not found head (404, generic title, `noindex`). The SPA then loads the meme with the viewer's token and shows it to members. Preview tags never carry a board meme's text or image.
- Membership changes take effect on the next request. Every member check runs in the request's transaction.
- Locks: board creation takes a per-owner advisory lock. Join, invite issue and revoke, member removal and board deletion lock the board row `FOR UPDATE`. `POST /memes` to a board and `POST /memes/{id}/reports` on a board meme lock the board row and the caller's member row `FOR SHARE`, so a removal or deletion cannot interleave; when it wins, the save is `422 bad_board` and the report `404`.
- The parent is rechecked in the insert transaction (row locked `FOR SHARE`, visibility and lane): inaccessible is `422 bad_parent`, checked before `parent_board`. This also closes the Phase B gap where a parent hidden during the render still saved.
- Board deletion and account deletion collect image keys (PNG and width variants) after taking their locks and delete the objects after commit.
- A remix of a board meme must be saved to the same board (`422 parent_board`). A remix of a Link meme may go to any board the author belongs to.
- Limits: 20 boards owned per user (`422 board_limit`), 200 members per board (`409 board_full`), 20 open invites per board (`422 invite_limit`). Open means not revoked and not expired.
- Suspended users can view boards they belong to. They cannot create boards, join, issue invites, save or report (`403`, as Phase B). They can still leave, and a suspended owner can remove members, revoke invites and delete the board: these only reduce access.
- Names: 1 to 60 characters after trimming, no control characters (`422 bad_name`). `expires_in_days` other than 1, 7 or 30 is `422 bad_expiry`. An invite ID from another board is `404`.
- Joining needs a handle (`403 handle_required`).
- Owners cannot leave (`422 owner_cannot_leave`); they delete the board. Deleting a board deletes its memes, members and invites, then the memes' stored images after commit (failures are logged, as in account deletion).
- A removed member's memes stay in the board.
- Account deletion: boards the user owns go with their memes and images; memberships cascade.

## Invites

- The token is 16 random bytes from `crypto/rand`, base64url without padding (22 characters). Only its SHA-256 is stored. The token is returned once, at creation.
- Expiry: `expires_in_days` of 1, 7 (default) or 30.
- Any number of uses until it expires or is revoked. Revoking does not remove members.
- An unknown, expired or revoked token is `404 invite_gone` on preview and join. Comparison is by hash lookup, so no timing compare is needed.
- Join, in one transaction under the board lock: recheck the invite's expiry and revocation, then existing membership (already a member returns `200` with the board and does not count against `board_full`), then capacity, then insert.

## Board meme images

Browsers cannot send a bearer token with `<img>`, so board meme images use signed URLs.

- `MemeView.image` for a board meme is `/api/v1/memes/{id}/image?v={version}&exp={unix seconds}&sig={base64url}`. `sig` = HMAC-SHA256(key, `{short_id}|{version}|{exp}`). `exp` is the request time plus 10 minutes, rounded up to the next minute, so that one list's URLs match. `w` is outside the signature; it is one of 480, 960 and 1200.
- `GET /memes/{id}/image` for a board meme requires a valid, unexpired signature for the current version (`404` otherwise, so the response does not show that the meme exists). It does not check membership again: the URL is the access for its 10 minutes. The meme must still be published, as for Link memes. Response: `Cache-Control: private, no-store`.
- Link meme image requests ignore `exp` and `sig` and keep `public, max-age=3600`.
- Every image refusal (unknown ID, hidden, bad signature) is `404` with `Cache-Control: private, no-store`, so a cache cannot replay an anonymous refusal to a member. Conditional requests run the same checks before answering `304`.
- Accepted trade-off: a copied signed URL works for anyone until it expires, including a member removed in that window. Binding it to the viewer would mean fetching images as blobs with the token, which loses `srcset` and the browser's image pipeline.
- Key: `YOUBUBL_IMAGE_SIGNING_KEY`, base64, at least 32 bytes after decoding, required at startup. Helm: `api.imageSigning.existingSecret` (name and key) in production, required by the template; `values-local.yaml` sets an inline dev key that the chart writes to a Secret. All replicas share the key.

## API

All under `/api/v1`. Errors are problem+json with `code`. Every operation whose result depends on the caller sends `Cache-Control: no-store`.

| Operation | Auth | Result |
|---|---|---|
| `POST /boards` `{name}` | active user | `201` Board |
| `GET /me/boards?cursor&limit` | user | `{items: Board[], next_cursor}`, most recently joined first |
| `GET /boards/{id}` | member | Board |
| `DELETE /boards/{id}` | owner | `204` |
| `GET /boards/{id}/memes?cursor&limit` | member | `{items: MemeDetail[], next_cursor}` newest first; published memes plus the caller's own hidden ones |
| `GET /boards/{id}/members` | member | `{items: Member[]}` owner first, then by `joined_at` |
| `DELETE /boards/{id}/members/{handle}` | owner removes a member; any active member removes themself | `204` |
| `POST /boards/{id}/invites` `{expires_in_days}` | owner, active | `201` `{id, token, url, expires_at}` |
| `GET /boards/{id}/invites` | owner | `{items: [{id, created_at, expires_at}]}`, open invites only, no tokens |
| `DELETE /boards/{id}/invites/{invite_id}` | owner | `204`; revoking twice is `204` |
| `GET /invites/{token}` | none | `{board: {name, owner_handle, member_count}, expires_at, member: bool}`; `member` is false without a token |
| `POST /invites/{token}/join` | active user | `200` Board |
| `POST /memes` | as Phase B | body gains `board_id` (short ID, optional) |
| `GET /me/memes` | user | as Phase B; board memes carry `board` |

A board the caller does not belong to is `404` on every board operation. A member calling an owner operation gets `403 not_owner`.

Board = `{id, name, role: "owner" | "member", owner: {handle}, member_count, created_at}`.

Member = `{handle, role, joined_at}`.

MemeDetail gains `board: {id, name} | null`.

`POST /memes` validation adds, after step 7 of Phase B:

- 7a. `board_id`, when set, is a board the user belongs to (`422 bad_board`), locked as above.
- 7b. A parent in a board requires the same `board_id` (`422 parent_board`).

The idempotency replay stays as in Phase B (the key alone finds the earlier meme), so the web makes a new key when Save to changes. The replay lookup and the read after insert both apply the caller's visibility before any detail or signed URL goes out; a board meme the caller can no longer see is `422 bad_board`.

## Web

- Account menu: **Boards** links to `/boards`.
- `/boards` (sign-in required): the boards the user belongs to, newest first, each with name, member count and role. **New board** is an inline form (name, Create) that opens the new board. Empty state says what a board is and offers New board.
- `/b/:id` (sign-in required; not a member shows NotFound): name, members count, a grid of the board's memes (signed `srcset`, newest first, infinite scroll), and **Make a meme** (to `/make?board={id}`).
  - The owner sees a **Manage** section: invite links (create with expiry 1, 7 or 30 days, shows the URL once with Copy link, lists open invites with expiry and Revoke), members (Remove with an inline confirm), Delete board (inline confirm that names the board).
  - A member sees the members list and **Leave board** (inline confirm).
- `/join/:token`: board name, owner and member count, **Join board**. Signed out: Join starts sign-in that returns here. Already a member: **Open board**. Gone: "This invite expired or was revoked. Ask the board owner for a new link."
- Make page and builder carry `?board={id}`. The builder shows **Save to**: a select of Link plus the boards the user belongs to, defaulting to the `board` parameter or Link. A remix of a board meme fixes Save to that board and says why. The draft stashed through sign-in carries the board. Signed out, the select shows only Link, and the board comes back from the draft after sign-in.
- `/m/:id` for a board meme: an "In {board}" link to `/b/:id`, Remix, Report, Download, Copy link with the note "Only members of {board} can open this link." No Web Share button.
- Signed image URLs expire: board lists and the meme page refetch when the window regains focus after 5 minutes, and an image that fails to load refetches its meme once.
- My memes shows the board name on board memes.

## Tests

- Go, testcontainers: board create and owner row; a save racing board deletion and member removal; a report racing removal; a join racing revocation; a parent hidden during the render; the restricted My memes item; limits (boards owned, members, invites) under concurrency; join with valid, expired, revoked and unknown tokens; join twice; visibility of a board meme to a member, a non-member, a removed member, and the signed-out viewer, through every read; a removed author; save to a board as a non-member, and racing a removal; parent_board; Funnies excludes board memes; board deletion cascades and deletes images; account deletion of an owner and of a member; suspended user refusals.
- Go, handlers: signed URL accept, expired, wrong version, tampered signature, missing signature on a board meme, and `private, no-store`; Link images unchanged; share page head for a board meme is the not found head; config refuses a missing or short key.
- Web, vitest: boards list and empty state, the create form, the board page for owner and member, invite create and revoke, member remove and leave confirms, the join page states, Save to with a board parameter and with a board parent, the draft carrying the board, the meme page for a board meme, refetch on image error.
- Playwright on desktop and phone, two accounts: create a board; issue an invite; the second account joins through the link (signed out first, through sign-in); the member saves to the board and sees the meme; the owner remixes it into the board; a signed-out context gets not found for the board meme and its image URL after expiry is refused; the owner revokes the invite and a third account gets the gone page; the owner removes the member, who then gets not found; the member leaves a second board; the owner deletes the board.
- Lighthouse on `/boards`, `/b/:id` and `/join/:token`, phone and desktop. Screenshots of each at phone and desktop width.

## Decisions

<<<<<<< codex plan review, 2026-12-11
||| codex gap: replay and read after insert bypass visibility; removed authors see captions; parent checked before render only; report, join, limits and deletion race membership; image refusals cacheable; suspension and input refusals undefined.
||| claude accept: all of these, as written in Rules, Invites and Board meme images.
||| codex recommend: bind signed URLs to the viewer and recheck membership on each image request, or fetch images as blobs.
||| claude reject: the spec chose 10-minute anonymous signed URLs; blob fetches lose srcset. Recorded as an accepted trade-off.
=======
- Board images use anonymous signed URLs for 10 minutes. All other gaps from the review are in the contract above.
>>>>>>> claude+codex

<<<<<<< codex review round 3, 2026-12-11
||| codex gap: during a rolling update, or after an image-only rollback, an API replica that predates 00006 ignores board_id and serves board memes as Link memes.
||| claude reject: no production deployment exists, and phases A to E ship together as the first release, so no board-unaware API ever serves a database with board rows. The migration's Down deletes board memes before dropping the column. Revisit if a release ever has to coexist with a pre-boards image.
=======
- No rollout gate for board writes. The first release includes boards.
>>>>>>> claude
