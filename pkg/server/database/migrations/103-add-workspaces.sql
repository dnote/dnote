-- Give every user a default workspace that takes over the user's sync state,
-- and put every book in it. Books and notes keep their usns, so clients keep
-- syncing incrementally.
INSERT INTO workspaces (uuid, user_id, name, max_usn, full_sync_before, created_at, updated_at)
SELECT lower(hex(randomblob(4))) || '-' || lower(hex(randomblob(2))) || '-4' ||
        substr(lower(hex(randomblob(2))), 2) || '-' ||
        substr('89ab', 1 + (abs(random()) % 4), 1) || substr(lower(hex(randomblob(2))), 2) || '-' ||
        lower(hex(randomblob(6))),
    users.id, 'default', users.max_usn, users.full_sync_before, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
FROM users
WHERE NOT EXISTS (
    SELECT 1 FROM workspaces WHERE workspaces.user_id = users.id AND workspaces.name = 'default'
);

UPDATE books
SET workspace_id = (
    SELECT workspaces.id FROM workspaces
    WHERE workspaces.user_id = books.user_id AND workspaces.name = 'default'
)
WHERE workspace_id IS NULL OR workspace_id = 0;
