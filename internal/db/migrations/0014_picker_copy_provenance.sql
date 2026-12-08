ALTER TABLE import_file_ownership
    ADD COLUMN picker_copy INTEGER NOT NULL DEFAULT 0 CHECK (picker_copy IN (0, 1));
