# Contracts

Services agree on these before code changes. Update the file in the same commit as the code.

- `openapi.yaml`: HTTP APIs. Each task adds its endpoints.
- Money is an integer in the smallest currency unit. Times are RFC 3339 UTC. Coordinates are `{ "lat", "lon" }`.
- Errors are `{ "error": "snake_case_code" }`.
