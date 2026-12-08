"""Forecasts ride requests in each part of town for the next 15 minutes.

The city is simulated, so `day_counts` is its demand: it supplies the history to learn
from and, when the app runs, the background riders that your own bookings add to.
"""

import math
from datetime import date, datetime, timedelta
from functools import lru_cache

import numpy as np
from sklearn.ensemble import HistGradientBoostingRegressor

from app.eta import IST

SOUTH, WEST, NORTH, EAST = 13.028, 80.220, 13.054, 80.247  # the mapped part of T. Nagar
SIDE = 5  # a 5 x 5 grid, cells about 580 m across
CELLS = SIDE * SIDE
SLOTS = 96  # quarter hours in a day
FIRST_DAY = date(2026, 10, 1)
_MARKET = (13.0405, 80.2330)


def cell_bounds(cell: int) -> tuple[float, float, float, float]:
    row, col = divmod(cell, SIDE)
    height, width = (NORTH - SOUTH) / SIDE, (EAST - WEST) / SIDE
    return SOUTH + row * height, WEST + col * width, SOUTH + (row + 1) * height, WEST + (col + 1) * width


def cell_of(lat: float, lon: float) -> int | None:
    if not (SOUTH <= lat <= NORTH and WEST <= lon <= EAST):
        return None
    row = min(int((lat - SOUTH) / (NORTH - SOUTH) * SIDE), SIDE - 1)
    col = min(int((lon - WEST) / (EAST - WEST) * SIDE), SIDE - 1)
    return row * SIDE + col


def _pull() -> np.ndarray:
    """How busy each cell is by nature: busiest around the market."""
    result = []
    for cell in range(CELLS):
        south, west, north, east = cell_bounds(cell)
        away = math.hypot((south + north) / 2 - _MARKET[0], (west + east) / 2 - _MARKET[1]) * 111_000
        result.append(0.35 + 2.2 * math.exp(-((away / 700) ** 2)))
    return np.array(result)


@lru_cache(maxsize=400)
def day_counts(day: date) -> np.ndarray:
    """Requests per quarter hour and cell. The same date always gives the same day."""
    random = np.random.default_rng(day.toordinal())
    hours = np.arange(SLOTS) / 4
    peak = lambda centre, width: np.exp(-(((hours - centre) / width) ** 2))  # noqa: E731
    weekend = day.weekday() >= 5
    curve = 0.12 + (0.5 if weekend else 1.5) * peak(9, 1.5) + 0.7 * peak(13, 2.5) + 1.7 * peak(18.5, 2.2)
    pull = _pull()
    rates = np.outer(curve, pull)
    if weekend:
        rates += np.outer(1.5 * peak(17, 3), np.where(pull > 1.2, pull, 0))
    # Some days are busier than others, and so are some spells within a day (rain, a sale).
    mood = random.lognormal(0, 0.2)
    spells = np.repeat(random.lognormal(0, 0.3, size=(SLOTS // 8, CELLS)), 8, axis=0)
    rates = rates * mood * spells
    # Sudden local rushes (a show ends, a shop sale): once one starts, it tends to go on.
    for _ in range(random.poisson(6)):
        start, length = random.integers(0, SLOTS - 4), random.integers(4, 10)
        rates[start:start + length, random.integers(CELLS)] += random.uniform(3, 30)
    counts = random.poisson(rates)
    counts.setflags(write=False)
    return counts


def _rows(slot: int, weekday: int, usual: np.ndarray, usual_before: np.ndarray,
          last_week: np.ndarray, last15: np.ndarray, last60: np.ndarray) -> np.ndarray:
    """One row per cell for the quarter hour `slot`."""
    cells = np.arange(CELLS)
    mood = last60.sum() / max(usual_before.sum(), 1)  # is the whole city busier than usual?
    return np.column_stack([
        cells // SIDE, cells % SIDE, np.full(CELLS, slot), np.full(CELLS, weekday),
        usual, usual_before, last_week, last15, last60, np.full(CELLS, mood),
    ])


def _history(days: int) -> list[np.ndarray]:
    return [day_counts(FIRST_DAY + timedelta(days=d)) for d in range(days)]


def train(days: int = 56):
    """Learns from earlier weeks and is scored on the last two, which it never saw."""
    counts = _history(days)
    first_train, first_test = 21, days - 14
    rows, targets = [], []
    tests: list[tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]] = []
    for d in range(first_train, days):
        weekday = (FIRST_DAY + timedelta(days=d)).weekday()
        usual = np.mean([counts[p] for p in range(d - 7, -1, -7)], axis=0)  # same weekday, past weeks
        for slot in range(4, SLOTS):
            row = _rows(slot, weekday, usual[slot], usual[slot - 4:slot].sum(axis=0), counts[d - 7][slot],
                        counts[d][slot - 1], counts[d][slot - 4:slot].sum(axis=0))
            if d < first_test:
                rows.append(row)
                targets.append(counts[d][slot])
            else:
                tests.append((row, counts[d][slot], counts[d - 7][slot], usual[slot]))

    model = HistGradientBoostingRegressor(loss="poisson", max_iter=300, learning_rate=0.05, random_state=0)
    model.fit(np.vstack(rows), np.concatenate(targets))
    actual = np.concatenate([t[1] for t in tests])

    def error(predicted: np.ndarray) -> float:
        return float(np.mean(np.abs(predicted - actual)))

    metrics = {
        "testForecasts": int(actual.size),
        "lastWeekError": error(np.concatenate([t[2] for t in tests])),
        "pastAverageError": error(np.concatenate([t[3] for t in tests])),
        "modelError": error(model.predict(np.vstack([t[0] for t in tests]))),
    }
    usual_by_weekday = np.array([
        np.mean([counts[d] for d in range(days) if (FIRST_DAY + timedelta(days=d)).weekday() == w], axis=0)
        for w in range(7)
    ])
    return {"model": model, "usual": usual_by_weekday}, metrics


def forecast(trained: dict, requests: list[tuple[float, float, float]], at: datetime) -> np.ndarray:
    """Expected requests per cell. `requests` are real ones: (lat, lon, minutes ago)."""
    local = at.astimezone(IST)
    slot = local.hour * 4 + local.minute // 15
    today = local.date()

    def background(back: int) -> np.ndarray:
        day, index = (today, slot - back) if slot >= back else (today - timedelta(days=1), slot - back + SLOTS)
        return day_counts(day)[index]

    last15 = background(1).astype(float)
    last60 = sum(background(b) for b in range(1, 5)).astype(float)
    for lat, lon, minutes_ago in requests:
        cell = cell_of(lat, lon)
        if cell is not None and 0 <= minutes_ago <= 60:
            last60[cell] += 1
            if minutes_ago <= 15:
                last15[cell] += 1
    usual = trained["usual"][local.weekday()]
    usual_before = sum(usual[(slot - b) % SLOTS] for b in range(1, 5))
    rows = _rows(slot, local.weekday(), usual[slot], usual_before, day_counts(today - timedelta(days=7))[slot], last15, last60)
    return trained["model"].predict(rows)
