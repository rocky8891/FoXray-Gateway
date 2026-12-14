package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
)

// Read acknowledgements belong to this installation, shared by its managers.
// Keep the original log schema unchanged for older rollback binaries.
func (a *App) installLogReadState() error {
	_, err := a.logdb.Exec(`
CREATE TABLE IF NOT EXISTS log_read_cutoffs(scope TEXT PRIMARY KEY,read_through REAL NOT NULL);
CREATE TABLE IF NOT EXISTS log_read_entries(log_id TEXT PRIMARY KEY);
CREATE TRIGGER IF NOT EXISTS log_read_cleanup AFTER DELETE ON operations BEGIN
 DELETE FROM log_read_entries WHERE log_id=OLD.id;
END;`)
	return err
}

const logReadScopeSQL = `CASE
 WHEN action LIKE 'probe.%' THEN 'probes'
 WHEN action LIKE 'switch.%' THEN 'switches'
 WHEN action LIKE 'diagnostic.%' THEN CASE COALESCE(json_extract(details,'$.parameters.kind'),'')
  WHEN 'firewall' THEN 'diagnostics-firewall' WHEN 'dns' THEN 'diagnostics-dns' ELSE 'diagnostics-path' END
 ELSE 'operations' END`

const logReadSQL = `(EXISTS(SELECT 1 FROM log_read_entries WHERE log_id=operations.id)
 OR t<=COALESCE((SELECT read_through FROM log_read_cutoffs WHERE scope=(` + logReadScopeSQL + `)),0))`

func validLogReadScope(scope string) bool {
	switch scope {
	case "operations", "probes", "switches", "diagnostics-firewall", "diagnostics-path", "diagnostics-dns":
		return true
	}
	return false
}

func (a *App) logReadState(ctx context.Context) (M, error) {
	rows, err := a.logdb.QueryContext(ctx, "SELECT scope,read_through FROM log_read_cutoffs")
	if err != nil {
		return nil, errors.New("日志已读状态读取失败，请重试")
	}
	defer rows.Close()
	groups := M{}
	for rows.Next() {
		var scope string
		var cutoff float64
		if err = rows.Scan(&scope, &cutoff); err != nil {
			return nil, err
		}
		groups[scope] = cutoff
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return M{"groups": groups}, nil
}

func (a *App) saveLogReadState(ctx context.Context, input M) (M, error) {
	if raw, present := input["groups"]; present {
		if _, ok := raw.(M); !ok {
			return nil, errors.New("日志已读分类无效")
		}
	}
	if raw, present := input["keys"]; present {
		if _, ok := raw.([]any); !ok {
			return nil, errors.New("日志已读标记无效")
		}
	}
	groups := obj(input["groups"])
	keys := arr(input["keys"])
	if len(groups) > 6 || len(keys) > 10000 {
		return nil, errors.New("已读标记过多，请分批提交")
	}
	for scope, raw := range groups {
		v, ok := raw.(float64)
		if !validLogReadScope(scope) || !ok || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > now()+1 {
			return nil, errors.New("日志已读时间或分类无效")
		}
	}
	ids, legacy, switches := []string{}, []string{}, []M{}
	for _, raw := range keys {
		key, ok := raw.(string)
		if !ok || len(key) > 512 {
			return nil, errors.New("日志已读标记无效")
		}
		switch {
		case strings.HasPrefix(key, "log:") && len(key) > 4:
			ids = append(ids, key[4:])
		case strings.HasPrefix(key, "task:"), strings.HasPrefix(key, "ui:"):
			legacy = append(legacy, key)
		case strings.HasPrefix(key, "switch:"):
			parts := strings.SplitN(key[7:], ":", 2)
			if len(parts) != 2 {
				return nil, errors.New("切换日志标记无效")
			}
			t, err := strconv.ParseFloat(parts[0], 64)
			if err != nil || math.IsNaN(t) || math.IsInf(t, 0) || t <= 0 {
				return nil, errors.New("切换日志标记时间无效")
			}
			switches = append(switches, M{"time": t, "target": parts[1]})
		default:
			return nil, errors.New("日志已读标记类型无效")
		}
	}
	tx, err := a.logdb.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.New("日志已读状态保存失败，请重试")
	}
	defer tx.Rollback()
	for scope, value := range groups {
		if _, err = tx.ExecContext(ctx, `INSERT INTO log_read_cutoffs VALUES(?,?)
ON CONFLICT(scope) DO UPDATE SET read_through=MAX(read_through,excluded.read_through)`, scope, value); err != nil {
			return nil, errors.New("日志已读状态保存失败，请重试")
		}
	}
	if len(ids) > 0 {
		raw, _ := json.Marshal(ids)
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO log_read_entries SELECT id FROM operations WHERE id IN (SELECT value FROM json_each(?))`, string(raw))
	}
	if err == nil && len(legacy) > 0 {
		raw, _ := json.Marshal(legacy)
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO log_read_entries SELECT id FROM operations
WHERE 'task:'||json_extract(details,'$.job_id') IN (SELECT value FROM json_each(?))
OR 'ui:'||json_extract(details,'$.ui_action') IN (SELECT value FROM json_each(?))`, string(raw), string(raw))
	}
	if err == nil && len(switches) > 0 {
		raw, _ := json.Marshal(switches)
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO log_read_entries SELECT operations.id FROM operations
JOIN json_each(?) AS k ON operations.t=json_extract(k.value,'$.time')
WHERE action LIKE 'switch.%' AND COALESCE(json_extract(details,'$.target'),'')=json_extract(k.value,'$.target')`, string(raw))
	}
	if err != nil || tx.Commit() != nil {
		return nil, errors.New("日志已读状态保存失败，请重试")
	}
	return a.logReadState(ctx)
}
