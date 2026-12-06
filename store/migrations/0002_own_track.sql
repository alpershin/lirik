-- +goose Up
ALTER TABLE lyrics_own ADD COLUMN album TEXT NOT NULL DEFAULT '';
ALTER TABLE lyrics_own ADD COLUMN audio_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lyrics_own ADD COLUMN link TEXT NOT NULL DEFAULT '';
ALTER TABLE lyrics_own ADD COLUMN player TEXT NOT NULL DEFAULT '';

CREATE TEMP TABLE heard AS
SELECT o.key, h.album, h.audio_ms, h.link, h.player FROM lyrics_own o
JOIN (
	SELECT title, album, duration_ms, audio_ms, link, player, started_at AS at FROM plays WHERE link != ''
	UNION ALL
	SELECT title, album, duration_ms, audio_ms, link, player, at FROM lyrics_list WHERE link != ''
) h ON lower(trim(h.title)) = lower(trim(o.title)) AND o.duration_ms > 0 AND abs(h.duration_ms - o.duration_ms) <= 2000
ORDER BY h.at DESC;

UPDATE lyrics_own SET (album, audio_ms, link, player) = (SELECT album, audio_ms, link, player FROM heard WHERE heard.key = lyrics_own.key ORDER BY heard.rowid LIMIT 1)
WHERE key IN (SELECT key FROM heard);

DROP TABLE heard;

-- +goose Down
ALTER TABLE lyrics_own DROP COLUMN player;
ALTER TABLE lyrics_own DROP COLUMN link;
ALTER TABLE lyrics_own DROP COLUMN audio_ms;
ALTER TABLE lyrics_own DROP COLUMN album;
