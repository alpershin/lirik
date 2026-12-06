-- +goose Up
CREATE TABLE sources (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL,
	label TEXT NOT NULL,
	config TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);

CREATE TABLE source_kv (
	source_id INTEGER NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY (source_id, key)
);

CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE tokens (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	hash TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL,
	used_at INTEGER
);

CREATE TABLE lyrics (
	key TEXT PRIMARY KEY,
	lyrics TEXT,
	fetched_at INTEGER NOT NULL
);

CREATE TABLE lyrics_own (
	key TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	artist TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	lyrics TEXT NOT NULL,
	set_at INTEGER NOT NULL
);

CREATE TABLE lyrics_list (
	id INTEGER PRIMARY KEY,
	title TEXT NOT NULL,
	artist TEXT NOT NULL,
	album TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	audio_ms INTEGER NOT NULL,
	link TEXT NOT NULL,
	player TEXT NOT NULL,
	problem TEXT NOT NULL,
	note TEXT NOT NULL,
	at_ms INTEGER,
	shown TEXT,
	by TEXT NOT NULL,
	at INTEGER NOT NULL,
	resolved_at INTEGER,
	resolved_by TEXT NOT NULL DEFAULT '',
	resolution TEXT NOT NULL DEFAULT ''
);
CREATE INDEX lyrics_list_open ON lyrics_list (resolved_at);

CREATE TABLE plays (
	id INTEGER PRIMARY KEY,
	source_id INTEGER NOT NULL,
	source_kind TEXT NOT NULL,
	session TEXT NOT NULL,
	player TEXT NOT NULL,
	device TEXT NOT NULL,
	device_kind TEXT NOT NULL,
	track_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	artists TEXT NOT NULL,
	album TEXT NOT NULL,
	duration_ms INTEGER NOT NULL,
	audio_ms INTEGER NOT NULL,
	isrc TEXT NOT NULL,
	link TEXT NOT NULL,
	art TEXT NOT NULL,
	from_kind TEXT NOT NULL,
	from_name TEXT NOT NULL,
	from_link TEXT NOT NULL,
	shuffle INTEGER,
	repeat TEXT NOT NULL,
	volume INTEGER,
	started_at INTEGER NOT NULL,
	last_seen_at INTEGER NOT NULL,
	ended_at INTEGER,
	listened_ms INTEGER NOT NULL,
	start_position_ms INTEGER NOT NULL,
	max_position_ms INTEGER NOT NULL,
	pauses INTEGER NOT NULL,
	seeks INTEGER NOT NULL
);
CREATE INDEX plays_started ON plays (started_at);

-- +goose Down
DROP TABLE plays;
DROP TABLE lyrics_list;
DROP TABLE lyrics_own;
DROP TABLE lyrics;
DROP TABLE tokens;
DROP TABLE settings;
DROP TABLE source_kv;
DROP TABLE sources;
