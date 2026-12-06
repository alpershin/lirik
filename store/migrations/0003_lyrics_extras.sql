-- +goose Up
CREATE TABLE lyrics_extras (
	key TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	artist TEXT NOT NULL,
	extras TEXT NOT NULL,
	own INTEGER NOT NULL DEFAULT 0,
	made_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE lyrics_extras;
