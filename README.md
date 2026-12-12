# yoububl

Captioned memes on public domain comic panels. Pick a panel, type new lines into its speech bubbles, and save. A saved meme gets a short link to send, can go to a private board, or can be submitted to Funnies, the public feed, where a moderator reviews it.

```mermaid
flowchart LR
  B[Builder] -->|Download| D[PNG]
  B -->|Save| L[Link /m/id]
  B -->|Save to board| BD[Board, members only]
  L -->|Submit| Q[Review queue /mod]
  Q -->|approve| F[Funnies]
  F -->|like| T[Top]
  L & BD & F -->|Remix| B
```

## Parts

- `api/`: Go. One binary `yoububl` with `serve`, `migrate` and `openapi`. Postgres, a private S3 bucket, Auth0 tokens. `internal/render` letters panels, the same code as the browser's WebAssembly build.
- `web/`: React and TypeScript on Vite. The API client is generated from `api/openapi.yaml`.
- `helm/yoububl`: the app chart. `helm/auth` (Auth0 mock) and `helm/aws` (S3 on moto) run locally only.
- `docs/specs`, `docs/plans`: the design and the per-phase plans with their decisions.

## Set up

```bash
just check   # required tools
just up      # kind cluster on 172.31.255.228 and Tilt on port 10364
just hosts   # yoububl.test and auth.yoububl.test in /etc/hosts
just seed <bundle-dir>
```

Open https://yoububl.test. Sign-in goes to the mock at auth.yoububl.test; any email works with code `123456`. `moderator@yoububl.test` signs in as a moderator.

## Run

```bash
just tilt        # Tilt only, cluster already up
just status
just down        # remove the app; `just down clean` deletes the cluster
just tunnel up   # serve yoububl.com from this cluster
```

## Test

```bash
just lint all
just test all    # Go with testcontainers, then vitest
just e2e         # Playwright in Docker against the running cluster
```

`just e2e` backdates the fixed accounts `e2eaged`, `e2eauthor` and `e2emod` by 48 hours and clears their submissions first (`just e2e-age`), since submitting and reporting need an account a day old. The first run creates them and skips those cases. Do not run the Go tests while e2e runs: testcontainers network changes break the browser's connections.

## Production secrets

The chart expects these Secrets in the namespace:

| Secret | Keys | Used for |
|---|---|---|
| `api.imageSigning.existingSecret` | `api.imageSigning.secretKey`, 32 bytes or more | signed URLs for board memes and for hidden memes shown to their author and moderators |
| `yoububl-cloudflare` (optional) | `zone-id`, `api-token` | purging hidden and removed memes from the Cloudflare cache; without it the API logs the purge instead |
