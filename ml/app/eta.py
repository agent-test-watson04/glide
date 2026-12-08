"""Predicts how long a ride really takes, as a correction to the router's estimate."""

import math
from collections import defaultdict
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from statistics import median

import numpy as np
from sklearn.ensemble import HistGradientBoostingRegressor

IST = timezone(timedelta(hours=5, minutes=30))
# A model must never claim a ride is far faster or slower than the roads allow.
LOWEST, HIGHEST = 0.5, 4.0


@dataclass
class Ride:
    at: datetime
    from_lat: float
    from_lon: float
    to_lat: float
    to_lon: float
    distance_m: float
    route_s: float


def features(rides: list[Ride]) -> np.ndarray:
    rows = []
    for r in rides:
        local = r.at.astimezone(IST)
        rows.append([r.route_s, r.distance_m, r.from_lat, r.from_lon, r.to_lat, r.to_lon,
                     local.hour + local.minute / 60, local.weekday()])
    return np.array(rows)


def predict(model, rides: list[Ride]) -> list[float]:
    factors = np.clip(np.exp(model.predict(features(rides))), LOWEST, HIGHEST)
    return [float(r.route_s * f) for r, f in zip(rides, factors)]


def _slot(ride: Ride) -> tuple[bool, int]:
    local = ride.at.astimezone(IST)
    return local.weekday() >= 5, local.hour


def train(rides: list[Ride], actual: list[float]):
    """Fits on the earlier days and scores on the later ones, which the model never saw."""
    days = sorted({r.at.astimezone(IST).date() for r in rides})
    if len(days) < 8:
        raise ValueError("need at least 8 days of history")
    first_test_day = days[len(days) * 3 // 4]
    past = [i for i, r in enumerate(rides) if r.at.astimezone(IST).date() < first_test_day]
    later = [i for i, r in enumerate(rides) if r.at.astimezone(IST).date() >= first_test_day]

    ratios = [math.log(actual[i] / rides[i].route_s) for i in past]
    model = HistGradientBoostingRegressor(max_iter=300, learning_rate=0.05, random_state=0)
    model.fit(features([rides[i] for i in past]), ratios)

    # Baselines to beat: the router alone, and a simple table of typical delay by hour.
    by_slot = defaultdict(list)
    for i, ratio in zip(past, ratios):
        by_slot[_slot(rides[i])].append(ratio)
    typical = median(ratios)
    table = {slot: median(values) for slot, values in by_slot.items()}

    def error(predicted: list[float]) -> float:
        return float(np.mean([abs(p - actual[i]) for p, i in zip(predicted, later)]))

    metrics = {
        "trainRides": len(past),
        "testRides": len(later),
        "routerErrorSeconds": error([rides[i].route_s for i in later]),
        "hourTableErrorSeconds": error([rides[i].route_s * math.exp(table.get(_slot(rides[i]), typical)) for i in later]),
        "modelErrorSeconds": error(predict(model, [rides[i] for i in later])),
    }
    return model, metrics
