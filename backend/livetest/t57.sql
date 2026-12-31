-- A month of a station: a track every four minutes, ten people listening, two in a hundred who leave every minute.
\set QUIET on
SELECT setseed(0.42);
INSERT INTO media (storage_id, unique_id, path, title, artist, genre, length)
  SELECT :storage, md5('t57' || n), 't57/' || n || '.mp3', 'Song ' || n, 'Artist ' || n, (ARRAY['Rock','Jazz','Pop'])[n % 3 + 1], 240 FROM generate_series(1, 100) n;
CREATE TEMP TABLE plays AS SELECT i, (1 + floor(random() * 100))::int AS n, date_trunc('hour', now()) - interval '30 days' + i * interval '4 minutes' AS at FROM generate_series(0, 10700) i;
INSERT INTO campaigns (station_id, name) VALUES (:station, 'Shop');
INSERT INTO song_histories (station_id, started_at, ended_at, song_id, media_id, playlist_id, title, artist, duration, listeners_start, listeners_end, visible, campaign_id)
  SELECT :station, p.at, p.at + interval '4 minutes', 's' || p.n, m.id, :playlist, m.title, m.artist, 240, 10, 10, true, CASE WHEN p.i % 40 = 0 THEN (SELECT max(id) FROM campaigns WHERE station_id = :station) END
  FROM plays p JOIN media m ON m.path = 't57/' || p.n || '.mp3' AND m.storage_id = :storage;
-- who leaves, at any moment of the track
INSERT INTO listeners (station_id, mount, kind, hash, device, started_at, ended_at)
  SELECT :station, 'radio.mp3', 'stream', md5(random()::text), 'mobile', p.at - interval '20 minutes', p.at + interval '6 seconds' + random() * interval '230 seconds'
  FROM plays p JOIN stations st ON st.id = :station CROSS JOIN LATERAL generate_series(1, floor(random() + 0.8 * CASE WHEN p.i % 40 = 0 THEN 2.5 WHEN p.n = 7 THEN 3 WHEN p.n = 8 THEN 0.1
    WHEN p.n % 3 = 0 AND extract(hour FROM p.at AT TIME ZONE st.timezone) = 9 THEN 0.2 ELSE 1 END)::int) g;
-- song 11: many lose the connection, and are back in ten seconds
CREATE TEMP TABLE lost AS SELECT md5(random()::text) AS hash, p.at + interval '100 seconds' + g * interval '3 seconds' AS at FROM plays p, generate_series(1, 4) g WHERE p.n = 11;
INSERT INTO listeners (station_id, mount, kind, hash, device, started_at, ended_at) SELECT :station, 'radio.mp3', 'stream', hash, 'mobile', at - interval '1 hour', at FROM lost;
INSERT INTO listeners (station_id, mount, kind, hash, device, started_at, ended_at) SELECT :station, 'radio.mp3', 'stream', hash, 'mobile', at + interval '10 seconds', NULL FROM lost;
-- song 12: the server was restarted three times while it was on
INSERT INTO listeners (station_id, mount, kind, hash, device, started_at, ended_at)
  SELECT :station, 'radio.mp3', 'stream', md5(random()::text), 'mobile', p.at - interval '1 hour', date_trunc('second', p.at) + interval '90.2 seconds' FROM (SELECT * FROM plays WHERE n = 12 LIMIT 5) p, generate_series(1, 10);
