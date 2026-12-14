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

-- Search. pg_trgm splits text into three-letter pieces, which works for Thai too
-- (Thai has no spaces between words, so word-based full-text search can't split it).
-- The GIN indexes make both substring matches (ILIKE '%คีย์บอร์ด%') and typo-tolerant
-- matches (word_similarity) fast without scanning every listing.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS listings_title_trgm_idx ON listings USING gin (title gin_trgm_ops);
CREATE INDEX IF NOT EXISTS listings_text_trgm_idx ON listings USING gin ((title || ' ' || description) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS listings_seller_idx ON listings (seller_id);

CREATE TABLE IF NOT EXISTS orders (
    id         BIGSERIAL PRIMARY KEY,
    listing_id BIGINT      NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    buyer_id   BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    message    TEXT        NOT NULL DEFAULT '',
    status     TEXT        NOT NULL DEFAULT 'pending'
               CONSTRAINT orders_status_check CHECK (status IN ('pending', 'accepted', 'rejected', 'cancelled', 'expired')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A buyer can have only one open (pending or accepted) request per listing.
CREATE UNIQUE INDEX IF NOT EXISTS orders_one_open_per_buyer
    ON orders (listing_id, buyer_id) WHERE status IN ('pending', 'accepted');
CREATE INDEX IF NOT EXISTS orders_buyer_idx ON orders (buyer_id);

-- 'expired': the seller didn't answer in time. Databases created before that status
-- existed get the wider CHECK here.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conname = 'orders_status_check' AND pg_get_constraintdef(oid) LIKE '%expired%') THEN
        ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_status_check;
        ALTER TABLE orders ADD CONSTRAINT orders_status_check
            CHECK (status IN ('pending', 'accepted', 'rejected', 'cancelled', 'expired'));
    END IF;
END $$;

-- The expiry job looks for old pending requests; this keeps that a small index read.
CREATE INDEX IF NOT EXISTS orders_pending_created_idx ON orders (created_at) WHERE status = 'pending';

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

-- Chat between the buyer and seller of one purchase request.
CREATE TABLE IF NOT EXISTS messages (
    id         BIGSERIAL PRIMARY KEY,
    order_id   BIGINT      NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    sender_id  BIGINT      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body       TEXT        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS messages_order_idx ON messages (order_id, id);
