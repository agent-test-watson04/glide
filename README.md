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
./scripts/train.sh   # rebuild the ETA model (dev.sh does it the first time)
./scripts/test.sh    # all checks
./scripts/stop.sh
```

To play both sides, open http://localhost:3200 as the rider and http://127.0.0.1:3200 as the
driver: the two addresses keep separate sign-ins. Skip `sim.sh`, or the fake drivers may take the ride.

Needs Go, Node 22.6+, PostgreSQL, Redis and uv. On Linux as root, `setup.sh` installs them.
The Linux path has not been run yet.

Building features: see `AGENTS.md` (rules and known limits) and `BACKLOG.md` (ready-made prompts).
