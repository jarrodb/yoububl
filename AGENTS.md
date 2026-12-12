# AGENTS.md

## Project

yoububl turns real comic panels into captioned memes. People type new lines into a panel's speech bubbles and save the result to a short link, to a private board, or submit it to Funnies, the public feed, which moderators review. Uploading panels is a later phase. Design and decisions: `docs/specs/2026-12-08-yoububl-rebuild-design.md`. Product and visual context: `PRODUCT.md`, `DESIGN.md`.

## Architecture

```mermaid
flowchart LR
  B[Browser] -->|yoububl.com| T[cloudflared]
  T -->|/api/*, /m/*| A[api: yoububl serve]
  T -->|everything else| W[web: nginx SPA]
  A --> P[(CNPG Postgres)]
  K[work: yoububl work] --> P
  A --> S[(S3 bucket, private)]
  K --> S
  A --> O[Auth0 JWKS]
```

- `api/`: Go. One binary `yoububl` (`serve`, `work`, `migrate`, `openapi`). `internal/render` clears and letters panels and compiles to native and `js/wasm` with identical pixels.
- `web/`: Vite, React, TypeScript. Client generated from `api/openapi.yaml`.
- `helm/yoububl`: the app chart. `helm/auth` (Auth0 mock) and `helm/aws` (moto) are local only.
- `brand/`: wordmark and icon generator.

## Setup

```bash
just check   # required tools
just up      # kind cluster yoububl on 172.31.255.228, then Tilt on port 10364
just hosts   # yoububl.test and auth.yoububl.test in /etc/hosts
```

## Run

```bash
just tilt        # Tilt only, cluster already up
just down        # remove the app; `just down clean` deletes the cluster
```

## Test

```bash
just lint all
just test all
just e2e
```

## Hard rules

- The kind cluster `yoububl` binds `172.31.255.228` on vlan255 so other machines on the LAN can reach it (`YOUBUBL_LISTEN` or `just up <ip>` overrides at creation; use a loopback address such as `127.0.0.64` on a host without that address). Tilt runs on 10364, beside the other kind clusters on this host. Tilt and recipes use `dev/.kubeconfig`, which holds only `kind-yoububl`. Never act on another context without approval.
- Infra versions live only in `dev/versions.env`. App image pins live in `helm/yoububl/values*.yaml`.
- One public host. `/api/*` and `/m/*` go to the API, everything else to web: the cloudflared tunnel in production, HTTPRoutes on `yoububl.test` locally. No image or CDN host; the bucket is private and images are served through `/api`.
- Production deploys like pryr and mdm: `k8s-yoububl` pins the chart for Argo CD; the app's own tunnel, AWS account, and Auth0 tenant. OpenTofu in `infra/` runs by hand, never in CI.
- Rendering is deterministic. A change to `internal/render` output updates `testdata/golden.json` with `-update` and bumps `render.Version`. The server renders on amd64; arm64 is not bit-identical.
- All containers run as non-root, drop all capabilities, and use a read-only root filesystem.

- Board memes, and hidden or removed memes shown to their author and moderators, are served through signed image URLs (`api.imageSigning`). Only canonical public image URLs get public cache headers; hide, remove, unfeature and author delete purge them from Cloudflare after commit.
- e2e uses fixed accounts `e2eaged`, `e2eauthor` and `e2emod` (`moderator@yoububl.test`), aged by `just e2e-age` against the kind database only. Do not run Go tests (testcontainers) while e2e runs.

## Principles

- Library-first: prefer existing packages over custom implementations. Review for duplication.
- No code without a plan. Investigation and implementation are separate steps.
- Own the problem. Never dismiss environment issues.
- Research before action: check current best practices and latest stable versions before making changes.
- Run linters and tests before completing work.

## Code Conventions

### Git

- Feature branches from main: `feat/`, `fix/`, `chore/`, `hotfix/`
- Never commit to main. Never push without explicit ask.
- Signed commits. Conventional commit prefixes: `feat:`, `fix:`, `docs:`, `test:`, `chore:`, `refactor:`
- Single line, concise, imperative subjects.
- No Co-Authored-By trailers.
- Squash merge preferred.

### Go

- `gofmt`, `go vet ./...`, `golangci-lint run`, `go test -race -count=1 ./...` before commits touching Go.
- Code first: declare or change the operation in Go, then `just gen`. `api/openapi.yaml` and `web/src/client` are generated; never hand-edit them.
- Table-driven tests. Testcontainers Postgres for repository and migration tests. No `time.Sleep` in tests.

### TypeScript

- `npm run lint`, `npm run typecheck`, `npm test` before commits touching `web/`.

### Helm

- `helm lint` with `values.yaml` and with `values.yaml` + `values-local.yaml` before commits touching the chart.
- `values.yaml` carries production defaults with resource requests and limits. `values-local.yaml` omits resources.

### Frontend Design

For UI work, run the `impeccable` skill before writing implementation code. Context lives in `PRODUCT.md` and `DESIGN.md`.

## README Policy

- For human consumption. Concise. No em-dashes. No AI prose.
- Content: what it is, how to set up, how to run, how to test.
- Mermaid diagrams where they help.
- Refreshed at end of implementation cycles before push.

## Specs & Plans

- Design specs: `docs/specs/YYYY-MM-DD-<topic>-design.md`
- Implementation plans: `docs/plans/YYYY-MM-DD-<feature-name>.md`

## Review Protocol

Specs use a Claude-orchestrated review cycle. Claude owns the document; other agents (Codex, etc.) are invoked as review oracles.

- Claude drafts and holds the spec. Codex is called via `codex exec` for scoped review passes.
- Codex returns assessments; Claude integrates them. Only Claude writes to disk.
- Marker blocks (git merge conflict syntax with `|||` threads) are preserved in the final doc as decision records.
- Vocabulary: `||| agent [action]` where action is `gap`, `recommend`, `question`, `accept`, `accept-partial`, `reject`, or `edit`.
- Bottom block (between `=======` and `>>>>>>>`) is the final agreed content. Sign-off line: `>>>>>>> claude` (solo) or `>>>>>>> claude+codex` (joint).
- `## Decisions` section indexes choices: flat bullets for solo/confirmed, marker blocks for cross-agent influenced.

### Conflict-Marker Tooling

Exclude `docs/specs/**` and `docs/plans/**` from conflict-marker checks in pre-commit hooks, CI, and editors.

## Reference Files

- Resolve relative paths from the file that mentions them first.
- Read only the reference files relevant to the current task.
- Validate version-specific behavior against the active project code, config, and installed tool versions.
- Stack and deployment reference: `~/.local/me/pryr`, `~/.local/dev/mdm`.
