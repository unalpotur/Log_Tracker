package api

import (
	"context"
	"database/sql"
	"strings"

	"logscope/internal/analysis"
	"logscope/internal/logtext"
)

// Keep candidate selection and the original event in the same authorization
// snapshot. Two machines without a customer are never a shared tenant.
func relatedAlarms(ctx context.Context, tx *sql.Tx, id, agent, source int64, base analysis.Input, mask masker) ([]analysis.Evidence, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,m.id,m.name,coalesce(a.source_id,0),coalesce(s.name,''),a.category,a.severity,a.last_seen,a.occurrences,substr(a.message,1,8192)
 FROM alarms a LEFT JOIN sources s ON s.id=a.source_id
 JOIN agents m ON m.id=coalesce(a.agent_id,s.agent_id)
 WHERE a.last_seen BETWEEN ? AND ? AND a.id<>?
 AND (m.id=? OR m.id IN (SELECT other.agent_id FROM customer_agents own
 JOIN customer_agents other ON own.group_id=other.group_id WHERE own.agent_id=?))`+agentScope(ctx, "m.id")+
		` ORDER BY abs(a.last_seen-?),a.id DESC LIMIT 80`, base.At-5*minute, base.At+5*minute, id, agent, agent, base.At)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	topic, _ := analysis.Topic(base)
	pattern := logtext.Fold(groupKey(base.Message))
	var out []analysis.Evidence
	for rows.Next() {
		var e analysis.Evidence
		var peer, other int64
		if err = rows.Scan(&e.ID, &peer, &e.Agent, &other, &e.Source, &e.Category, &e.Level, &e.Time, &e.Count, &e.Message); err != nil {
			return nil, err
		}
		e.Message = redactAnalysis(mask, e.Message, 640)
		e.Delta = e.Time - base.At
		e.Topic, e.Title = analysis.Topic(analysis.Input{Category: e.Category, Message: e.Message})
		sameSource := source != 0 && source == other
		samePattern := len(pattern) >= 10 && base.Category == "log" && e.Category == "log" && pattern == logtext.Fold(groupKey(e.Message)) && !strings.HasSuffix(pattern, "…")
		switch {
		case samePattern:
			e.Match = "pattern"
		case topic != "unknown" && e.Topic == topic:
			e.Match = "topic"
		case sameSource && (base.Category != "log" || e.Category != "log"):
			e.Match = "source_health"
		case peer == agent && (agentFailure(base.Category) || agentFailure(e.Category)):
			e.Match = "machine_health"
		default:
			continue
		}
		e.Scope = "group"
		if peer == agent {
			e.Scope = "agent"
		}
		if sameSource {
			e.Scope = "source"
		}
		e.Agent = redactAnalysis(mask, e.Agent, 90)
		e.Source = redactAnalysis(mask, e.Source, 90)
		e.Message = redactAnalysis(mask, e.Message, 180)
		out = append(out, e)
		if len(out) == 5 {
			break
		}
	}
	return out, rows.Err()
}

func agentFailure(category string) bool {
	switch category {
	case "disk_full", "gpu_driver", "agent_offline":
		return true
	}
	return false
}
