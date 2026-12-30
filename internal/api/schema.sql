PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS agents (
 id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, token_hash BLOB UNIQUE NOT NULL,
 host TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '', last_seen INTEGER NOT NULL DEFAULT 0, issue TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sources (
 id INTEGER PRIMARY KEY, agent_id INTEGER NOT NULL REFERENCES agents(id),
 kind TEXT NOT NULL CHECK(kind IN ('service','docker')), key TEXT NOT NULL,
 name TEXT NOT NULL, detail TEXT NOT NULL, state TEXT NOT NULL,
 present INTEGER NOT NULL DEFAULT 1, tracked INTEGER NOT NULL DEFAULT 0,
 since INTEGER NOT NULL DEFAULT 0, cursor INTEGER NOT NULL DEFAULT 0,
 issue TEXT NOT NULL DEFAULT '', rule TEXT NOT NULL DEFAULT '',
 UNIQUE(agent_id,kind,key)
);
CREATE TABLE IF NOT EXISTS logs (
 id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES sources(id),
 uid TEXT NOT NULL, time INTEGER NOT NULL, level TEXT NOT NULL, message TEXT NOT NULL,
 UNIQUE(source_id,uid)
);
CREATE INDEX IF NOT EXISTS logs_time ON logs(time,level);
CREATE INDEX IF NOT EXISTS logs_source ON logs(source_id,id);
CREATE TABLE IF NOT EXISTS alarms (
 id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES sources(id),
 fingerprint BLOB NOT NULL, severity TEXT NOT NULL, message TEXT NOT NULL,
 first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL, occurrences INTEGER NOT NULL DEFAULT 1,
 resolved INTEGER
);
CREATE UNIQUE INDEX IF NOT EXISTS open_alarms ON alarms(source_id,fingerprint) WHERE resolved IS NULL;
CREATE INDEX IF NOT EXISTS alarms_time ON alarms(last_seen);
CREATE INDEX IF NOT EXISTS errors_by_time ON logs(source_id,time,id) WHERE level='error';
CREATE TABLE IF NOT EXISTS source_policies (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id), threshold INTEGER NOT NULL,
 window_min INTEGER NOT NULL, repeat_min INTEGER NOT NULL, quiet_min INTEGER NOT NULL,
 muted INTEGER NOT NULL, after_id INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS notification_channels (
 kind TEXT PRIMARY KEY, enabled INTEGER NOT NULL, revision INTEGER NOT NULL, config BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS deliveries (
 id INTEGER PRIMARY KEY, channel TEXT NOT NULL, revision INTEGER NOT NULL,
 alarm_id INTEGER REFERENCES alarms(id), event TEXT NOT NULL, occurrences INTEGER NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
 created INTEGER NOT NULL, next_at INTEGER NOT NULL, finished INTEGER, error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS pending_delivery ON deliveries(next_at,id) WHERE state='pending';
CREATE INDEX IF NOT EXISTS alarm_deliveries ON deliveries(alarm_id,channel,revision,created);
