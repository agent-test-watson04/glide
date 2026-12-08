import math
import random
from datetime import datetime, timedelta

import joblib
from fastapi.testclient import TestClient

from app import main
from app.eta import IST, Ride, predict, train


def history(days=12, per_day=200):
    """A tiny city where evenings and one corner are slow."""
    random.seed(1)
    rides, actual = [], []
    for day in range(days):
        for _ in range(per_day):
            at = datetime(2026, 10, 1, tzinfo=IST) + timedelta(days=day, hours=random.uniform(0, 24))
            lat, route = random.uniform(13.03, 13.05), random.uniform(60, 600)
            factor = 1 + (0.8 if 17 <= at.hour < 20 else 0) + (0.5 if lat > 13.045 else 0)
            rides.append(Ride(at, lat, 80.23, 13.04, 80.24, route * 7, route))
            actual.append(route * factor * math.exp(random.gauss(0, 0.05)))
    return rides, actual


def test_learns_the_pattern_and_serves_it(tmp_path, monkeypatch):
    model, metrics = train(*history())
    assert metrics["modelErrorSeconds"] < metrics["hourTableErrorSeconds"] < metrics["routerErrorSeconds"]

    evening = Ride(datetime(2026, 11, 3, 18, tzinfo=IST), 13.035, 80.23, 13.04, 80.24, 2100, 300)
    noon = Ride(evening.at.replace(hour=12), 13.035, 80.23, 13.04, 80.24, 2100, 300)
    slow, normal = predict(model, [evening, noon])
    assert slow > normal * 1.4

    joblib.dump(model, tmp_path / "eta.joblib")
    monkeypatch.setenv("MODEL_DIR", str(tmp_path))
    main.load_model.cache_clear()
    leg = {"from": {"lat": 13.035, "lon": 80.23}, "to": {"lat": 13.04, "lon": 80.24},
           "distanceMeters": 2100, "routeSeconds": 300}
    reply = TestClient(main.app).post("/eta", json={"trips": [leg], "at": "2026-11-03T18:00:00+05:30"})
    assert reply.status_code == 200 and abs(reply.json()["etaSeconds"][0] - slow) < 1e-6


def test_says_so_when_untrained(tmp_path, monkeypatch):
    monkeypatch.setenv("MODEL_DIR", str(tmp_path))
    main.load_model.cache_clear()
    assert TestClient(main.app).post("/eta", json={"trips": []}).status_code == 503
    main.load_model.cache_clear()
