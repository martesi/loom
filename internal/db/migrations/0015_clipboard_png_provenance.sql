-- Bounded native posters may prove the exact PNG copied by MyGo Paste.
-- Leave previously imported files and unrelated copy modes ineligible.
ALTER TABLE import_file_ownership
    ADD COLUMN clipboard_png INTEGER NOT NULL DEFAULT 0 CHECK (clipboard_png IN (0, 1));
