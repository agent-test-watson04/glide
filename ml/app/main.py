"""Models for ETA, destination suggestions and demand. Optional: the app works without it."""

from fastapi import FastAPI

app = FastAPI(title="Glide ML")


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}
