package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/projectfiles"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
)

const skipProjectFiles = "cavitate:skip-project-files"

var projectFileColumns = map[string][]string{
	"projects":            {"description", "root_path", "prompt", "prompt_profiles_json", "llama_cpp_model_path", "llama_cpp_model_name"},
	"agent_workspaces":    {"state"},
	"agent_memories":      {"text"},
	"agent_conversations": {"history"},
	"agent_api_sessions":  {"messages"},
	"agent_workflows":     {"definition"},
	"agent_workflow_runs": {"input", "output", "steps"},
	"agent_delegations":   {"task", "result"},
	"agent_schedules":     {"prompt"},
}

func rawProjectDB(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{NewDB: true}).Set(skipProjectFiles, true)
}
func fileString(v any) string {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func fileKeys(table string) []string {
	switch table {
	case "agent_workspaces":
		return []string{"project_id"}
	case "agent_conversations":
		return []string{"project_id", "chat_id"}
	case "agent_api_sessions":
		return []string{"project_id", "agent_id", "session_id"}
	default:
		return []string{"id"}
	}
}
func rowIdentity(table string, row map[string]any) map[string]any {
	keys := map[string]any{}
	for _, key := range fileKeys(table) {
		keys[key] = row[key]
	}
	return keys
}
func fileRowID(table string, row map[string]any) string {
	switch table {
	case "agent_conversations":
		return fileString(row["chat_id"])
	case "agent_api_sessions":
		sum := sha256.Sum256([]byte(fileString(row["session_id"])))
		return hex.EncodeToString(sum[:])
	case "agent_workspaces":
		return fileString(row["project_id"])
	default:
		return fileString(row["id"])
	}
}
func fileOwner(table string, row map[string]any) string {
	if table == "projects" {
		return fileString(row["id"])
	}
	return fileString(row["project_id"])
}

// Payload files are immutable. A SQL transaction publishes their references;
// rollback leaves only unreferenced revisions, never changes the active files.
func installProjectFileCallbacks(db *gorm.DB, files *projectfiles.Store) error {
	enabled := func(tx *gorm.DB) bool {
		skip, _ := tx.Get(skipProjectFiles)
		return tx.Error == nil && skip != true && len(projectFileColumns[tx.Statement.Table]) > 0
	}
	hydrate := func(tx *gorm.DB) {
		if !enabled(tx) {
			return
		}
		if err := visitProjectPayloads(tx, func(column, value string) (string, error) { return files.Get(tx.Statement.Table, column, value) }); err != nil {
			tx.AddError(err)
		}
	}
	if err := db.Callback().Query().After("gorm:query").Before("gorm:after_query").Register("cavitate:load-project-files", hydrate); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gorm:after_create").Before("gorm:commit_or_rollback_transaction").Register("cavitate:create-project-files", func(tx *gorm.DB) {
		if !enabled(tx) || tx.RowsAffected == 0 {
			return
		}
		// Query the inserted record using its assigned identity. This also supports
		// map inserts used by portable project import.
		ids := projectRecordIDs(tx)
		if len(ids) != 1 {
			tx.AddError(errors.New("project payload inserts require one record"))
			return
		}
		var row map[string]any
		raw := rawProjectDB(tx)
		if err := raw.Table(tx.Statement.Table).Where(ids[0]).Take(&row).Error; err != nil {
			tx.AddError(err)
			return
		}
		updates, err := externalizeProjectRow(files, tx.Statement.Table, row)
		if err == nil {
			err = rawProjectDB(tx).Table(tx.Statement.Table).Where(ids[0]).Updates(updates).Error
		}
		if err != nil {
			tx.AddError(err)
		}
	}); err != nil {
		return err
	}
	return db.Callback().Update().Before("gorm:update").Register("cavitate:update-project-files", func(tx *gorm.DB) {
		if !enabled(tx) {
			return
		}
		hasPayload := false
		if err := visitProjectPayloads(tx, func(column, value string) (string, error) { hasPayload = true; return value, nil }); err != nil {
			tx.AddError(err)
			return
		}
		if !hasPayload {
			return
		}
		query := rawProjectDB(tx).Table(tx.Statement.Table)
		if where, ok := tx.Statement.Clauses["WHERE"]; ok {
			query = query.Clauses(where.Expression)
		}
		ids := projectRecordIDs(tx)
		if len(ids) > 0 {
			if len(ids) != 1 {
				tx.AddError(errors.New("project payload updates require one identity"))
				return
			}
			query = query.Where(ids[0])
		}
		var rows []map[string]any
		if err := query.Find(&rows).Error; err != nil {
			tx.AddError(err)
			return
		}
		if len(rows) == 0 {
			return
		}
		if len(rows) != 1 {
			tx.AddError(errors.New("project payload updates require one record"))
			return
		}
		row := rows[0]
		// Replace SQL assignment values without changing the caller's map/struct.
		// The update callback consumes these assignments instead of rebuilding them.
		assignments := clause.Set{}
		// ConvertToAssignments preserves GORM's primary-key, select/omit, timestamps,
		// and optimistic version conditions before we replace only payload values.
		assignments = callbacks.ConvertToAssignments(tx.Statement)
		for i := range assignments {
			for _, column := range projectFileColumns[tx.Statement.Table] {
				if assignments[i].Column.Name != column {
					continue
				}
				text, ok := assignments[i].Value.(string)
				if !ok {
					continue
				}
				ref, err := files.Put(tx.Statement.Table, column, fileOwner(tx.Statement.Table, row), fileString(row["agent_id"]), fileRowID(tx.Statement.Table, row), text)
				if err != nil {
					tx.AddError(err)
					return
				}
				assignments[i].Value = ref
			}
		}
		tx.Statement.AddClause(assignments)
	})
}

func externalizeProjectRow(files *projectfiles.Store, table string, row map[string]any) (map[string]any, error) {
	updates := map[string]any{}
	for _, column := range projectFileColumns[table] {
		value, ok := row[column]
		if !ok {
			continue
		}
		ref, err := files.Put(table, column, fileOwner(table, row), fileString(row["agent_id"]), fileRowID(table, row), fileString(value))
		if err != nil {
			return nil, err
		}
		updates[column] = ref
	}
	return updates, nil
}

// visitProjectPayloads handles typed runtime queries and map-based ZIP transfer.
func visitProjectPayloads(tx *gorm.DB, change func(string, string) (string, error)) error {
	var visit func(reflect.Value) error
	visit = func(v reflect.Value) error {
		if !v.IsValid() {
			return nil
		}
		if v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return nil
			}
			return visit(v.Elem())
		}
		switch v.Kind() {
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				if err := visit(v.Index(i)); err != nil {
					return err
				}
			}
		case reflect.Map:
			if v.Type().Key().Kind() != reflect.String {
				return nil
			}
			for _, column := range projectFileColumns[tx.Statement.Table] {
				key := reflect.ValueOf(column).Convert(v.Type().Key())
				value := v.MapIndex(key)
				if !value.IsValid() {
					continue
				}
				text, ok := value.Interface().(string)
				if !ok {
					if b, yes := value.Interface().([]byte); yes {
						text = string(b)
						ok = true
					}
				}
				if !ok {
					continue
				}
				next, err := change(column, text)
				if err != nil {
					return err
				}
				v.SetMapIndex(key, reflect.ValueOf(next).Convert(v.Type().Elem()))
			}
		case reflect.Struct:
			if tx.Statement.Schema == nil {
				return nil
			}
			for _, column := range projectFileColumns[tx.Statement.Table] {
				f := tx.Statement.Schema.FieldsByDBName[column]
				if f == nil {
					continue
				}
				field := v.FieldByName(f.Name)
				if !field.IsValid() || field.Kind() != reflect.String || !field.CanSet() {
					continue
				}
				if tx.Statement.Selects != nil && !selectedProjectColumn(tx, column, f.Name) {
					continue
				}
				next, err := change(column, field.String())
				if err != nil {
					return err
				}
				field.SetString(next)
			}
		}
		return nil
	}
	return visit(reflect.ValueOf(tx.Statement.Dest))
}
func selectedProjectColumn(tx *gorm.DB, column, name string) bool {
	for _, s := range tx.Statement.Selects {
		if s == "*" || s == column || s == name {
			return true
		}
	}
	return false
}
func projectRecordIDs(tx *gorm.DB) []map[string]any {
	var result []map[string]any
	var visit func(reflect.Value)
	visit = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if !v.IsNil() {
				visit(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Array, reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				visit(v.Index(i))
			}
		case reflect.Map, reflect.Struct:
			keys := map[string]any{}
			for _, key := range fileKeys(tx.Statement.Table) {
				if v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.String {
					value := v.MapIndex(reflect.ValueOf(key).Convert(v.Type().Key()))
					if value.IsValid() && fileString(value.Interface()) != "" && fileString(value.Interface()) != "0" {
						keys[key] = value.Interface()
					}
				} else if v.Kind() == reflect.Struct && tx.Statement.Schema != nil {
					if f := tx.Statement.Schema.FieldsByDBName[key]; f != nil {
						value, zero := f.ValueOf(tx.Statement.Context, v)
						if !zero {
							keys[key] = value
						}
					}
				}
			}
			if len(keys) > 0 {
				result = append(result, keys)
			}
		}
	}
	visit(reflect.ValueOf(tx.Statement.Model))
	if len(result) == 0 {
		visit(reflect.ValueOf(tx.Statement.Dest))
	}
	return result
}

// VerifyProjectFiles traverses every active reference, failing closed on missing
// or malformed files rather than silently reverting to stale SQL contents.
func (s *Store) VerifyProjectFiles() error {
	for table, columns := range projectFileColumns {
		var rows []map[string]any
		if err := rawProjectDB(s.db).Table(table).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			for _, column := range columns {
				ref := fileString(row[column])
				if !strings.HasPrefix(ref, projectfiles.Prefix) {
					return fmt.Errorf("%s.%s has not been migrated", table, column)
				}
				if _, err := projectfiles.New(s.dataRoot).Get(table, column, ref); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func migrateProjectFiles(db *gorm.DB, root string) error {
	files := projectfiles.New(root)
	pending := map[string][]map[string]any{}
	for table, columns := range projectFileColumns {
		var rows []map[string]any
		if err := rawProjectDB(db).Table(table).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			dirty := false
			for _, column := range columns {
				if !strings.HasPrefix(fileString(row[column]), projectfiles.Prefix) {
					dirty = true
				}
			}
			if dirty {
				pending[table] = append(pending[table], row)
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	// Preserve a consistent SQLite snapshot before publishing any file references.
	// Keep it for rollback with the old binary; never edit or truncate the original.
	backupDir := filepath.Join(root, "backups", "project-files")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return err
	}
	backup := filepath.Join(backupDir, "before-"+time.Now().UTC().Format("20060102T150405.000000000")+".db")
	if err := db.Exec("VACUUM INTO ?", backup).Error; err != nil {
		return fmt.Errorf("project file migration backup: %w", err)
	}
	if err := os.Chmod(backup, 0600); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for table, rows := range pending {
			for _, row := range rows {
				updates := map[string]any{}
				for _, column := range projectFileColumns[table] {
					value := fileString(row[column])
					if strings.HasPrefix(value, projectfiles.Prefix) {
						continue
					}
					ref, err := files.Put(table, column, fileOwner(table, row), fileString(row["agent_id"]), fileRowID(table, row), value)
					if err != nil {
						return err
					}
					decoded, err := files.Get(table, column, ref)
					if err != nil {
						return err
					}
					// Workspace JSON is normalized/split; compare semantically.
					if table == "agent_workspaces" {
						var a, b any
						if json.Unmarshal([]byte(value), &a) != nil || json.Unmarshal([]byte(decoded), &b) != nil || !reflect.DeepEqual(a, b) {
							return errors.New("workspace migration verification failed")
						}
					} else if decoded != value {
						return errors.New("project migration verification failed")
					}
					updates[column] = ref
				}
				if err := rawProjectDB(tx).Table(table).Where(rowIdentity(table, row)).Updates(updates).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}
