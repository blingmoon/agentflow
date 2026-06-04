package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = sql.ErrNoRows

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db}
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate(ctx context.Context) error {
	statements := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE IF NOT EXISTS schema_version (
			version INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_definitions (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			source TEXT NOT NULL,
			cwd TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_runs (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			status TEXT NOT NULL,
			context TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			started_at TEXT,
			finished_at TEXT,
			FOREIGN KEY(workflow_id) REFERENCES workflow_definitions(id)
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_nodes (
			run_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			status TEXT NOT NULL,
			output TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			started_at TEXT,
			finished_at TEXT,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(run_id, node_id),
			FOREIGN KEY(run_id) REFERENCES workflow_runs(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TEXT NOT NULL,
			consumed INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY(run_id) REFERENCES workflow_runs(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id TEXT NOT NULL,
			node_id TEXT NOT NULL DEFAULT '',
			level TEXT NOT NULL,
			message TEXT NOT NULL,
			created_at TEXT NOT NULL,
			FOREIGN KEY(run_id) REFERENCES workflow_runs(id) ON DELETE CASCADE
		)`,
		`INSERT INTO schema_version(version)
			SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM schema_version)`,
	}
	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveWorkflowDefinition(ctx context.Context, rec WorkflowDefinitionRecord) error {
	now := time.Now().UTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `INSERT INTO workflow_definitions(id, name, source, cwd, body, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			source = excluded.source,
			cwd = excluded.cwd,
			body = excluded.body,
			updated_at = excluded.updated_at`,
		rec.ID, rec.Name, rec.Source, rec.CWD, rec.Body, formatTime(rec.CreatedAt), formatTime(rec.UpdatedAt))
	return err
}

func (s *Store) GetWorkflowDefinition(ctx context.Context, id string) (WorkflowDefinitionRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, source, cwd, body, created_at, updated_at FROM workflow_definitions WHERE id = ?`, id)
	var rec WorkflowDefinitionRecord
	var createdAt, updatedAt string
	if err := row.Scan(&rec.ID, &rec.Name, &rec.Source, &rec.CWD, &rec.Body, &createdAt, &updatedAt); err != nil {
		return rec, err
	}
	rec.CreatedAt = parseTime(createdAt)
	rec.UpdatedAt = parseTime(updatedAt)
	return rec, nil
}

func (s *Store) CreateRun(ctx context.Context, run WorkflowRun, nodes []WorkflowNode) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	run.CreatedAt = now
	run.UpdatedAt = now
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_runs(id, workflow_id, status, context, error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.WorkflowID, run.Status, run.Context, run.Error, formatTime(run.CreatedAt), formatTime(run.UpdatedAt))
	if err != nil {
		return err
	}
	for _, node := range nodes {
		_, err = tx.ExecContext(ctx, `INSERT INTO workflow_nodes(run_id, node_id, status, output, error, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			node.RunID, node.NodeID, node.Status, node.Output, node.Error, formatTime(now))
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetRunSnapshot(ctx context.Context, id string) (RunSnapshot, error) {
	run, err := s.getRun(ctx, id)
	if err != nil {
		return RunSnapshot{}, err
	}
	nodes, err := s.ListNodes(ctx, id)
	if err != nil {
		return RunSnapshot{}, err
	}
	return RunSnapshot{Run: run, Nodes: nodes}, nil
}

func (s *Store) getRun(ctx context.Context, id string) (WorkflowRun, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, workflow_id, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_runs WHERE id = ?`, id)
	var run WorkflowRun
	var createdAt, updatedAt string
	var startedAt, finishedAt sql.NullString
	err := row.Scan(&run.ID, &run.WorkflowID, &run.Status, &run.Context, &run.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
	if err != nil {
		return run, err
	}
	run.CreatedAt = parseTime(createdAt)
	run.UpdatedAt = parseTime(updatedAt)
	run.StartedAt = parseNullTime(startedAt)
	run.FinishedAt = parseNullTime(finishedAt)
	return run, nil
}

func (s *Store) ListRunnableRuns(ctx context.Context, limit int) ([]WorkflowRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, workflow_id, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_runs
		WHERE status IN (?, ?)
		ORDER BY created_at
		LIMIT ?`, RunStatusPending, RunStatusRunning, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []WorkflowRun
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (s *Store) ListNodes(ctx context.Context, runID string) ([]WorkflowNode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT run_id, node_id, status, output, error, started_at, finished_at, updated_at
		FROM workflow_nodes WHERE run_id = ? ORDER BY rowid`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []WorkflowNode
	for rows.Next() {
		var node WorkflowNode
		var startedAt, finishedAt sql.NullString
		var updatedAt string
		if err := rows.Scan(&node.RunID, &node.NodeID, &node.Status, &node.Output, &node.Error, &startedAt, &finishedAt, &updatedAt); err != nil {
			return nil, err
		}
		node.StartedAt = parseNullTime(startedAt)
		node.FinishedAt = parseNullTime(finishedAt)
		node.UpdatedAt = parseTime(updatedAt)
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *Store) SetRunStatus(ctx context.Context, runID, status, message string) error {
	now := time.Now().UTC()
	var startedAt any = nil
	var finishedAt any = nil
	if status == RunStatusRunning {
		startedAt = formatTime(now)
	}
	if isTerminalRun(status) {
		finishedAt = formatTime(now)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE workflow_runs
		SET status = ?,
			error = CASE WHEN ? != '' THEN ? ELSE error END,
			updated_at = ?,
			started_at = COALESCE(started_at, ?),
			finished_at = COALESCE(finished_at, ?)
		WHERE id = ?`, status, message, message, formatTime(now), startedAt, finishedAt, runID)
	return requireUpdated(res, err)
}

func (s *Store) UpdateRunContext(ctx context.Context, runID, contextJSON string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE workflow_runs SET context = ?, updated_at = ? WHERE id = ?`,
		contextJSON, formatTime(time.Now().UTC()), runID)
	return requireUpdated(res, err)
}

func (s *Store) SetNodeStatus(ctx context.Context, runID, nodeID, status, output, message string) error {
	now := time.Now().UTC()
	var startedAt any = nil
	var finishedAt any = nil
	if status == NodeStatusRunning || status == NodeStatusWaiting {
		startedAt = formatTime(now)
	}
	if isTerminalNode(status) {
		finishedAt = formatTime(now)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE workflow_nodes
		SET status = ?,
			output = CASE WHEN ? != '' THEN ? ELSE output END,
			error = CASE WHEN ? != '' THEN ? ELSE error END,
			updated_at = ?,
			started_at = COALESCE(started_at, ?),
			finished_at = COALESCE(finished_at, ?)
		WHERE run_id = ? AND node_id = ?`, status, output, output, message, message, formatTime(now), startedAt, finishedAt, runID, nodeID)
	return requireUpdated(res, err)
}

func (s *Store) AddEvent(ctx context.Context, runID, nodeID, body string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workflow_events(run_id, node_id, body, created_at, consumed)
		VALUES (?, ?, ?, ?, 0)`, runID, nodeID, body, formatTime(time.Now().UTC()))
	return err
}

func (s *Store) ConsumeEvent(ctx context.Context, runID, nodeID string) (WorkflowEvent, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowEvent{}, false, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id, run_id, node_id, body, created_at, consumed
		FROM workflow_events WHERE run_id = ? AND node_id = ? AND consumed = 0 ORDER BY id LIMIT 1`, runID, nodeID)
	var event WorkflowEvent
	var createdAt string
	var consumed int
	err = row.Scan(&event.ID, &event.RunID, &event.NodeID, &event.Body, &createdAt, &consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkflowEvent{}, false, nil
	}
	if err != nil {
		return WorkflowEvent{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_events SET consumed = 1 WHERE id = ?`, event.ID); err != nil {
		return WorkflowEvent{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return WorkflowEvent{}, false, err
	}
	event.CreatedAt = parseTime(createdAt)
	event.Consumed = consumed != 0
	return event, true, nil
}

func (s *Store) AddLog(ctx context.Context, runID, nodeID, level, message string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workflow_logs(run_id, node_id, level, message, created_at)
		VALUES (?, ?, ?, ?, ?)`, runID, nodeID, level, message, formatTime(time.Now().UTC()))
	return err
}

func (s *Store) ListLogs(ctx context.Context, runID string) ([]WorkflowLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, run_id, node_id, level, message, created_at
		FROM workflow_logs WHERE run_id = ? ORDER BY id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var logs []WorkflowLog
	for rows.Next() {
		var log WorkflowLog
		var createdAt string
		if err := rows.Scan(&log.ID, &log.RunID, &log.NodeID, &log.Level, &log.Message, &createdAt); err != nil {
			return nil, err
		}
		log.CreatedAt = parseTime(createdAt)
		logs = append(logs, log)
	}
	return logs, rows.Err()
}

func (s *Store) RecoverInProgress(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A restarted daemon cannot reattach to a previous process, so running work is made runnable again.
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_nodes SET status = ?, updated_at = ?
		WHERE status = ?`, NodeStatusPending, formatTime(time.Now().UTC()), NodeStatusRunning); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_runs SET status = ?, updated_at = ?
		WHERE status = ?`, RunStatusPending, formatTime(time.Now().UTC()), RunStatusRunning); err != nil {
		return err
	}
	return tx.Commit()
}

func scanRun(rows *sql.Rows) (WorkflowRun, error) {
	var run WorkflowRun
	var createdAt, updatedAt string
	var startedAt, finishedAt sql.NullString
	err := rows.Scan(&run.ID, &run.WorkflowID, &run.Status, &run.Context, &run.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
	if err != nil {
		return run, err
	}
	run.CreatedAt = parseTime(createdAt)
	run.UpdatedAt = parseTime(updatedAt)
	run.StartedAt = parseNullTime(startedAt)
	run.FinishedAt = parseNullTime(finishedAt)
	return run, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func parseNullTime(value sql.NullString) *time.Time {
	if !value.Valid || value.String == "" {
		return nil
	}
	t := parseTime(value.String)
	return &t
}

func requireUpdated(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func isTerminalRun(status string) bool {
	return status == RunStatusSucceeded || status == RunStatusFailed || status == RunStatusCanceled
}

func isTerminalNode(status string) bool {
	return status == NodeStatusSucceeded || status == NodeStatusFailed || status == NodeStatusCanceled
}

func NewRunID() string {
	return fmt.Sprintf("run_%d", time.Now().UTC().UnixNano())
}
