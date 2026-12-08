from datetime import datetime

import joblib
from fastapi.testclient import TestClient

from app import main
from app.eta import IST
from app.suggest import Visit, rank, synthetic_riders, train


def test_follows_habits_and_serves_them(tmp_path, monkeypatch):
    riders, popularity = synthetic_riders(count=60, rides=40)
    model, metrics = train(riders, popularity)
    assert metrics["modelHitRate"] > metrics["mostFrequentHitRate"] > metrics["popularHitRate"]

    # Work on weekday mornings, home in the evenings.
    history = [Visit("work", datetime(2026, 11, d, 9, tzinfo=IST)) for d in range(2, 7)]
    history += [Visit("home", datetime(2026, 11, d, 19, tzinfo=IST)) for d in range(2, 7)]
    popular = {"mall": 0.6}
    assert rank(model, history, popular, datetime(2026, 11, 9, 9, tzinfo=IST))[0] == "work"
    assert rank(model, history, popular, datetime(2026, 11, 9, 19, tzinfo=IST))[0] == "home"
    assert rank(model, [], {"a": 0.2, "b": 0.8}, datetime(2026, 11, 9, tzinfo=IST)) == ["b", "a"]

    joblib.dump(model, tmp_path / "suggest.joblib")
    monkeypatch.setenv("MODEL_DIR", str(tmp_path))
    main.load_model.cache_clear()
    reply = TestClient(main.app).post("/suggest", json={
        "visits": [{"place": "work", "at": "2026-11-02T09:00:00+05:30"}],
        "popular": {"mall": 0.6}, "at": "2026-11-09T09:00:00+05:30"})
    assert reply.json() == {"places": ["work", "mall"]}
    main.load_model.cache_clear()
