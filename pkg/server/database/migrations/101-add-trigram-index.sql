-- Recreate notes_fts without the Ps/Pe categories, so that brackets separate
-- words: "(draft)" is indexed as "draft". Also add notes_trigram, a trigram
-- index used to match part of a word, such as "book" in "notebook".
DROP TRIGGER IF EXISTS notes_insert;
DROP TRIGGER IF EXISTS notes_delete;
DROP TRIGGER IF EXISTS notes_update;
DROP TABLE IF EXISTS notes_fts;

CREATE VIRTUAL TABLE notes_fts USING fts5(
    content=notes,
    body,
    tokenize="porter unicode61"
);
CREATE VIRTUAL TABLE notes_trigram USING fts5(
    content=notes,
    body,
    tokenize="trigram"
);

CREATE TRIGGER notes_insert AFTER INSERT ON notes BEGIN
    INSERT INTO notes_fts(rowid, body) VALUES (new.rowid, new.body);
    INSERT INTO notes_trigram(rowid, body) VALUES (new.rowid, new.body);
END;
CREATE TRIGGER notes_delete AFTER DELETE ON notes BEGIN
    INSERT INTO notes_fts(notes_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
    INSERT INTO notes_trigram(notes_trigram, rowid, body) VALUES ('delete', old.rowid, old.body);
END;
CREATE TRIGGER notes_update AFTER UPDATE ON notes BEGIN
    INSERT INTO notes_fts(notes_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
    INSERT INTO notes_trigram(notes_trigram, rowid, body) VALUES ('delete', old.rowid, old.body);
    INSERT INTO notes_fts(rowid, body) VALUES (new.rowid, new.body);
    INSERT INTO notes_trigram(rowid, body) VALUES (new.rowid, new.body);
END;

INSERT INTO notes_fts(notes_fts) VALUES ('rebuild');
INSERT INTO notes_trigram(notes_trigram) VALUES ('rebuild');
