-- +goose Up
-- The oldest hash format implied 600000 iterations; writing the number down needs no password.
UPDATE users SET password_hash = 'pbkdf2-sha256$600000$' || substr(password_hash, length('pbkdf2-sha256$') + 1)
WHERE password_hash LIKE 'pbkdf2-sha256$%' AND password_hash NOT LIKE 'pbkdf2-sha256$%$%$%';
