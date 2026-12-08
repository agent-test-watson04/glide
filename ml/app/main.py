"""Models for ETA, destination suggestions and demand. Optional: the app works without it."""

import os
from datetime import datetime, timezone
from functools import lru_cache
from pathlib import Path

import joblib
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from app.demand import cell_bounds, forecast
from app.eta import Ride, predict
from app.suggest import Visit, rank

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
def load_model(name: str):
    # Only ever our own files, written by app.train: loading a model file can run code.
    return joblib.load(Path(os.environ.get("MODEL_DIR", Path(__file__).parent.parent / "models")) / f"{name}.joblib")


def model_or_503(name: str):
    try:
        return load_model(name)
    except FileNotFoundError:
        raise HTTPException(503, "model_not_trained") from None


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/eta")
def eta(request: EtaRequest) -> dict[str, list[float]]:
    model = model_or_503("eta")
    at = request.at or datetime.now(timezone.utc)
    rides = [Ride(at, t.start.lat, t.start.lon, t.end.lat, t.end.lon, t.distanceMeters, t.routeSeconds)
             for t in request.trips]
    return {"etaSeconds": predict(model, rides) if rides else []}


class PastVisit(BaseModel):
    place: str = Field(max_length=40)
    at: datetime


class SuggestRequest(BaseModel):
    visits: list[PastVisit] = Field(max_length=200)
    popular: dict[str, float] = Field(max_length=50)
    at: datetime | None = None


@app.post("/suggest")
def suggest(request: SuggestRequest) -> dict[str, list[str]]:
    """Orders opaque place keys; core knows what they stand for."""
    model = model_or_503("suggest")
    history = [Visit(v.place, v.at) for v in request.visits]
    return {"places": rank(model, history, request.popular, request.at or datetime.now(timezone.utc))}


class RecentRequest(BaseModel):
    lat: float
    lon: float
    minutesAgo: float


class DemandRequest(BaseModel):
    requests: list[RecentRequest] = Field(max_length=2000)
    at: datetime | None = None


@app.post("/demand")
def demand(request: DemandRequest) -> dict:
    trained = model_or_503("demand")
    expected = forecast(trained, [(r.lat, r.lon, r.minutesAgo) for r in request.requests],
                        request.at or datetime.now(timezone.utc))
    cells = []
    for cell, value in enumerate(expected):
        south, west, north, east = cell_bounds(cell)
        cells.append({"south": south, "west": west, "north": north, "east": east, "expected": round(float(value), 2)})
    return {"minutes": 15, "cells": cells}
