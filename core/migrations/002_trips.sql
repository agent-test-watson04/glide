CREATE TABLE quotes (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id     uuid NOT NULL REFERENCES users (id),
    pickup_lat   double precision NOT NULL,
    pickup_lon   double precision NOT NULL,
    pickup_name  text NOT NULL DEFAULT '',
    dropoff_lat  double precision NOT NULL,
    dropoff_lon  double precision NOT NULL,
    dropoff_name text NOT NULL DEFAULT '',
    distance_m   integer NOT NULL,
    duration_s   integer NOT NULL,
    fare         integer NOT NULL,
    expires_at   timestamptz NOT NULL
);

CREATE TABLE trips (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- One quote books one trip, so a repeated request cannot book twice.
    quote_id         uuid NOT NULL UNIQUE REFERENCES quotes (id),
    rider_id         uuid NOT NULL REFERENCES users (id),
    driver_id        uuid REFERENCES users (id),
    status           text NOT NULL DEFAULT 'requested' CHECK (status IN
        ('requested','offered','accepted','arriving','in_progress','completed','cancelled','no_drivers')),
    offer_expires_at timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX one_active_trip_per_rider ON trips (rider_id)
    WHERE status NOT IN ('completed','cancelled','no_drivers');
CREATE UNIQUE INDEX one_active_trip_per_driver ON trips (driver_id)
    WHERE status IN ('offered','accepted','arriving','in_progress');

CREATE TABLE trip_events (
    id        bigserial PRIMARY KEY,
    trip_id   uuid NOT NULL REFERENCES trips (id),
    status    text NOT NULL,
    action    text NOT NULL,
    driver_id uuid,
    at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE payments (
    trip_id uuid PRIMARY KEY REFERENCES trips (id),
    amount  integer NOT NULL,
    paid_at timestamptz NOT NULL DEFAULT now()
);
