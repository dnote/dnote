-- note_field_values indexes note fields for queries: one row per string
-- value or list item. notes.fields is the source of truth (the column is
-- added by the model); this table is derived from it by triggers and can be
-- rebuilt from it at any time. Invalid JSON in notes.fields indexes nothing
-- rather than failing the write.
CREATE TABLE IF NOT EXISTS note_field_values (
    note_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_note_field_values_key_value ON note_field_values(key, value);
CREATE INDEX IF NOT EXISTS idx_note_field_values_note_id ON note_field_values(note_id);

CREATE TRIGGER IF NOT EXISTS notes_fields_insert AFTER INSERT ON notes BEGIN
    INSERT INTO note_field_values(note_id, key, value)
        SELECT new.id, f.key, f.value FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f WHERE f.type = 'text';
    INSERT INTO note_field_values(note_id, key, value)
        SELECT new.id, f.key, i.value FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f, json_each(f.value) AS i
        WHERE f.type = 'array';
END;
CREATE TRIGGER IF NOT EXISTS notes_fields_update AFTER UPDATE OF fields ON notes BEGIN
    DELETE FROM note_field_values WHERE note_id = old.id;
    INSERT INTO note_field_values(note_id, key, value)
        SELECT new.id, f.key, f.value FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f WHERE f.type = 'text';
    INSERT INTO note_field_values(note_id, key, value)
        SELECT new.id, f.key, i.value FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f, json_each(f.value) AS i
        WHERE f.type = 'array';
END;
CREATE TRIGGER IF NOT EXISTS notes_fields_delete AFTER DELETE ON notes BEGIN
    DELETE FROM note_field_values WHERE note_id = old.id;
END;

-- Index the fields of existing notes (none before this migration, but keep
-- the migration correct for any data).
DELETE FROM note_field_values;
INSERT INTO note_field_values(note_id, key, value)
    SELECT notes.id, f.key, f.value FROM notes, json_each(CASE WHEN json_valid(notes.fields) THEN notes.fields ELSE '{}' END) AS f WHERE f.type = 'text';
INSERT INTO note_field_values(note_id, key, value)
    SELECT notes.id, f.key, i.value FROM notes, json_each(CASE WHEN json_valid(notes.fields) THEN notes.fields ELSE '{}' END) AS f, json_each(f.value) AS i
    WHERE f.type = 'array';
