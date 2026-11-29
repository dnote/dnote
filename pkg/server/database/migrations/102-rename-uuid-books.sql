-- Rename books named like a uuid, which is no longer a valid book name, by
-- appending "_1". Give each renamed book a new usn so that clients sync it.
UPDATE books
SET label = label || '_1',
    usn = renamed.new_usn
FROM (
    SELECT books.id,
        users.max_usn + ROW_NUMBER() OVER (PARTITION BY books.user_id ORDER BY books.id) AS new_usn
    FROM books
    INNER JOIN users ON users.id = books.user_id
    WHERE books.deleted = false
        AND books.label GLOB '[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]-[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]-[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]-[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]-[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]'
) AS renamed
WHERE books.id = renamed.id;

UPDATE users
SET max_usn = (SELECT MAX(usn) FROM books WHERE books.user_id = users.id)
WHERE max_usn < (SELECT MAX(usn) FROM books WHERE books.user_id = users.id);
