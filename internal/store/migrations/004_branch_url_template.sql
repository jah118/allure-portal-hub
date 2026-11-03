-- +goose Up
ALTER TABLE projects ADD COLUMN branch_url_template TEXT NOT NULL DEFAULT '';
