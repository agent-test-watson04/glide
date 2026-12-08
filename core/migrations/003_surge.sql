-- The surge is stored with the quote, so the price a rider saw is the price they pay.
ALTER TABLE quotes ADD COLUMN surge_percent integer NOT NULL DEFAULT 100 CHECK (surge_percent BETWEEN 100 AND 200);
