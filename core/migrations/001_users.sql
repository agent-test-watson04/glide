CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    name          text NOT NULL,
    role          text NOT NULL CHECK (role IN ('rider', 'driver')),
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE drivers (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    vehicle text NOT NULL,
    plate   text NOT NULL UNIQUE
);
