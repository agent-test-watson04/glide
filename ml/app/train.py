"""python -m app.train history.csv --out models"""

import argparse
import csv
import json
import sys
from datetime import datetime
from pathlib import Path

import joblib

from app import demand, suggest
from app.eta import Ride, train


def read(path: str) -> tuple[list[Ride], list[float]]:
    rides, actual = [], []
    with open(path, newline="") as file:
        for row in csv.DictReader(file):
            rides.append(Ride(datetime.fromisoformat(row["at"]), *(float(row[k]) for k in
                              ("from_lat", "from_lon", "to_lat", "to_lon", "distance_m", "route_s"))))
            actual.append(float(row["actual_s"]))
    return rides, actual


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("history")
    parser.add_argument("--out", default="models")
    args = parser.parse_args()

    model, metrics = train(*read(args.history))
    print("Average error on later, unseen days: "
          f"router {metrics['routerErrorSeconds']:.0f}s, hour table {metrics['hourTableErrorSeconds']:.0f}s, "
          f"model {metrics['modelErrorSeconds']:.0f}s ({metrics['testRides']} rides)")
    if metrics["modelErrorSeconds"] >= min(metrics["routerErrorSeconds"], metrics["hourTableErrorSeconds"]):
        sys.exit("The model does not beat the baselines; not saving it.")
    out = Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    joblib.dump(model, out / "eta.joblib")
    (out / "eta.json").write_text(json.dumps(metrics, indent=2))

    model, metrics = suggest.train(*suggest.synthetic_riders())
    print("Next destination in the top 3 on later rides: "
          f"most popular {metrics['popularHitRate']:.0%}, my most frequent {metrics['mostFrequentHitRate']:.0%}, "
          f"model {metrics['modelHitRate']:.0%} ({metrics['testRides']} rides)")
    if metrics["modelHitRate"] <= metrics["popularHitRate"]:
        sys.exit("Suggestions do not beat most popular; not saving them.")
    joblib.dump(model, out / "suggest.joblib")
    (out / "suggest.json").write_text(json.dumps(metrics, indent=2))

    model, metrics = demand.train()
    print("Requests per area, next 15 minutes, average miss on later weeks: "
          f"same time last week {metrics['lastWeekError']:.2f}, past average {metrics['pastAverageError']:.2f}, "
          f"model {metrics['modelError']:.2f} ({metrics['testForecasts']} forecasts)")
    if metrics["modelError"] >= min(metrics["lastWeekError"], metrics["pastAverageError"]):
        sys.exit("The demand forecast does not beat the baselines; not saving it.")
    joblib.dump(model, out / "demand.joblib")
    (out / "demand.json").write_text(json.dumps(metrics, indent=2))


if __name__ == "__main__":
    main()
