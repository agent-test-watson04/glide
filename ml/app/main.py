"""Models for ETA, destination suggestions and demand. Optional: the app works without it."""

import os
from datetime import datetime, timezone
from functools import lru_cache
from pathlib import Path

import joblib
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from app.eta import Ride, predict

app = FastAPI(title="Glide ML")


class Point(BaseModel):
    lat: float = Field(ge=-90, le=90)
    lon: float = Field(ge=-180, le=180)


class Leg(BaseModel):
    start: Point = Field(alias="from")
    end: Point = Field(alias="to")
    distanceMeters: float = Field(ge=0)
    routeSeconds: float = Field(ge=0)


class EtaRequest(BaseModel):
    trips: list[Leg] = Field(max_length=50)
    at: datetime | None = None


@lru_cache
def eta_model():
    # Only ever our own file, written by app.train: loading a model file can run code.
    path = Path(os.environ.get("MODEL_DIR", Path(__file__).parent.parent / "models")) / "eta.joblib"
    return joblib.load(path)


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/eta")
def eta(request: EtaRequest) -> dict[str, list[float]]:
    try:
        model = eta_model()
    except FileNotFoundError:
        raise HTTPException(503, "model_not_trained") from None
    at = request.at or datetime.now(timezone.utc)
    rides = [Ride(at, t.start.lat, t.start.lon, t.end.lat, t.end.lon, t.distanceMeters, t.routeSeconds)
             for t in request.trips]
    return {"etaSeconds": predict(model, rides) if rides else []}
