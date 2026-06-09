package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = sql.ErrNoRows

const supportedSchemaVersion = 3

type Store struct {
	db   *sql.DB
	path string
}

type migration struct {
	version int
	name    string
	up      func(context.Context, *sql.Tx) error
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
	store := &Store{db: db, path: path}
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
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_definitions (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL,
			cwd TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_instances (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			workflow_version INTEGER NOT NULL DEFAULT 1,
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
	}
	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if err := s.runMigrations(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) runMigrations(ctx context.Context) error {
	current, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	if current > supportedSchemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d", current, supportedSchemaVersion)
	}
	pending := []migration{}
	for _, mig := range s.migrations() {
		if mig.version > current {
			pending = append(pending, mig)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	backupPath, err := s.backupBeforeMigration(pending[0].version)
	if err != nil {
		return err
	}
	for _, mig := range pending {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := mig.up(ctx, tx); err != nil {
			_ = tx.Rollback()
			if backupPath != "" {
				return fmt.Errorf("migration %d (%s) failed; backup: %s: %w", mig.version, mig.name, backupPath, err)
			}
			return fmt.Errorf("migration %d (%s) failed: %w", mig.version, mig.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`, mig.version, mig.name, formatTime(time.Now().UTC())); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) migrations() []migration {
	return []migration{
		{version: 1, name: "normalize_workflow_logs", up: migrateWorkflowLogs},
		{version: 2, name: "workflow_versions", up: migrateWorkflowVersions},
		{version: 3, name: "workflow_version_descriptions", up: migrateWorkflowVersionDescriptions},
	}
}

func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var version sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version)
	if err != nil {
		return 0, err
	}
	if !version.Valid {
		return 0, nil
	}
	return int(version.Int64), nil
}

func (s *Store) backupBeforeMigration(nextVersion int) (string, error) {
	if s.path == "" || s.path == ":memory:" {
		return "", nil
	}
	if _, err := os.Stat(s.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	backupDir := filepath.Join(filepath.Dir(s.path), "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-before-v%d.db", strings.TrimSuffix(filepath.Base(s.path), filepath.Ext(s.path)), time.Now().UTC().Format("20060102-150405"), nextVersion)
	backupPath := filepath.Join(backupDir, name)
	src, err := os.Open(s.path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dst, err := os.OpenFile(backupPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		return "", err
	}
	return backupPath, nil
}

func migrateWorkflowLogs(ctx context.Context, tx *sql.Tx) error {
	columns, err := txTableColumns(ctx, tx, "workflow_logs")
	if err != nil {
		return err
	}
	if columns["workflow_instance_id"] {
		return nil
	}
	if !columns["run_id"] {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE workflow_logs RENAME TO workflow_logs_old`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE workflow_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		workflow_instance_id TEXT NOT NULL,
		node_id TEXT NOT NULL DEFAULT '',
		level TEXT NOT NULL,
		message TEXT NOT NULL,
		created_at TEXT NOT NULL,
		FOREIGN KEY(workflow_instance_id) REFERENCES workflow_instances(id) ON DELETE CASCADE
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_logs(id, workflow_instance_id, node_id, level, message, created_at)
		SELECT id, run_id, node_id, level, message, created_at FROM workflow_logs_old`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE workflow_logs_old`); err != nil {
		return err
	}
	return nil
}

func migrateWorkflowVersions(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS workflow_types (
		id TEXT PRIMARY KEY,
		latest_version INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS workflow_versions (
		workflow_id TEXT NOT NULL,
		version INTEGER NOT NULL,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		source TEXT NOT NULL,
		cwd TEXT NOT NULL,
		body TEXT NOT NULL,
		body_hash TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY(workflow_id, version),
		FOREIGN KEY(workflow_id) REFERENCES workflow_types(id) ON DELETE CASCADE
	)`); err != nil {
		return err
	}
	columns, err := txTableColumns(ctx, tx, "workflow_instances")
	if err != nil {
		return err
	}
	if !columns["workflow_version"] {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE workflow_instances ADD COLUMN workflow_version INTEGER NOT NULL DEFAULT 1`); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, source, cwd, body, created_at, updated_at FROM workflow_definitions`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rec WorkflowDefinitionRecord
		var createdAt, updatedAt string
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Source, &rec.CWD, &rec.Body, &createdAt, &updatedAt); err != nil {
			return err
		}
		rec.CreatedAt = parseTime(createdAt)
		rec.UpdatedAt = parseTime(updatedAt)
		rec.Version = 1
		rec.BodyHash = workflowBodyHash(rec.Body)
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO workflow_types(id, latest_version, created_at, updated_at)
			VALUES (?, 1, ?, ?)`, rec.ID, formatTime(rec.CreatedAt), formatTime(rec.UpdatedAt)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO workflow_versions(workflow_id, version, name, description, source, cwd, body, body_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, rec.ID, rec.Version, rec.Name, rec.Description, rec.Source, rec.CWD, rec.Body, rec.BodyHash, formatTime(rec.UpdatedAt)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func migrateWorkflowVersionDescriptions(ctx context.Context, tx *sql.Tx) error {
	columns, err := txTableColumns(ctx, tx, "workflow_versions")
	if err != nil {
		return err
	}
	if !columns["description"] {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE workflow_versions ADD COLUMN description TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) tableColumns(ctx context.Context, table string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name string
		var columnType string
		var notNull int
		var defaultValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func txTableColumns(ctx context.Context, tx *sql.Tx, table string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name string
		var columnType string
		var notNull int
		var defaultValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

func (s *Store) SaveWorkflowDefinition(ctx context.Context, rec WorkflowDefinitionRecord) error {
	_, err := s.SaveWorkflowDefinitionVersion(ctx, rec)
	return err
}

func (s *Store) SaveWorkflowDefinitionVersion(ctx context.Context, rec WorkflowDefinitionRecord) (SaveWorkflowDefinitionResult, error) {
	now := time.Now().UTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	rec.BodyHash = workflowBodyHash(rec.Body)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SaveWorkflowDefinitionResult{}, err
	}
	defer tx.Rollback()

	var latestVersion int
	err = tx.QueryRowContext(ctx, `SELECT latest_version FROM workflow_types WHERE id = ?`, rec.ID).Scan(&latestVersion)
	if errors.Is(err, sql.ErrNoRows) {
		rec.Version = 1
		if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_types(id, latest_version, created_at, updated_at)
			VALUES (?, ?, ?, ?)`, rec.ID, rec.Version, formatTime(rec.CreatedAt), formatTime(rec.UpdatedAt)); err != nil {
			return SaveWorkflowDefinitionResult{}, err
		}
	} else if err != nil {
		return SaveWorkflowDefinitionResult{}, err
	} else {
		latest, err := getWorkflowDefinitionTx(ctx, tx, rec.ID, latestVersion)
		if err != nil {
			return SaveWorkflowDefinitionResult{}, err
		}
		if latest.BodyHash == rec.BodyHash {
			return SaveWorkflowDefinitionResult{Record: latest, Latest: true, Unchanged: true}, tx.Commit()
		}
		rec.Version = latestVersion + 1
		if _, err := tx.ExecContext(ctx, `UPDATE workflow_types SET latest_version = ?, updated_at = ? WHERE id = ?`, rec.Version, formatTime(rec.UpdatedAt), rec.ID); err != nil {
			return SaveWorkflowDefinitionResult{}, err
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_versions(workflow_id, version, name, description, source, cwd, body, body_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, rec.ID, rec.Version, rec.Name, rec.Description, rec.Source, rec.CWD, rec.Body, rec.BodyHash, formatTime(rec.UpdatedAt)); err != nil {
		return SaveWorkflowDefinitionResult{}, err
	}
	// Keep the legacy table as a latest-definition compatibility layer while versioned paths take over.
	if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_definitions(id, name, source, cwd, body, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			source = excluded.source,
			cwd = excluded.cwd,
			body = excluded.body,
			updated_at = excluded.updated_at`,
		rec.ID, rec.Name, rec.Source, rec.CWD, rec.Body, formatTime(rec.CreatedAt), formatTime(rec.UpdatedAt)); err != nil {
		return SaveWorkflowDefinitionResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SaveWorkflowDefinitionResult{}, err
	}
	return SaveWorkflowDefinitionResult{Record: rec, Latest: true, Unchanged: false}, nil
}

func (s *Store) GetWorkflowDefinition(ctx context.Context, id string) (WorkflowDefinitionRecord, error) {
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT latest_version FROM workflow_types WHERE id = ?`, id).Scan(&version); err != nil {
		return WorkflowDefinitionRecord{}, err
	}
	return s.GetWorkflowDefinitionVersion(ctx, id, version)
}

func (s *Store) GetWorkflowDefinitionVersion(ctx context.Context, id string, version int) (WorkflowDefinitionRecord, error) {
	return getWorkflowDefinitionDB(ctx, s.db, id, version)
}

func (s *Store) ListWorkflowDefinitions(ctx context.Context, limit int) ([]WorkflowType, error) {
	query := `SELECT wt.id, wv.version, wv.name, wv.description, wv.source, wv.cwd, wv.body_hash, wt.created_at, wt.updated_at
		FROM workflow_types wt
		JOIN workflow_versions wv ON wv.workflow_id = wt.id AND wv.version = wt.latest_version
		ORDER BY wt.updated_at DESC, wt.created_at DESC`
	var args []any
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var definitions []WorkflowType
	for rows.Next() {
		var rec WorkflowType
		var createdAt, updatedAt string
		if err := rows.Scan(&rec.ID, &rec.LatestVersion, &rec.Name, &rec.Description, &rec.Source, &rec.CWD, &rec.BodyHash, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		rec.CreatedAt = parseTime(createdAt)
		rec.UpdatedAt = parseTime(updatedAt)
		definitions = append(definitions, rec)
	}
	return definitions, rows.Err()
}

func (s *Store) ListWorkflowDefinitionVersions(ctx context.Context, workflowID string) ([]WorkflowDefinitionRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workflow_id, version, name, description, source, cwd, body, body_hash, created_at
		FROM workflow_versions WHERE workflow_id = ? ORDER BY version DESC`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []WorkflowDefinitionRecord
	for rows.Next() {
		var rec WorkflowDefinitionRecord
		var createdAt string
		if err := rows.Scan(&rec.ID, &rec.Version, &rec.Name, &rec.Description, &rec.Source, &rec.CWD, &rec.Body, &rec.BodyHash, &createdAt); err != nil {
			return nil, err
		}
		rec.CreatedAt = parseTime(createdAt)
		rec.UpdatedAt = rec.CreatedAt
		versions = append(versions, rec)
	}
	return versions, rows.Err()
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
	if instance.WorkflowVersion == 0 {
		if err := tx.QueryRowContext(ctx, `SELECT latest_version FROM workflow_types WHERE id = ?`, instance.WorkflowID).Scan(&instance.WorkflowVersion); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_instances(id, workflow_id, workflow_version, status, context, error, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		instance.ID, instance.WorkflowID, instance.WorkflowVersion, instance.Status, instance.Context, instance.Error, formatTime(instance.CreatedAt), formatTime(instance.UpdatedAt))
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
	row := s.db.QueryRowContext(ctx, `SELECT id, workflow_id, workflow_version, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_instances WHERE id = ?`, id)
	var instance WorkflowInstance
	var createdAt, updatedAt string
	var startedAt, finishedAt sql.NullString
	err := row.Scan(&instance.ID, &instance.WorkflowID, &instance.WorkflowVersion, &instance.Status, &instance.Context, &instance.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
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
	query := `SELECT id, workflow_id, workflow_version, status, context, error, created_at, updated_at, started_at, finished_at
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

func (s *Store) ListWorkflowInstances(ctx context.Context, limit int) ([]WorkflowInstance, error) {
	query := `SELECT id, workflow_id, workflow_version, status, context, error, created_at, updated_at, started_at, finished_at
		FROM workflow_instances
		ORDER BY updated_at DESC, created_at DESC`
	var args []any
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

func (s *Store) SystemStatus(ctx context.Context) (SystemStatus, error) {
	version, err := s.SchemaVersion(ctx)
	if err != nil {
		return SystemStatus{}, err
	}
	status := SystemStatus{SchemaVersion: version, SupportedSchemaVersion: supportedSchemaVersion, InstancesByStatus: map[string]int{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workflow_types`).Scan(&status.WorkflowDefinitions); err != nil {
		return status, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM workflow_instances GROUP BY status`)
	if err != nil {
		return status, err
	}
	defer rows.Close()
	for rows.Next() {
		var instanceStatus string
		var count int
		if err := rows.Scan(&instanceStatus, &count); err != nil {
			return status, err
		}
		status.InstancesByStatus[instanceStatus] = count
		status.WorkflowInstances += count
	}
	if err := rows.Err(); err != nil {
		return status, err
	}
	status.RunnableInstances = status.InstancesByStatus[WorkflowInstanceStatusPending] + status.InstancesByStatus[WorkflowInstanceStatusRunning]
	status.WaitingInstances = status.InstancesByStatus[WorkflowInstanceStatusWaiting]
	return status, nil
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
	err := rows.Scan(&instance.ID, &instance.WorkflowID, &instance.WorkflowVersion, &instance.Status, &instance.Context, &instance.Error, &createdAt, &updatedAt, &startedAt, &finishedAt)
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

func getWorkflowDefinitionDB(ctx context.Context, db *sql.DB, id string, version int) (WorkflowDefinitionRecord, error) {
	row := db.QueryRowContext(ctx, `SELECT workflow_id, version, name, description, source, cwd, body, body_hash, created_at
		FROM workflow_versions WHERE workflow_id = ? AND version = ?`, id, version)
	return scanWorkflowDefinition(row)
}

func getWorkflowDefinitionTx(ctx context.Context, tx *sql.Tx, id string, version int) (WorkflowDefinitionRecord, error) {
	row := tx.QueryRowContext(ctx, `SELECT workflow_id, version, name, description, source, cwd, body, body_hash, created_at
		FROM workflow_versions WHERE workflow_id = ? AND version = ?`, id, version)
	return scanWorkflowDefinition(row)
}

type workflowDefinitionScanner interface {
	Scan(dest ...any) error
}

func scanWorkflowDefinition(row workflowDefinitionScanner) (WorkflowDefinitionRecord, error) {
	var rec WorkflowDefinitionRecord
	var createdAt string
	if err := row.Scan(&rec.ID, &rec.Version, &rec.Name, &rec.Description, &rec.Source, &rec.CWD, &rec.Body, &rec.BodyHash, &createdAt); err != nil {
		return rec, err
	}
	rec.CreatedAt = parseTime(createdAt)
	rec.UpdatedAt = rec.CreatedAt
	return rec, nil
}

func workflowBodyHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}
