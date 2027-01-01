-- Two months of a station, made up: in the last one that is over 300 people come back every ten days for an hour in the evening,
-- thirty a day; in the one before they were 200, twenty a day. Of a month still older only the number of listeners is left.
\set QUIET on
CREATE TEMP TABLE m AS SELECT timezone AS zone, date_trunc('month', now() AT TIME ZONE timezone) - interval '1 month' AS a FROM stations WHERE id = :station;
CREATE TEMP TABLE d AS SELECT g AS day, row_number() OVER (ORDER BY g)::int AS n, g >= a AS last FROM m, generate_series(a - interval '1 month', a + interval '1 month' - interval '1 day', interval '1 day') g;
INSERT INTO media (storage_id, unique_id, path, title, artist, genre, length) SELECT :storage, md5('t78' || n), 't78/' || n || '.mp3', 'Song ' || n, 'Artist ' || n, 'Pop', 240 FROM generate_series(1, 40) n;
-- A track every four minutes. Song 7 is on every evening at 21:24.
CREATE TEMP TABLE plays AS SELECT (d.day + i * interval '4 minutes') AT TIME ZONE m.zone AS at, i, CASE WHEN i = 321 THEN 7 ELSE (d.n * 360 + i) % 33 + 8 END AS n, d.last FROM m, d, generate_series(0, 359) i;
INSERT INTO song_histories (station_id, started_at, ended_at, song_id, media_id, playlist_id, title, artist, duration, listeners_start, listeners_end, visible)
  SELECT :station, p.at, p.at + interval '4 minutes', 's' || p.n, x.id, CASE WHEN p.i >= 300 THEN :evening ELSE :playlist END, x.title, x.artist, 240, CASE WHEN p.i BETWEEN 300 AND 330 THEN 25 ELSE 0 END, CASE WHEN p.i BETWEEN 300 AND 330 THEN 25 ELSE 0 END, true
  FROM plays p JOIN media x ON x.path = 't78/' || p.n || '.mp3' AND x.storage_id = :storage;
-- Everybody listens for one hour. One in three leaves while Song 7 is on, the others a few at a time between nine and ten.
INSERT INTO listeners (station_id, mount, kind, ip, hash, country, city, client, os, device, started_at, ended_at)
  SELECT :station, 'radio.mp3', 'stream', '203.0.113.' || p % 250, md5('t78' || p), CASE WHEN p = 150 THEN 'FR' WHEN p % 100 = 0 THEN 'CH' ELSE 'IT' END, CASE WHEN p = 150 THEN 'Lyon' WHEN p % 100 = 0 THEN 'Lugano' ELSE (ARRAY['Roma','Milano','Torino'])[p % 3 + 1] END,
    'Chrome', 'Android', CASE WHEN p % 5 = 0 THEN 'speaker' ELSE 'mobile' END, x.at - interval '1 hour', x.at
  FROM m, d, LATERAL generate_series(1, CASE WHEN d.last THEN 30 ELSE 20 END) k, LATERAL (SELECT k * 10 - d.n % 10 AS p) y,
    LATERAL (SELECT (d.day + interval '21 hours' + CASE WHEN k % 3 = 0 THEN interval '24 minutes' + k * interval '7 seconds' ELSE k * interval '97 seconds' END) AT TIME ZONE m.zone AS at) x;
-- The sponsors: one in the evening, one when nobody is there.
INSERT INTO song_histories (station_id, started_at, ended_at, song_id, title, artist, duration, listeners_start, listeners_end, visible, campaign_id)
  SELECT :station, (d.day + interval '20 hours 50 minutes') AT TIME ZONE m.zone, (d.day + interval '20 hours 50 minutes 30 seconds') AT TIME ZONE m.zone, 'ad', 'The shop', '', 30, 20, 20, false, :shop FROM m, d WHERE d.last
  UNION ALL SELECT :station, (d.day + interval '12 hours') AT TIME ZONE m.zone, (d.day + interval '12 hours 20 seconds') AT TIME ZONE m.zone, 'ad2', 'The secret rival', '', 20, 0, 0, false, :rival FROM m, d WHERE d.last;
-- What is counted every minute, for these two months and for the one before.
INSERT INTO analytics (station_id, period, moment, min, max, avg, unique_listeners, samples)
  SELECT :station, 'hour', g AT TIME ZONE m.zone, 0, CASE WHEN extract(hour FROM g) = 20 THEN 30 ELSE 0 END, CASE WHEN extract(hour FROM g) = 20 THEN CASE WHEN extract(dow FROM g) = 6 THEN 24 ELSE 20 END ELSE 0 END, 0, 60
  FROM m, generate_series(m.a - interval '2 months', m.a + interval '1 month' - interval '1 hour', interval '1 hour') g;
UPDATE analytics SET max = 77 FROM m WHERE station_id = :station AND moment = (m.a + interval '12 days 20 hours') AT TIME ZONE m.zone;
INSERT INTO viewer_samples (station_id, kind, ref_id, moment, platform, name, max, avg, samples) SELECT :station, 'live', 1, (m.a + interval '5 days 15 hours') AT TIME ZONE m.zone, 'youtube', 'The big live', 12, 6, 60 FROM m;
-- The automatic sending was on when the month ended, and the server was off that morning.
INSERT INTO month_posts (station_id, enabled, mails, telegram, locale, key, hash, last) VALUES (:station, true, '["boss@example.test"]', true, '', '', '', '') ON CONFLICT (station_id) DO UPDATE SET last = '', enabled = true;
