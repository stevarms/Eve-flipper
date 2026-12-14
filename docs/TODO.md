# TODO — deferred review findings

Left over from the December 2026 code review (Gemini's findings, checked one
by one). These were confirmed as real but deliberately not fixed yet. Each
entry says why it was left and what fixing it would take.

## Security

- **EVE SSO uses a client secret, not PKCE.** `main.go` / `main_wails.go`
  refuse to configure SSO without both a client ID and a client secret. If the
  repo has the `ESI_CLIENT_SECRET` Actions secret, `release.yml` compiles it
  into the desktop binaries (ldflags) and the Docker image (build arg), and
  anyone with the binary can extract it. It does not expose characters or tokens, but
  it lets someone run an EVE login that presents as this app.
  - First check whether the fork's repo secret is set at all; if the Unraid
    container gets the secret from its own environment instead, nothing is
    baked in.
  - Proper fix: PKCE. Change the app registration on CCP's developer site,
    then send `code_challenge` / `code_verifier` and drop the secret from the
    token exchange in `internal/auth/sso.go`.

## Industry math

- **Auto mode buys a root T2 item without costing its blueprint.** When the
  root is bought instead of built, the BPC/invention cost is not counted.
  Declined as a niche case: if building costs more than the market price, the
  ROI is negative and the answer is "don't build" anyway.
- **`InventionOutputRunsByBPC` is last-write-wins across T3 relic sources.**
  Intact, malfunctioning and wrecked relics give different output runs for
  the same BPC; the map keeps whichever was loaded last.
- **H5 Path-3 slippage** is still estimated without walking the order book.

## Frontend

- **No request timeouts in `lib/api.ts`.** Deliberately not added globally:
  scans legitimately run for minutes, so one timeout for every request would
  cut them off. If wanted, add per-call timeouts to the short reads only.
- **Hosted-access errors inside NDJSON streams** are shown as a generic
  stream error rather than the quota message.
- **Stale Russian tooltips for the BPO hints** still describe the old
  behaviour (BPO cost is now left out of batch cost).
- **Lazy-load tabs and locales.** Every tab is imported statically in
  `App.tsx`, and both locale files load up front. Use `React.lazy` +
  `Suspense` per tab and a dynamic `import()` of the active locale. Low
  priority: the app is served from the local network.

## Backend

- **Order-book replay runs one query per snapshot (N+1).** Only backtests are
  slower. Fix by loading the levels for a batch of snapshot IDs in one query.

## Build and CI

- **CI does not run `go test -race` or the Wails build tag.** Race needs cgo
  (fine on ubuntu-latest, but the suite has never run under it, so it may
  need fixes first). The Wails tag on Linux needs GTK/WebKit dev packages in
  the job.
- **Dockerfile builds amd64 only** (`GOARCH=amd64` hardcoded). Use BuildKit's
  `TARGETARCH` and add `linux/arm64` to `platforms` in `release.yml` if an arm
  host is ever needed.
- **Dockerfile uses `corepack pnpm`.** CLAUDE.md warns that corepack can
  silently skip the install under the pinned pnpm version. Install pnpm
  directly, or run `corepack prepare pnpm@11.1.2 --activate` first.
- **`ESI_CLIENT_SECRET` is a Docker build arg** (see PKCE above).

## Maintainability

- **Split the largest files**: `internal/api/server.go`,
  `frontend/src/lib/api.ts`, `frontend/src/lib/types.ts`,
  `StationTrading.tsx`, `ScanResultsTable.tsx`. Split by domain with
  re-exports; no behaviour change.
