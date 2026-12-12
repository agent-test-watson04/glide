CREATE TABLE saved_places (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    label      text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 30 AND label = btrim(label)),
    address    text NOT NULL CHECK (address <> '' AND address = btrim(address)),
    lat        double precision NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng        double precision NOT NULL CHECK (lng BETWEEN -180 AND 180),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX saved_places_by_rider ON saved_places (rider_id, created_at, id);
CREATE UNIQUE INDEX one_home_or_work_per_rider ON saved_places (rider_id, lower(label))
    WHERE lower(label) IN ('home', 'work');
