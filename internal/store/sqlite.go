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
		`CREATE TABLE IF NOT EXISTS workflow_instances (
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
		`CREATE TABLE IF NOT EXISTS node_instances (
			workflow_instance_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			status TEXT NOT NULL,
			output TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			started_at TEXT,
			finished_at TEXT,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(workflow_instance_id, node_id),
			FOREIGN KEY(workflow_instance_id) REFERENCES workflow_instances(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS event_instances (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workflow_instance_id TEXT NOT NULL,
			node_id TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TEXT NOT NULL,
			consumed INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY(workflow_instance_id) REFERENCES workflow_instances(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workflow_instance_id TEXT NOT NULL,
			node_id TEXT NOT NULL DEFAULT '',
			level TEXT NOT NULL,
			message TEXT NOT NULL,
			created_at TEXT NOT NULL,
			FOREIGN KEY(workflow_instance_id) REFERENCES workflow_instances(id) ON DELETE CASCADE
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

func (s *Store) CreateWorkflowInstance(ctx context.Context, instance WorkflowInstance, nodes []NodeInstance) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	instance.CreatedAt = now
	instance.UpdatedAt = now
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_instances(id, workflow_id, status, context, error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		instance.ID, instance.WorkflowID, instance.Status, instance.Context, instance.Error, formatTime(instance.CreatedAt), formatTime(instance.UpdatedAt))
	if err != nil {
		return err
	}
	for _, node := range nodes {
		_, err = tx.ExecContext(ctx, `INSERT INTO node_instances(workflow_instance_id, node_id, status, output, error, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			node.WorkflowInstanceID, node.NodeID, node.Status, node.Output, node.Error, formatTime(now))
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetWorkflowInstanceSnapshot(ctx context.Context, id string) (WorkflowInstanceSnapshot, error) {
	instance, err := s.getWorkflowInstance(ctx, id)
	if err != nil {
		return WorkflowInstanceSnapshot{}, err
	}
	nodes, err := s.ListNodeInstances(ctx, id)
	if err != nil {
		return WorkflowInstanceSnapshot{}, err
	}
	return WorkflowInstanceSnapshot{Instance: instance, Nodes: nodes}, nil
}

func (s *Store) getWorkflowInstance(ctx context.Context, id string) (WorkflowInstance, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, workflow_id, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_instances WHERE id = ?`, id)
	var instance WorkflowInstance
	var createdAt, updatedAt string
	var startedAt, finishedAt sql.NullString
	err := row.Scan(&instance.ID, &instance.WorkflowID, &instance.Status, &instance.Context, &instance.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
	if err != nil {
		return instance, err
	}
	instance.CreatedAt = parseTime(createdAt)
	instance.UpdatedAt = parseTime(updatedAt)
	instance.StartedAt = parseNullTime(startedAt)
	instance.FinishedAt = parseNullTime(finishedAt)
	return instance, nil
}

func (s *Store) ListRunnableWorkflowInstances(ctx context.Context, limit int) ([]WorkflowInstance, error) {
	query := `SELECT id, workflow_id, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_instances
		WHERE status IN (?, ?)
		ORDER BY created_at`
	args := []any{WorkflowInstanceStatusPending, WorkflowInstanceStatusRunning}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var instances []WorkflowInstance
	for rows.Next() {
		instance, err := scanWorkflowInstance(rows)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	return instances, rows.Err()
}

func (s *Store) ListNodeInstances(ctx context.Context, workflowInstanceID string) ([]NodeInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workflow_instance_id, node_id, status, output, error, started_at, finished_at, updated_at
		FROM node_instances WHERE workflow_instance_id = ? ORDER BY rowid`, workflowInstanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []NodeInstance
	for rows.Next() {
		var node NodeInstance
		var startedAt, finishedAt sql.NullString
		var updatedAt string
		if err := rows.Scan(&node.WorkflowInstanceID, &node.NodeID, &node.Status, &node.Output, &node.Error, &startedAt, &finishedAt, &updatedAt); err != nil {
			return nil, err
		}
		node.StartedAt = parseNullTime(startedAt)
		node.FinishedAt = parseNullTime(finishedAt)
		node.UpdatedAt = parseTime(updatedAt)
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func (s *Store) SetWorkflowInstanceStatus(ctx context.Context, workflowInstanceID, status, message string) error {
	now := time.Now().UTC()
	var startedAt any = nil
	var finishedAt any = nil
	if status == WorkflowInstanceStatusRunning {
		startedAt = formatTime(now)
	}
	if isTerminalWorkflowInstance(status) {
		finishedAt = formatTime(now)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE workflow_instances
		SET status = ?,
			error = CASE WHEN ? != '' THEN ? ELSE error END,
			updated_at = ?,
			started_at = COALESCE(started_at, ?),
			finished_at = COALESCE(finished_at, ?)
		WHERE id = ?`, status, message, message, formatTime(now), startedAt, finishedAt, workflowInstanceID)
	return requireUpdated(res, err)
}

func (s *Store) UpdateWorkflowInstanceContext(ctx context.Context, workflowInstanceID, contextJSON string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE workflow_instances SET context = ?, updated_at = ? WHERE id = ?`,
		contextJSON, formatTime(time.Now().UTC()), workflowInstanceID)
	return requireUpdated(res, err)
}

func (s *Store) SetNodeInstanceStatus(ctx context.Context, workflowInstanceID, nodeID, status, output, message string) error {
	now := time.Now().UTC()
	var startedAt any = nil
	var finishedAt any = nil
	if status == NodeInstanceStatusRunning || status == NodeInstanceStatusWaiting {
		startedAt = formatTime(now)
	}
	if isTerminalNodeInstance(status) {
		finishedAt = formatTime(now)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE node_instances
		SET status = ?,
			output = CASE WHEN ? != '' THEN ? ELSE output END,
			error = CASE WHEN ? != '' THEN ? ELSE error END,
			updated_at = ?,
			started_at = COALESCE(started_at, ?),
			finished_at = COALESCE(finished_at, ?)
		WHERE workflow_instance_id = ? AND node_id = ?`, status, output, output, message, message, formatTime(now), startedAt, finishedAt, workflowInstanceID, nodeID)
	return requireUpdated(res, err)
}

func (s *Store) AddEventInstance(ctx context.Context, workflowInstanceID, nodeID, body string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO event_instances(workflow_instance_id, node_id, body, created_at, consumed)
		VALUES (?, ?, ?, ?, 0)`, workflowInstanceID, nodeID, body, formatTime(time.Now().UTC()))
	return err
}

func (s *Store) ConsumeEventInstance(ctx context.Context, workflowInstanceID, nodeID string) (EventInstance, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return EventInstance{}, false, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id, workflow_instance_id, node_id, body, created_at, consumed
		FROM event_instances WHERE workflow_instance_id = ? AND node_id = ? AND consumed = 0 ORDER BY id LIMIT 1`, workflowInstanceID, nodeID)
	var event EventInstance
	var createdAt string
	var consumed int
	err = row.Scan(&event.ID, &event.WorkflowInstanceID, &event.NodeID, &event.Body, &createdAt, &consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return EventInstance{}, false, nil
	}
	if err != nil {
		return EventInstance{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_instances SET consumed = 1 WHERE id = ?`, event.ID); err != nil {
		return EventInstance{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return EventInstance{}, false, err
	}
	event.CreatedAt = parseTime(createdAt)
	event.Consumed = consumed != 0
	return event, true, nil
}

func (s *Store) AddLog(ctx context.Context, workflowInstanceID, nodeID, level, message string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workflow_logs(workflow_instance_id, node_id, level, message, created_at)
		VALUES (?, ?, ?, ?, ?)`, workflowInstanceID, nodeID, level, message, formatTime(time.Now().UTC()))
	return err
}

func (s *Store) ListLogs(ctx context.Context, workflowInstanceID string) ([]WorkflowLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, workflow_instance_id, node_id, level, message, created_at
		FROM workflow_logs WHERE workflow_instance_id = ? ORDER BY id`, workflowInstanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var logs []WorkflowLog
	for rows.Next() {
		var log WorkflowLog
		var createdAt string
		if err := rows.Scan(&log.ID, &log.WorkflowInstanceID, &log.NodeID, &log.Level, &log.Message, &createdAt); err != nil {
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
	if _, err := tx.ExecContext(ctx, `UPDATE node_instances SET status = ?, updated_at = ?
		WHERE status = ?`, NodeInstanceStatusPending, formatTime(time.Now().UTC()), NodeInstanceStatusRunning); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workflow_instances SET status = ?, updated_at = ?
		WHERE status = ?`, WorkflowInstanceStatusPending, formatTime(time.Now().UTC()), WorkflowInstanceStatusRunning); err != nil {
		return err
	}
	return tx.Commit()
}

func scanWorkflowInstance(rows *sql.Rows) (WorkflowInstance, error) {
	var instance WorkflowInstance
	var createdAt, updatedAt string
	var startedAt, finishedAt sql.NullString
	err := rows.Scan(&instance.ID, &instance.WorkflowID, &instance.Status, &instance.Context, &instance.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
	if err != nil {
		return instance, err
	}
	instance.CreatedAt = parseTime(createdAt)
	instance.UpdatedAt = parseTime(updatedAt)
	instance.StartedAt = parseNullTime(startedAt)
	instance.FinishedAt = parseNullTime(finishedAt)
	return instance, nil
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

func isTerminalWorkflowInstance(status string) bool {
	return status == WorkflowInstanceStatusSucceeded || status == WorkflowInstanceStatusFailed || status == WorkflowInstanceStatusCanceled
}

func isTerminalNodeInstance(status string) bool {
	return status == NodeInstanceStatusSucceeded || status == NodeInstanceStatusFailed || status == NodeInstanceStatusCanceled || status == NodeInstanceStatusSkipped || status == NodeInstanceStatusBlocked
}

func NewWorkflowInstanceID() string {
	return fmt.Sprintf("instance_%d", time.Now().UTC().UnixNano())
}
