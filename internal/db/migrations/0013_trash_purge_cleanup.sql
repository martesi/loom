-- A confirmed native purge commits these exact ownership checks with row
-- deletion. File cleanup starts only after that commit and is explicit on retry.
CREATE TABLE trash_purge_cleanup (
    image_id        INTEGER PRIMARY KEY,
    source_path     TEXT NOT NULL,
    source_identity TEXT NOT NULL,
    source_parent_identity TEXT NOT NULL,
    source_size     INTEGER NOT NULL,
    source_mtime_ns INTEGER NOT NULL,
    source_sha256   TEXT NOT NULL,
    source_done     INTEGER NOT NULL DEFAULT 0 CHECK (source_done IN (0, 1)),
    anchor_path     TEXT NOT NULL,
    anchor_identity TEXT NOT NULL,
    anchor_sha256   TEXT NOT NULL,
    repository_identity TEXT NOT NULL,
    cache_identity  TEXT NOT NULL
);
