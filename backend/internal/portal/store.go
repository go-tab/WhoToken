package portal

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	envDBKey       = "WHOTOKEN_DB"
	defaultDBPath  = "data/whotoken.db"
	portalTableSQL = `CREATE TABLE IF NOT EXISTS portals (
		name TEXT PRIMARY KEY,
		display_name TEXT NOT NULL DEFAULT '',
		category TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'jeecg',
		base_url TEXT NOT NULL DEFAULT '',
		introspect_path TEXT NOT NULL DEFAULT '',
		third_type TEXT NOT NULL DEFAULT '',
		tenant_id TEXT NOT NULL DEFAULT '',
		timeout_ms INTEGER NOT NULL DEFAULT 5000,
		enabled INTEGER NOT NULL DEFAULT 1,
		extra_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL
	)`
)

// ErrNotFound 表示 SQLite 配置不存在。
var ErrNotFound = errors.New("配置不存在")

// PortalInput 是页面增删改查提交的配置字段。
type PortalInput struct {
	Name           string `json:"name"`
	DisplayName    string `json:"display_name"`
	Category       string `json:"category"`
	Enabled        bool   `json:"enabled"`
	Kind           string `json:"kind"`
	BaseURL        string `json:"base_url"`
	IntrospectPath string `json:"introspect_path"`
	ThirdType      string `json:"third_type"`
	TenantID       string `json:"tenant_id"`
	TimeoutMS      int    `json:"timeout_ms"`
	ExtraJSON      string `json:"extra_json"`
}

func dbPath() string {
	if value := strings.TrimSpace(os.Getenv(envDBKey)); value != "" {
		return value
	}
	return defaultDBPath
}

func openDB() (*sql.DB, error) {
	path := dbPath()
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("创建数据库目录失败: %w", err)
			}
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func initSchema(db *sql.DB) error {
	for _, stmt := range []string{portalTableSQL, apiTableSQL, metaTableSQL, apiIndexSQL} {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化数据库失败: %w", err)
		}
	}
	hasCategory, err := hasColumn(db, "category")
	if err != nil {
		return fmt.Errorf("检查数据库结构失败: %w", err)
	}
	if !hasCategory {
		if _, err := db.Exec(`ALTER TABLE portals ADD COLUMN category TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("补充 category 字段失败: %w", err)
		}
	}
	return nil
}

func hasColumn(db *sql.DB, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(portals)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func loadSQLite() ([]Portal, error) {
	db, err := openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT name, display_name, category, kind, base_url, introspect_path, third_type, tenant_id, timeout_ms, enabled, extra_json FROM portals`)
	if err != nil {
		return nil, fmt.Errorf("读取 SQLite 配置失败: %w", err)
	}
	defer rows.Close()

	var out []Portal
	for rows.Next() {
		var p Portal
		var enabled int
		if err := rows.Scan(
			&p.Name, &p.DisplayName, &p.Category, &p.Kind, &p.BaseURL, &p.IntrospectPath,
			&p.ThirdType, &p.TenantID, &p.TimeoutMS, &enabled, &p.ExtraJSON,
		); err != nil {
			return nil, fmt.Errorf("读取 SQLite 配置失败: %w", err)
		}
		p.Enabled = enabled != 0
		p.Source = SourceSQLite
		p.Name = strings.TrimSpace(p.Name)
		p.Kind = strings.TrimSpace(p.Kind)
		p.Category = strings.TrimSpace(p.Category)
		if p.Kind == "" {
			p.Kind = KindJeecg
		}
		if p.Category == "" {
			p.Category = defaultCategory(p.Kind)
		}
		if p.TimeoutMS <= 0 {
			p.TimeoutMS = 5000
		}
		if strings.TrimSpace(p.ExtraJSON) == "" {
			p.ExtraJSON = "{}"
		}
		if p.Enabled {
			if err := normalize(&p); err != nil {
				return nil, fmt.Errorf("sqlite: portal %q: %w", p.Name, err)
			}
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取 SQLite 配置失败: %w", err)
	}
	return out, nil
}

// CreatePortal 新增一条 SQLite 配置。
func CreatePortal(input PortalInput) (Portal, error) {
	p, err := portalFromInput(input, "")
	if err != nil {
		return Portal{}, err
	}
	db, err := openDB()
	if err != nil {
		return Portal{}, err
	}
	defer db.Close()

	_, err = db.Exec(`INSERT INTO portals
		(name, display_name, category, kind, base_url, introspect_path, third_type, tenant_id, timeout_ms, enabled, extra_json, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.DisplayName, p.Category, p.Kind, p.BaseURL, p.IntrospectPath, p.ThirdType,
		p.TenantID, p.TimeoutMS, boolToInt(p.Enabled), p.ExtraJSON, nowString())
	if err != nil {
		return Portal{}, fmt.Errorf("创建配置失败: %w", err)
	}
	return p, nil
}

// UpdatePortal 修改一条 SQLite 配置。name 是路径参数，不允许通过请求体改名。
func UpdatePortal(name string, input PortalInput) (Portal, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Portal{}, fmt.Errorf("name 不能为空")
	}
	p, err := portalFromInput(input, name)
	if err != nil {
		return Portal{}, err
	}
	db, err := openDB()
	if err != nil {
		return Portal{}, err
	}
	defer db.Close()

	result, err := db.Exec(`UPDATE portals SET
		display_name = ?, category = ?, kind = ?, base_url = ?, introspect_path = ?, third_type = ?, tenant_id = ?,
		timeout_ms = ?, enabled = ?, extra_json = ?, updated_at = ?
		WHERE name = ?`,
		p.DisplayName, p.Category, p.Kind, p.BaseURL, p.IntrospectPath, p.ThirdType, p.TenantID,
		p.TimeoutMS, boolToInt(p.Enabled), p.ExtraJSON, nowString(), name)
	if err != nil {
		return Portal{}, fmt.Errorf("更新配置失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Portal{}, fmt.Errorf("更新配置失败: %w", err)
	}
	if affected == 0 {
		return Portal{}, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	return p, nil
}

// DeletePortal 删除一条 SQLite 配置。YAML demo 不受影响。
func DeletePortal(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("name 不能为空")
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	result, err := db.Exec(`DELETE FROM portals WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("删除配置失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除配置失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	if err := deleteAPIsForPortal(db, name); err != nil {
		return err
	}
	return nil
}

func portalFromInput(input PortalInput, fixedName string) (Portal, error) {
	name := strings.TrimSpace(input.Name)
	if fixedName != "" {
		if name != "" && name != fixedName {
			return Portal{}, fmt.Errorf("请求体 name 与路径 name 不一致")
		}
		name = fixedName
	}
	extraJSON, err := normalizeExtraJSON(input.ExtraJSON)
	if err != nil {
		return Portal{}, err
	}
	p := Portal{
		Name:           name,
		DisplayName:    strings.TrimSpace(input.DisplayName),
		Category:       strings.TrimSpace(input.Category),
		Enabled:        input.Enabled,
		Kind:           strings.TrimSpace(input.Kind),
		BaseURL:        strings.TrimSpace(input.BaseURL),
		IntrospectPath: strings.TrimSpace(input.IntrospectPath),
		ThirdType:      strings.TrimSpace(input.ThirdType),
		TenantID:       strings.TrimSpace(input.TenantID),
		TimeoutMS:      input.TimeoutMS,
		ExtraJSON:      extraJSON,
		Source:         SourceSQLite,
	}
	if err := normalize(&p); err != nil {
		return Portal{}, err
	}
	return p, nil
}

func normalizeExtraJSON(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "{}", nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return "", fmt.Errorf("extra_json 必须是 JSON 对象: %w", err)
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return "", fmt.Errorf("extra_json 格式错误: %w", err)
	}
	return string(encoded), nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339)
}
