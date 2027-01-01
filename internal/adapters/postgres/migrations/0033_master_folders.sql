-- F-86: master folders. The identifier is also in the folder itself (.graphorama/), so the same
-- folder can serve several portfolios: the key covers both columns.
CREATE TABLE master_folders (
    id           uuid NOT NULL,
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    name         text NOT NULL,
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (id, portfolio_id)
);
CREATE UNIQUE INDEX master_folders_name_key ON master_folders (portfolio_id, lower(name));

-- F-87: where a photo comes from. Never public.
CREATE TABLE photo_sources (
    photo_id        uuid NOT NULL,
    portfolio_id    uuid NOT NULL,
    export_digest   text NOT NULL,
    original_digest text NOT NULL,
    pushed_at       timestamptz NOT NULL,
    PRIMARY KEY (photo_id, portfolio_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE
);

-- Several places for a file: a NAS and the disk that serves as its copy, for example. Without a
-- master folder, the path is absolute. No index on the path: it can be longer than an index allows.
CREATE TABLE photo_locations (
    photo_id         uuid NOT NULL,
    portfolio_id     uuid NOT NULL,
    kind             text NOT NULL CHECK (kind IN ('export', 'original')),
    master_folder_id uuid,
    path             text NOT NULL,
    checked_at       timestamptz NOT NULL,
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photo_sources (photo_id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (master_folder_id, portfolio_id) REFERENCES master_folders (id, portfolio_id) ON DELETE CASCADE
);
CREATE INDEX photo_locations_photo_idx ON photo_locations (portfolio_id, photo_id);
CREATE INDEX photo_locations_master_idx ON photo_locations (portfolio_id, master_folder_id);
