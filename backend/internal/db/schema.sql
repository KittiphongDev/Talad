CREATE TABLE IF NOT EXISTS users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT        NOT NULL UNIQUE,
    password_hash TEXT        NOT NULL,
    display_name  TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS listings (
    id          BIGSERIAL PRIMARY KEY,
    seller_id   BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    price       INTEGER     NOT NULL CHECK (price >= 0),
    category    TEXT        NOT NULL,
    condition   TEXT        NOT NULL CHECK (condition IN ('new', 'like_new', 'good', 'fair')),
    image_url   TEXT        NOT NULL DEFAULT '',
    status      TEXT        NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'sold')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS listings_status_created_idx ON listings (status, created_at DESC);
CREATE INDEX IF NOT EXISTS listings_seller_idx ON listings (seller_id);

CREATE TABLE IF NOT EXISTS orders (
    id         BIGSERIAL PRIMARY KEY,
    listing_id BIGINT      NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    buyer_id   BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    message    TEXT        NOT NULL DEFAULT '',
    status     TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A buyer can have only one open (pending or accepted) request per listing.
CREATE UNIQUE INDEX IF NOT EXISTS orders_one_open_per_buyer
    ON orders (listing_id, buyer_id) WHERE status IN ('pending', 'accepted');
CREATE INDEX IF NOT EXISTS orders_buyer_idx ON orders (buyer_id);

-- Uploaded listing photos live in the database, so the API needs no writable disk
-- (serverless hosts such as Vercel only give functions a temporary filesystem).
CREATE TABLE IF NOT EXISTS images (
    name         TEXT        PRIMARY KEY,
    content_type TEXT        NOT NULL,
    data         BYTEA       NOT NULL,
    uploader_id  BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A small JPEG preview for listing grids. Photos uploaded before thumbnails
-- existed have none; it is made the first time someone asks for it.
ALTER TABLE images ADD COLUMN IF NOT EXISTS thumb BYTEA;
