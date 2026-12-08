# Working on Glide

A ride-booking demo. Synthetic data, fake payments, localhost only.

## Layout
| Path | What | Talks to |
|---|---|---|
| `web/` | Next.js. `src/components/Rider.tsx`, `Driver.tsx`, `MapView.tsx` | core and dispatch through `/api/*` |
| `core/` | Go. Accounts, quotes, trips, payments, suggestions. SQL in `migrations/` | PostgreSQL, dispatch, ml |
| `dispatch/` | Go. Map and routing (`city/`), locations, matching, live updates, surge | Redis, core, ml |
| `ml/` | Python. ETA, suggestion and demand models | nothing |
| `sim/` | Fake drivers, simulated traffic, ride history for training | core, dispatch |
| `internal/` | Shared Go: `auth` (session cookie), `httpx` | |
| `contracts/openapi.yaml` | Every HTTP endpoint | |

## Commands
- `./scripts/setup.sh` once, then `./scripts/dev.sh` (http://localhost:3200) and `./scripts/stop.sh`.
- `./scripts/test.sh` must pass before a change is done. It starts its own database and also retrains the models.
- `./scripts/sim.sh` runs fake drivers against a running app.

## Rules
- Change `contracts/openapi.yaml` in the same commit as an API.
- Money is integer paise. Times are UTC. Errors are `{"error":"snake_case"}`.
- Who is calling comes from the session, never from the request body.
- Prices are computed on the server and stored with the quote. Clients send a quote id, never an amount.
- Trip state changes only through the `transitions` table in `core/trips.go`.
- Schema changes are new numbered files in `core/migrations/`; never edit an applied one.
- `ml` is optional: every caller needs a fallback when it is down or slow.
- `/internal/...` endpoints need `X-Internal-Token` and stay unreachable from the browser.
- Services bind to 127.0.0.1. Secrets live only in `.env`. Commit no build output or models.
- Add a test that fails without your change.

## Known limits
- Signing out does not revoke a copied cookie; it expires after 12 hours.
- The sign-in limit is per email, in memory, so someone could lock another user out for 15 minutes.
- No limit on sign-ups or quotes; several fake accounts could raise surge prices.
- Driver positions are whatever the driver's browser says.
- Cookies are not marked Secure, because the demo runs on plain http.
- Traffic, riders and demand are simulated, so model scores say nothing about a real city.
