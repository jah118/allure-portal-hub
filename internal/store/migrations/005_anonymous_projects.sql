-- +goose Up
-- Set for projects created without an account; cleared when a signed-in manager saves the settings.
ALTER TABLE projects ADD COLUMN anonymous INTEGER NOT NULL DEFAULT 0;
