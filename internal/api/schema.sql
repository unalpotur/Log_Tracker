CREATE TABLE IF NOT EXISTS agents (
 id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, token_hash BLOB UNIQUE NOT NULL,
 host TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '', last_seen INTEGER NOT NULL DEFAULT 0, issue TEXT NOT NULL DEFAULT ''
);
-- The original admin lives in LOGSCOPE_PASSWORD. No existing or newly
-- installed machine is shared until an administrator assigns it explicitly.
CREATE TABLE IF NOT EXISTS panel_users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK(username!='admin'),
 role TEXT NOT NULL CHECK(role IN ('admin','operator','viewer')),
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 password_hash BLOB NOT NULL, revision INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS panel_mfa (
 user_id INTEGER PRIMARY KEY, secret BLOB NOT NULL, recovery BLOB NOT NULL, last_step INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS remove_factor AFTER DELETE ON panel_users BEGIN
 DELETE FROM panel_mfa WHERE user_id=OLD.id;
END;
CREATE TABLE IF NOT EXISTS customer_groups (
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE
);
CREATE TABLE IF NOT EXISTS customer_agents (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 group_id INTEGER NOT NULL REFERENCES customer_groups(id)
);
CREATE INDEX IF NOT EXISTS agents_by_group ON customer_agents(group_id);
CREATE TABLE IF NOT EXISTS user_groups (
 user_id INTEGER NOT NULL REFERENCES panel_users(id) ON DELETE CASCADE,
 group_id INTEGER NOT NULL REFERENCES customer_groups(id),
 PRIMARY KEY(user_id,group_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS users_by_group ON user_groups(group_id);
CREATE TABLE IF NOT EXISTS access_state (
 id INTEGER PRIMARY KEY CHECK(id=1), version INTEGER NOT NULL
);
INSERT OR IGNORE INTO access_state VALUES(1,1);
-- An agent can report its process and build but cannot select its SSH endpoint.
CREATE TABLE IF NOT EXISTS agent_state (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 ssh_ip TEXT NOT NULL DEFAULT '', ssh_port INTEGER NOT NULL DEFAULT 22, fingerprint TEXT NOT NULL DEFAULT '',
 arch TEXT NOT NULL DEFAULT '', build TEXT NOT NULL DEFAULT '', instance TEXT NOT NULL DEFAULT '',
 synced INTEGER NOT NULL DEFAULT 0, removed INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_jobs (
 id TEXT PRIMARY KEY, agent_id INTEGER NOT NULL REFERENCES agents(id),
 action TEXT NOT NULL CHECK(action IN ('update','repair','remove','retire','rotate','docker_on','docker_off','nvidia_on','nvidia_off','kube_on','kube_off')),
 stage TEXT NOT NULL, started INTEGER NOT NULL, finished INTEGER NOT NULL DEFAULT 0,
 error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS jobs_by_agent ON agent_jobs(agent_id, started DESC);
CREATE UNIQUE INDEX IF NOT EXISTS one_agent_job ON agent_jobs(agent_id) WHERE finished=0;
CREATE TABLE IF NOT EXISTS agent_access (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 docker INTEGER, nvidia INTEGER
);
-- The replacement key is never stored in plaintext. Only an inventory can
-- activate it, and only after SSH has completed or its outcome is unknown.
CREATE TABLE IF NOT EXISTS agent_key_changes (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 job_id TEXT NOT NULL REFERENCES agent_jobs(id),
 token_hash BLOB NOT NULL UNIQUE, expires INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS cancel_pending_key AFTER UPDATE OF token_hash ON agents
BEGIN
 DELETE FROM agent_key_changes WHERE agent_id=NEW.id;
END;
-- Keep the last sample in each UTC minute. The timestamp is assigned by the server.
CREATE TABLE IF NOT EXISTS disk_policies (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 version INTEGER NOT NULL, enabled INTEGER NOT NULL, high INTEGER NOT NULL, clear_pct INTEGER NOT NULL, minutes INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS disk_samples (
 agent_id INTEGER NOT NULL REFERENCES disk_policies(agent_id) ON DELETE CASCADE,
 mount TEXT NOT NULL, started INTEGER NOT NULL, last_seen INTEGER NOT NULL, pct INTEGER NOT NULL, active INTEGER NOT NULL,
 PRIMARY KEY(agent_id,mount)
);
CREATE TABLE IF NOT EXISTS agent_metrics (
 agent_id INTEGER NOT NULL REFERENCES agents(id), bucket INTEGER NOT NULL,
 payload TEXT NOT NULL, PRIMARY KEY(agent_id,bucket)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS metrics_age ON agent_metrics(bucket);
CREATE TABLE IF NOT EXISTS sources (
 id INTEGER PRIMARY KEY, agent_id INTEGER NOT NULL REFERENCES agents(id),
 kind TEXT NOT NULL CHECK(kind IN ('service','docker','kubernetes','file')), key TEXT NOT NULL,
 name TEXT NOT NULL, detail TEXT NOT NULL, state TEXT NOT NULL,
 present INTEGER NOT NULL DEFAULT 1, tracked INTEGER NOT NULL DEFAULT 0,
 since INTEGER NOT NULL DEFAULT 0, cursor INTEGER NOT NULL DEFAULT 0,
 issue TEXT NOT NULL DEFAULT '', rule TEXT NOT NULL DEFAULT '',
 UNIQUE(agent_id,kind,key)
);
-- Older installations have no tracking row. They follow by exact name
-- until their agent supplies a Compose identity for the current ID.
CREATE TABLE IF NOT EXISTS docker_tracking (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
 automatic INTEGER NOT NULL DEFAULT 1, project TEXT NOT NULL DEFAULT '',
 service TEXT NOT NULL DEFAULT '', one_off INTEGER NOT NULL DEFAULT 0,
 shared INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS docker_replacements (
 id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES sources(id),
 old_key TEXT NOT NULL, new_key TEXT NOT NULL, old_name TEXT NOT NULL, new_name TEXT NOT NULL,
 method TEXT NOT NULL CHECK(method IN ('compose','name')), changed_at INTEGER NOT NULL,
 retired_id INTEGER
);
CREATE INDEX IF NOT EXISTS replacements_by_source ON docker_replacements(source_id,id);
CREATE INDEX IF NOT EXISTS replacements_retired ON docker_replacements(retired_id);
CREATE TABLE IF NOT EXISTS logs (
 id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES sources(id),
 uid TEXT NOT NULL, time INTEGER NOT NULL, level TEXT NOT NULL, message TEXT NOT NULL,
 UNIQUE(source_id,uid)
);
CREATE INDEX IF NOT EXISTS logs_time ON logs(time,level);
CREATE INDEX IF NOT EXISTS logs_severity ON logs(level) WHERE level IN ('critical','error','warning');
CREATE INDEX IF NOT EXISTS logs_source ON logs(source_id,id);
CREATE INDEX IF NOT EXISTS logs_source_time ON logs(source_id,time,id);
-- Keep the high-water mark even if the last archived log is deleted.
-- Existing deployments opt in to changing the content of new messages.
CREATE TABLE IF NOT EXISTS history_settings (
 id INTEGER PRIMARY KEY CHECK(id=1), version INTEGER NOT NULL DEFAULT 1,
 alarm_days INTEGER NOT NULL DEFAULT 0 CHECK(alarm_days BETWEEN 0 AND 3650),
 delivery_days INTEGER NOT NULL DEFAULT 0 CHECK(delivery_days BETWEEN 0 AND 3650),
 audit_days INTEGER NOT NULL DEFAULT 0 CHECK(audit_days BETWEEN 0 AND 3650),
 agent_floor INTEGER NOT NULL DEFAULT 0, source_floor INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO history_settings(id) VALUES(1);
CREATE TABLE IF NOT EXISTS archive_settings (
 id INTEGER PRIMARY KEY CHECK(id=1),
 days INTEGER NOT NULL DEFAULT 30 CHECK(days BETWEEN 1 AND 3650),
 automatic INTEGER NOT NULL DEFAULT 0, retention_version INTEGER NOT NULL DEFAULT 1,
 log_floor INTEGER NOT NULL DEFAULT 0, last_cleanup INTEGER NOT NULL DEFAULT 0,
 last_count INTEGER NOT NULL DEFAULT 0, last_auto INTEGER NOT NULL DEFAULT 0,
 mask_credentials INTEGER NOT NULL, mask_email INTEGER NOT NULL DEFAULT 0,
 mask_fields TEXT NOT NULL DEFAULT '', mask_version INTEGER NOT NULL DEFAULT 1
);
INSERT OR IGNORE INTO archive_settings(id,mask_credentials)
 SELECT 1,NOT EXISTS(SELECT 1 FROM agents);
CREATE TABLE IF NOT EXISTS source_rules (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id), config TEXT NOT NULL
);
-- Only suppressed entries need extra storage. A retransmission must keep
-- the original verdict, including when a rule changed between fragments.
CREATE TABLE IF NOT EXISTS log_exclusions (
 log_id INTEGER PRIMARY KEY REFERENCES logs(id) ON DELETE CASCADE,
 reason TEXT NOT NULL CHECK(reason IN ('excluded','filtered'))
);
CREATE TABLE IF NOT EXISTS alarms (
 id INTEGER PRIMARY KEY AUTOINCREMENT, source_id INTEGER REFERENCES sources(id), agent_id INTEGER REFERENCES agents(id),
 category TEXT NOT NULL DEFAULT 'log' CHECK(category IN ('log','agent_offline','gpu_driver','disk_full','service_down','container_down','kubernetes')),
 fingerprint BLOB NOT NULL, severity TEXT NOT NULL, message TEXT NOT NULL,
 first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL, occurrences INTEGER NOT NULL DEFAULT 1,
 resolved INTEGER, resolution TEXT NOT NULL DEFAULT '',
 CHECK ((category IN ('agent_offline','gpu_driver','disk_full') AND agent_id IS NOT NULL AND source_id IS NULL)
     OR (category NOT IN ('agent_offline','gpu_driver','disk_full') AND agent_id IS NULL AND source_id IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS open_alarms ON alarms(source_id,fingerprint) WHERE resolved IS NULL;
-- Replace the legacy one-incident-per-agent constraint without rebuilding alarms.
CREATE UNIQUE INDEX IF NOT EXISTS open_machine_health ON alarms(agent_id,category)
 WHERE resolved IS NULL AND agent_id IS NOT NULL AND category!='disk_full';
CREATE UNIQUE INDEX IF NOT EXISTS open_disk_health ON alarms(agent_id,fingerprint)
 WHERE resolved IS NULL AND category='disk_full';
DROP INDEX IF EXISTS open_agent_health;
CREATE TABLE IF NOT EXISTS disk_incidents (
 alarm_id INTEGER PRIMARY KEY REFERENCES alarms(id) ON DELETE CASCADE,
 mount TEXT NOT NULL, open_pct INTEGER NOT NULL, latest_pct INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS open_source_health ON alarms(source_id) WHERE resolved IS NULL AND category NOT IN ('log','kubernetes');
CREATE INDEX IF NOT EXISTS alarms_time ON alarms(last_seen);
CREATE INDEX IF NOT EXISTS open_alarms_latest ON alarms(last_seen DESC,id DESC) WHERE resolved IS NULL;
CREATE INDEX IF NOT EXISTS alarms_by_agent ON alarms(agent_id) WHERE agent_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS alarms_by_source ON alarms(source_id) WHERE source_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS source_health (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id),
 enabled INTEGER NOT NULL DEFAULT 1, down_since INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS errors_by_time ON logs(source_id,time,id) WHERE level='error';
CREATE TABLE IF NOT EXISTS source_policies (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id), threshold INTEGER NOT NULL,
 window_min INTEGER NOT NULL, repeat_min INTEGER NOT NULL, quiet_min INTEGER NOT NULL,
 muted INTEGER NOT NULL, after_id INTEGER NOT NULL
);
-- The original three destination keys stay unchanged, including the
-- authenticated data used by the vault and all pending delivery references.
CREATE TABLE IF NOT EXISTS notification_targets (
 id TEXT PRIMARY KEY, kind TEXT NOT NULL CHECK(kind IN ('telegram','email','webhook')),
 label TEXT NOT NULL DEFAULT '', removed INTEGER NOT NULL DEFAULT 0,
 blocked_until INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO notification_targets(id,kind) VALUES('telegram','telegram'),('email','email'),('webhook','webhook');
CREATE UNIQUE INDEX IF NOT EXISTS named_targets ON notification_targets(kind,label COLLATE NOCASE) WHERE removed=0;
CREATE TABLE IF NOT EXISTS notification_channels (
 kind TEXT PRIMARY KEY, enabled INTEGER NOT NULL, revision INTEGER NOT NULL, config BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS deliveries (
 id INTEGER PRIMARY KEY AUTOINCREMENT, channel TEXT NOT NULL, revision INTEGER NOT NULL,
 alarm_id INTEGER REFERENCES alarms(id), event TEXT NOT NULL, occurrences INTEGER NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
 created INTEGER NOT NULL, next_at INTEGER NOT NULL, finished INTEGER, error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS finished_delivery ON deliveries(finished) WHERE finished IS NOT NULL;
CREATE INDEX IF NOT EXISTS resolved_alarms ON alarms(resolved) WHERE resolved IS NOT NULL;
CREATE INDEX IF NOT EXISTS pending_delivery ON deliveries(next_at,id) WHERE state='pending';
CREATE INDEX IF NOT EXISTS unfinished_deliveries ON deliveries(alarm_id) WHERE state='pending' OR finished IS NULL;
CREATE INDEX IF NOT EXISTS alarm_deliveries ON deliveries(alarm_id,channel,revision,created);

-- Keep the filter when credentials are removed. Losing a rule must never
-- promote a restricted channel to one that receives every customer's alerts.
CREATE TABLE IF NOT EXISTS notification_routing (
 kind TEXT PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1,
 mode TEXT NOT NULL DEFAULT 'all' CHECK(mode IN ('all','filtered'))
) WITHOUT ROWID;
INSERT OR IGNORE INTO notification_routing(kind) VALUES('telegram'),('email'),('webhook');
CREATE TABLE IF NOT EXISTS notification_routes (
 kind TEXT NOT NULL REFERENCES notification_routing(kind), position INTEGER NOT NULL,
 scope TEXT NOT NULL, group_id INTEGER REFERENCES customer_groups(id),
 agent_id INTEGER REFERENCES agents(id) ON DELETE CASCADE,
 source_id INTEGER REFERENCES sources(id) ON DELETE CASCADE,
 types TEXT NOT NULL CHECK(json_valid(types)),
 PRIMARY KEY(kind,position),
 CHECK(scope IN ('all','group','agent','source')
   AND (scope='group')=(group_id IS NOT NULL)
   AND (scope IN ('agent','source'))=(agent_id IS NOT NULL)
   AND (scope='source')=(source_id IS NOT NULL))
) WITHOUT ROWID;

-- Snapshot the actor and target. Account deletion and log retention must not
-- erase the history of administrative changes.
CREATE TABLE IF NOT EXISTS audit_events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 at INTEGER NOT NULL, finished INTEGER NOT NULL DEFAULT 0,
 actor_id INTEGER, username TEXT NOT NULL, role TEXT NOT NULL, ip TEXT NOT NULL,
 action TEXT NOT NULL, target_id INTEGER NOT NULL, target TEXT NOT NULL, target_search TEXT NOT NULL, detail TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN ('success','rejected','failed','running','pending','interrupted')),
 status INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS audit_by_time ON audit_events(at);
CREATE INDEX IF NOT EXISTS audit_by_outcome ON audit_events(outcome,id);
CREATE TABLE IF NOT EXISTS archive_purges (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 archive_name TEXT NOT NULL, removed INTEGER NOT NULL CHECK(removed>0),
 audit_id INTEGER NOT NULL UNIQUE REFERENCES audit_events(id),
 deleted INTEGER NOT NULL DEFAULT 0, retry_at INTEGER NOT NULL DEFAULT 0
);

-- Maintenance changes notification eligibility, never the agent's tracking
-- state. A NULL source covers the whole machine, including agent alarms.
CREATE TABLE IF NOT EXISTS maintenance_windows (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 agent_id INTEGER NOT NULL REFERENCES agents(id),
 source_id INTEGER REFERENCES sources(id),
 starts INTEGER NOT NULL, ends INTEGER NOT NULL CHECK(ends>starts),
 note TEXT NOT NULL, created_by TEXT NOT NULL,
 stopped INTEGER NOT NULL DEFAULT 0, stopped_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS windows_by_agent ON maintenance_windows(agent_id,ends,starts) WHERE stopped=0;
CREATE INDEX IF NOT EXISTS windows_by_end ON maintenance_windows(ends) WHERE stopped=0;

CREATE TABLE IF NOT EXISTS agent_queues (
  agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
  status TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kube_sources (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
 resource TEXT NOT NULL, observed INTEGER NOT NULL,
 delay_seconds INTEGER NOT NULL DEFAULT 60, restart_limit INTEGER NOT NULL DEFAULT 3
);
CREATE TABLE IF NOT EXISTS kube_health (
 source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
 reason TEXT NOT NULL, started INTEGER NOT NULL, last_seen INTEGER NOT NULL,
 alarm_id INTEGER REFERENCES alarms(id),
 PRIMARY KEY(source_id,reason)
);
CREATE INDEX IF NOT EXISTS kube_alarm_ref ON kube_health(alarm_id);
CREATE TABLE IF NOT EXISTS kube_records (
 log_id INTEGER PRIMARY KEY REFERENCES logs(id) ON DELETE CASCADE,
 origin TEXT NOT NULL, event INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS kube_clusters (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 inventory TEXT NOT NULL
);

-- Provisioning state comes from SSH, never from an agent-controlled inventory.
CREATE TABLE IF NOT EXISTS managed_kube_access (
 agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
 namespace TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS file_positions (
 source_id INTEGER PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE,
 since INTEGER NOT NULL, position TEXT NOT NULL
);
