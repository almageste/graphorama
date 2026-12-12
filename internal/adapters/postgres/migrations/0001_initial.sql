-- Initial schema (SPEC §8).
--
-- Rule F-51: every business table carries portfolio_id, and its unique indexes start with it.
-- References between business tables go through a composite foreign key (id, portfolio_id):
-- the database therefore refuses to link two different portfolios.
-- PostgreSQL 15 or later is required (ON DELETE SET NULL (column)).

CREATE TYPE membership_role   AS ENUM ('instance_admin', 'portfolio_admin');
CREATE TYPE photo_status      AS ENUM ('draft', 'published', 'hidden');
CREATE TYPE tag_source        AS ENUM ('manual', 'ai');
CREATE TYPE suggestion_status AS ENUM ('pending', 'accepted', 'rejected');
CREATE TYPE product_kind      AS ENUM ('print', 'object', 'book');
CREATE TYPE print_provider    AS ENUM ('manual', 'gelato', 'lulu');
CREATE TYPE order_status      AS ENUM ('paid', 'sent_to_lab', 'shipped', 'cancelled');

-- Portfolios (the tenants) and accounts: global to the instance.

CREATE TABLE portfolios (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug       text NOT NULL UNIQUE,
    name       text NOT NULL,
    hostnames  text[] NOT NULL DEFAULT '{}',
    settings   jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX portfolios_hostnames_idx ON portfolios USING gin (hostnames);

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    totp_secret   text,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    role         membership_role NOT NULL,
    PRIMARY KEY (portfolio_id, user_id)
);

CREATE TABLE api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    hash         text NOT NULL UNIQUE,
    label        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz
);
CREATE INDEX api_tokens_portfolio_idx ON api_tokens (portfolio_id);

-- Content of the gallery.

CREATE TABLE series (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id   uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    slug           text NOT NULL,
    title          text NOT NULL,
    description_md text,
    position       integer NOT NULL DEFAULT 0,
    UNIQUE (portfolio_id, slug),
    UNIQUE (id, portfolio_id)
);

CREATE TABLE tags (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    slug         text NOT NULL,
    label        text NOT NULL,
    UNIQUE (portfolio_id, slug),
    UNIQUE (id, portfolio_id)
);

CREATE TABLE photos (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id   uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    source_hash    text NOT NULL,
    slug           text NOT NULL,
    title          text NOT NULL,
    caption_md     text,
    taken_at       timestamptz,
    camera         text,
    lens           text,
    focal_mm       real,
    aperture       real,
    shutter        text,
    iso            integer,
    width          integer NOT NULL CHECK (width > 0),
    height         integer NOT NULL CHECK (height > 0),
    web_key_prefix text NOT NULL,
    print_key      text,
    status         photo_status NOT NULL DEFAULT 'draft',
    featured       boolean NOT NULL DEFAULT false,
    series_id      uuid,
    position       integer NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (portfolio_id, slug),
    UNIQUE (portfolio_id, source_hash),
    UNIQUE (id, portfolio_id),
    FOREIGN KEY (series_id, portfolio_id) REFERENCES series (id, portfolio_id)
        ON DELETE SET NULL (series_id)
);
CREATE INDEX photos_portfolio_status_idx ON photos (portfolio_id, status);

CREATE TABLE photo_tags (
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id     uuid NOT NULL,
    tag_id       uuid NOT NULL,
    source       tag_source NOT NULL DEFAULT 'manual',
    accepted_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (photo_id, tag_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (tag_id, portfolio_id) REFERENCES tags (id, portfolio_id) ON DELETE CASCADE
);
CREATE INDEX photo_tags_tag_idx ON photo_tags (portfolio_id, tag_id);

CREATE TABLE tag_suggestions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id    uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id        uuid NOT NULL,
    label           text NOT NULL,
    existing_tag_id uuid,
    confidence      numeric(4, 3) NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    provider        text NOT NULL,
    model           text NOT NULL,
    status          suggestion_status NOT NULL DEFAULT 'pending',
    created_at      timestamptz NOT NULL DEFAULT now(),
    decided_at      timestamptz,
    -- F-37: a rejected suggestion is not proposed again for this photo.
    UNIQUE (portfolio_id, photo_id, label),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (existing_tag_id, portfolio_id) REFERENCES tags (id, portfolio_id)
        ON DELETE SET NULL (existing_tag_id)
);
CREATE INDEX tag_suggestions_pending_idx ON tag_suggestions (portfolio_id, status);

-- Sales.

CREATE TABLE products (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    kind         product_kind NOT NULL,
    label        text NOT NULL,
    provider     print_provider NOT NULL DEFAULT 'manual',
    provider_ref text,
    price_cents  integer NOT NULL CHECK (price_cents >= 0),
    currency     text NOT NULL DEFAULT 'EUR',
    active       boolean NOT NULL DEFAULT true,
    UNIQUE (id, portfolio_id)
);

CREATE TABLE photo_products (
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id     uuid NOT NULL,
    product_id   uuid NOT NULL,
    PRIMARY KEY (photo_id, product_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id) ON DELETE CASCADE
);

CREATE TABLE orders (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    portfolio_id       uuid NOT NULL REFERENCES portfolios ON DELETE RESTRICT,
    photo_id           uuid NOT NULL,
    product_id         uuid NOT NULL,
    quantity           integer NOT NULL DEFAULT 1 CHECK (quantity > 0),
    amount_cents       integer NOT NULL,
    currency           text NOT NULL,
    payment_provider   text NOT NULL,
    payment_ref        text NOT NULL,
    customer_name      text NOT NULL,
    customer_email     text NOT NULL,
    shipping_address   jsonb NOT NULL,
    status             order_status NOT NULL DEFAULT 'paid',
    print_provider_ref text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    -- S-06: idempotent processing of the payment webhooks.
    UNIQUE (payment_provider, payment_ref),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE RESTRICT,
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id) ON DELETE RESTRICT
);
CREATE INDEX orders_portfolio_status_idx ON orders (portfolio_id, status);
