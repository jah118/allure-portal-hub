-- +goose Up
-- Set for projects created without an account; cleared when a signed-in manager adopts or saves them.
ALTER TABLE projects ADD COLUMN anonymous INTEGER NOT NULL DEFAULT 0;
