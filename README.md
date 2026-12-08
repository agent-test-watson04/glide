# Glide

A ride-booking demo built to learn how ride apps work. Synthetic data, fake payments, runs on localhost.

| Folder | Stack | Job |
|---|---|---|
| `web/` | TypeScript, Next.js | Rider and driver screens |
| `core/` | Go | Accounts, trips, fares, payments (PostgreSQL) |
| `dispatch/` | Go | Locations, matching, routing, live updates (Redis) |
| `ml/` | Python, FastAPI | ETA, suggestions, demand |
| `contracts/` | OpenAPI | Agreed interfaces |

```bash
./scripts/setup.sh   # install dependencies, create .env
./scripts/dev.sh     # start everything at http://localhost:3200
./scripts/sim.sh     # in another terminal: 10 fake drivers
./scripts/test.sh    # all checks
./scripts/stop.sh
```

Needs Go, Node 20+, PostgreSQL, Redis and uv. On Linux as root, `setup.sh` installs them.
The Linux path has not been run yet.
