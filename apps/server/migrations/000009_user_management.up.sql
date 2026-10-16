CREATE TYPE user_role AS ENUM ('admin', 'user');

ALTER TABLE users
    ADD COLUMN role user_role NOT NULL DEFAULT 'user',
    ADD COLUMN password_reset_required boolean NOT NULL DEFAULT false;

UPDATE users
SET role = 'admin'
WHERE id = (SELECT id FROM users ORDER BY created_at, id LIMIT 1);

