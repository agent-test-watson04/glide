from datetime import datetime

import joblib
from fastapi.testclient import TestClient

from app import main
from app.demand import CELLS, cell_bounds, cell_of, forecast, train
from app.eta import IST


def test_beats_last_week_and_reacts_to_requests(tmp_path, monkeypatch):
    trained, metrics = train()
    assert metrics["modelError"] < metrics["pastAverageError"] < metrics["lastWeekError"]

    for cell in range(CELLS):  # cells and points agree
        south, west, north, east = cell_bounds(cell)
        assert cell_of((south + north) / 2, (west + east) / 2) == cell
    assert cell_of(12.9, 80.1) is None

    at = datetime(2026, 12, 8, 18, 0, tzinfo=IST)
    corner = (13.029, 80.221)  # a quiet part of town
    quiet = forecast(trained, [], at)
    rush = forecast(trained, [(*corner, 5.0)] * 25, at)
    cell = cell_of(*corner)
    assert rush[cell] > 8 > 2 * quiet[cell]
    assert quiet.max() > forecast(trained, [], at.replace(hour=3)).max()

    joblib.dump(trained, tmp_path / "demand.joblib")
    monkeypatch.setenv("MODEL_DIR", str(tmp_path))
    main.load_model.cache_clear()
    reply = TestClient(main.app).post("/demand", json={"requests": [], "at": at.isoformat()}).json()
    assert len(reply["cells"]) == CELLS and reply["minutes"] == 15
    assert {"south", "west", "north", "east", "expected"} <= set(reply["cells"][0])
    main.load_model.cache_clear()
