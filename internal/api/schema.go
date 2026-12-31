package api

import (
	"database/sql"
	"errors"
)

// Open uses one SQLite connection. Before any handlers start, make it possible
// to attach an outage directly to an agent, including agents with no sources.
func initializeSchema(db *sql.DB) error {
	if _, err := db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	var legacy bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('alarms') WHERE name='source_id' AND "notnull"=1)`).Scan(&legacy); err != nil {
		return err
	}
	// Phase 12.1 allowed only one open agent alarm and constrained the
	// category to offline. Keep existing IDs, resolutions and deliveries.
	var previousAlarms bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='alarms' AND (instr(sql,'disk_full')=0 OR instr(upper(sql),'AUTOINCREMENT')=0))").Scan(&previousAlarms); err != nil {
		return err
	}
	// Alarm and delivery IDs are embedded in links, in-flight jobs and cursors.
	// Never recycle them after history expiration.
	var previousDeliveries bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='deliveries' AND instr(upper(sql),'AUTOINCREMENT')=0)").Scan(&previousDeliveries); err != nil {
		return err
	}
	var previousSources bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='sources' AND instr(sql,'kubernetes')=0)").Scan(&previousSources); err != nil {
		return err
	}
	var previousJobs bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='agent_jobs' AND instr(sql,'kube_on')=0)").Scan(&previousJobs); err != nil {
		return err
	}
	if !legacy && !previousAlarms && !previousJobs && !previousSources && !previousDeliveries {
		_, err := db.Exec(schema)
		return err
	}
	// Deliveries reference alarm IDs. Rebuild the parent inside a single
	// transaction and check all references before committing the replacement.
	if _, err := db.Exec("PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if previousDeliveries {
		if _, err = tx.Exec(`CREATE TEMP TABLE previous_deliveries AS SELECT * FROM deliveries; DROP TABLE deliveries;`); err != nil {
			return err
		}
	}
	if legacy || previousAlarms {
		if _, err = tx.Exec(`CREATE TEMP TABLE previous_alarms AS SELECT * FROM alarms; DROP TABLE alarms;`); err != nil {
			return err
		}
	}
	if previousSources {
		if _, err = tx.Exec(`CREATE TEMP TABLE previous_sources AS SELECT * FROM sources; DROP TABLE sources;`); err != nil {
			return err
		}
	}
	if previousJobs {
		if _, err = tx.Exec(`CREATE TEMP TABLE previous_jobs AS SELECT * FROM agent_jobs; DROP TABLE agent_jobs;`); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	if previousSources {
		if _, err = tx.Exec(`INSERT INTO sources(id,agent_id,kind,key,name,detail,state,present,tracked,since,cursor,issue,rule)
SELECT id,agent_id,kind,key,name,detail,state,present,tracked,since,cursor,issue,rule FROM previous_sources;
DROP TABLE previous_sources;`); err != nil {
			return err
		}
	}
	if previousJobs {
		if _, err = tx.Exec(`INSERT INTO agent_jobs(id,agent_id,action,stage,started,finished,error)
 SELECT id,agent_id,action,stage,started,finished,error FROM previous_jobs; DROP TABLE previous_jobs;`); err != nil {
			return err
		}
	}
	if legacy {
		if _, err = tx.Exec(`INSERT INTO alarms(id,source_id,fingerprint,severity,message,first_seen,last_seen,occurrences,resolved)
 SELECT id,source_id,fingerprint,severity,message,first_seen,last_seen,occurrences,resolved FROM previous_alarms;
 DROP TABLE previous_alarms;`); err != nil {
			return err
		}
	} else if previousAlarms {
		if _, err = tx.Exec(`INSERT INTO alarms(id,source_id,agent_id,category,fingerprint,severity,message,first_seen,last_seen,occurrences,resolved,resolution)
 SELECT id,source_id,agent_id,category,fingerprint,severity,message,first_seen,last_seen,occurrences,resolved,resolution FROM previous_alarms;
 DROP TABLE previous_alarms;`); err != nil {
			return err
		}
	}
	if previousDeliveries {
		if _, err = tx.Exec(`INSERT INTO deliveries(id,channel,revision,alarm_id,event,occurrences,state,attempts,created,next_at,finished,error)
 SELECT id,channel,revision,alarm_id,event,occurrences,state,attempts,created,next_at,finished,error FROM previous_deliveries; DROP TABLE previous_deliveries;`); err != nil {
			return err
		}
	}
	var invalid bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&invalid); err != nil {
		return err
	}
	if invalid {
		return errors.New("şema geçişinde geçersiz kayıt bağlantısı bulundu")
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec("PRAGMA foreign_keys=ON")
	return err
}
