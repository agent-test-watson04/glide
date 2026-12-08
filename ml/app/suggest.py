"""Ranks where a rider is likely to go next, from their own past rides and what is popular."""

import math
import random
from collections import Counter
from dataclasses import dataclass
from datetime import datetime, timedelta

import numpy as np
from sklearn.linear_model import LogisticRegression

from app.eta import IST


@dataclass
class Visit:
    place: str
    at: datetime


def _weekend(at: datetime) -> bool:
    return at.astimezone(IST).weekday() >= 5


def _near_in_time(a: datetime, b: datetime) -> bool:
    gap = abs(a.astimezone(IST).hour - b.astimezone(IST).hour)
    return _weekend(a) == _weekend(b) and min(gap, 24 - gap) <= 2


def features(history: list[Visit], popularity: dict[str, float], candidates: list[str], at: datetime) -> np.ndarray:
    """One row per candidate: how often, how lately, at this time of day, and how popular."""
    total = Counter(v.place for v in history)
    recent: Counter = Counter()
    for v in history:
        recent[v.place] += math.exp(-max((at - v.at).total_seconds(), 0) / 86400 / 14)
    same_time = Counter(v.place for v in history if _near_in_time(v.at, at))
    visits, weight, slot = len(history) or 1, sum(recent.values()) or 1, sum(same_time.values()) or 1
    return np.array([[total[c] / visits, recent[c] / weight, same_time[c] / slot, math.log1p(total[c]),
                      math.log1p(same_time[c]), popularity.get(c, 0.0)] for c in candidates])


def rank(model, history: list[Visit], popularity: dict[str, float], at: datetime) -> list[str]:
    candidates = sorted(set(popularity) | {v.place for v in history})
    if not candidates:
        return []
    if not history:  # a new rider: popular places
        return sorted(candidates, key=lambda c: -popularity.get(c, 0))
    scores = model.decision_function(features(history, popularity, candidates, at))
    return [c for _, c in sorted(zip(-scores, candidates))]


def synthetic_riders(count=300, rides=60, seed=1):
    """Riders with habits: work on weekday mornings, home in the evening, favourites at weekends."""
    r = random.Random(seed)
    places = [f"p{i}" for i in range(60)]
    weights = [1 / (i + 1) for i in range(len(places))]  # a few places get most visits
    riders = []
    for _ in range(count):
        home, work, treat, gym = r.sample(places, 4)
        at = datetime(2026, 9, 1, tzinfo=IST)
        history = []
        for _ in range(rides):
            at += timedelta(days=r.choice([0, 1, 1, 2]))
            at = at.replace(hour=r.choice([8, 9, 13, 18, 19, 21]), minute=r.randrange(60))
            if r.random() < 0.25:
                place = r.choices(places, weights)[0]  # somewhere out of habit
            elif _weekend(at):
                place = treat if r.random() < 0.7 else home
            elif at.hour <= 9:
                place = work
            elif at.hour >= 18:
                place = home if r.random() < 0.75 else gym
            else:
                place = r.choice([treat, gym, work])
            history.append(Visit(place, at))
        riders.append(history)
    shares = {p: w / sum(weights) for p, w in zip(places, weights)}
    return riders, shares


def train(riders: list[list[Visit]], popularity: dict[str, float]):
    """Learns from each rider's earlier rides and is scored on their later ones."""
    popular = sorted(popularity, key=lambda p: -popularity[p])
    rows, labels, tests = [], [], []
    for history in riders:
        split = len(history) * 3 // 4
        for i in range(1, len(history)):
            past, visit = history[:i], history[i]
            if i >= split:
                tests.append((past, visit))
                continue
            candidates = sorted(set(popular[:10]) | {v.place for v in past})
            rows.append(features(past, popularity, candidates, visit.at))
            labels.extend(c == visit.place for c in candidates)
    model = LogisticRegression(max_iter=1000)
    model.fit(np.vstack(rows), labels)

    def hit_rate(guess) -> float:
        return sum(visit.place in guess(past, visit.at)[:3] for past, visit in tests) / len(tests)

    metrics = {
        "testRides": len(tests),
        "popularHitRate": hit_rate(lambda past, at: popular),
        "mostFrequentHitRate": hit_rate(lambda past, at: [p for p, _ in Counter(v.place for v in past).most_common()]),
        "modelHitRate": hit_rate(lambda past, at: rank(model, past, popularity, at)),
    }
    return model, metrics
