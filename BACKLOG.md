# Backlog

One feature per workflow. Each prompt stands alone; read `AGENTS.md` first.

## 1. Ride ratings
> Add 1–5 star ratings to Glide. After a completed ride the rider can rate the driver and add an optional comment (max 280 characters). Drivers see their average and rating count, never who gave which rating. Follow AGENTS.md.

Accept when:
- Only the rider of a completed trip can rate it, once; repeats and other users are rejected.
- Simultaneous ratings for one trip store one.
- The rider sees the driver's average on the "on the way" card.
- `./scripts/test.sh` passes with new tests.

## 2. Scheduled rides
> Let Glide riders book a ride for later, from 30 minutes to 7 days ahead. Matching starts 10 minutes before pickup. The rider can cancel before then. Decide and document how the price is set. Follow AGENTS.md.

Accept when:
- Times in the past or too far ahead are rejected; times are stored in UTC and shown in local time.
- No driver is offered the ride early.
- A rider can still book an immediate ride while one is scheduled, and the two never run at once.
- A restart does not lose scheduled rides.

## 3. Fare split
> Let a Glide rider split a completed ride's fare with up to 3 other riders by email. Each accepts or declines; the rider pays anything not accepted. Payments stay fake. Follow AGENTS.md.

Accept when:
- Shares are whole rupees and always add up to the fare exactly.
- Invitees see only the amount and the date, not the route.
- Inviting an unknown email does not reveal whether it has an account.
- Accepting twice charges once.

## 4. Rider–driver chat
> Add text chat between rider and driver while a Glide ride is accepted, arriving or in progress. Follow AGENTS.md.

Accept when:
- Only the two people on that ride can read or send; a released driver loses access.
- Messages are shown as plain text (no HTML), max 500 characters, rate limited.
- The chat closes when the ride ends.
- It recovers after dispatch restarts.
