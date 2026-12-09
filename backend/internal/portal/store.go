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
		token_sources TEXT NOT NULL DEFAULT '["query:jeecgtoken"]',
		third_type TEXT NOT NULL DEFAULT '',
		tenant_id TEXT NOT NULL DEFAULT '',
		timeout_ms INTEGER NOT NULL DEFAULT 5000,
		enabled INTEGER NOT NULL DEFAULT 1,
		tested INTEGER NOT NULL DEFAULT 1,
		extra_json TEXT NOT NULL DEFAULT '{}',
		account_mode TEXT NOT NULL DEFAULT 'none',
		account_rule TEXT NOT NULL DEFAULT '',
		account_mapping TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL
	)`
)

// ErrNotFound 表示 SQLite 配置不存在。
var ErrNotFound = errors.New("配置不存在")

// PortalInput 是页面增删改查提交的配置字段。
type PortalInput struct {
	Name           string   `json:"name"`
	DisplayName    string   `json:"display_name"`
	Category       string   `json:"category"`
	Enabled        bool     `json:"enabled"`
	Tested         *bool    `json:"tested"`
	Kind           string   `json:"kind"`
	BaseURL        string   `json:"base_url"`
	IntrospectPath string   `json:"introspect_path"`
	TokenSources   []string `json:"token_sources"`
	ThirdType      string   `json:"third_type"`
	TenantID       string   `json:"tenant_id"`
	TimeoutMS      int      `json:"timeout_ms"`
	ExtraJSON      string   `json:"extra_json"`
	AccountMode    string   `json:"account_mode"`
	AccountRule    string   `json:"account_rule"`
	AccountMapping string   `json:"account_mapping"`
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
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("设置数据库等待超时失败: %w", err)
	}
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func initSchema(db *sql.DB) error {
	for _, stmt := range []string{portalTableSQL, apiTableSQL, metaTableSQL, apiIndexSQL, debugTokenTableSQL} {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化数据库失败: %w", err)
		}
	}
	hasCategory, err := hasColumn(db, "portals", "category")
	if err != nil {
		return fmt.Errorf("检查数据库结构失败: %w", err)
	}
	if !hasCategory {
		if _, err := db.Exec(`ALTER TABLE portals ADD COLUMN category TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("补充 category 字段失败: %w", err)
		}
	}
	// 账号对接方式相关的三列，老库直接加列即可（默认值等价于「不生成用户信息表」）。
	for _, column := range []struct{ name, ddl string }{
		{"account_mode", `ALTER TABLE portals ADD COLUMN account_mode TEXT NOT NULL DEFAULT 'none'`},
		{"account_rule", `ALTER TABLE portals ADD COLUMN account_rule TEXT NOT NULL DEFAULT ''`},
		{"account_mapping", `ALTER TABLE portals ADD COLUMN account_mapping TEXT NOT NULL DEFAULT '{}'`},
	} {
		exists, err := hasColumn(db, "portals", column.name)
		if err != nil {
			return fmt.Errorf("检查数据库结构失败: %w", err)
		}
		if !exists {
			if _, err := db.Exec(column.ddl); err != nil {
				return fmt.Errorf("补充 %s 字段失败: %w", column.name, err)
			}
		}
	}
	hasTokenSources, err := hasColumn(db, "portals", "token_sources")
	if err != nil {
		return fmt.Errorf("检查令牌解析配置失败: %w", err)
	}
	if !hasTokenSources {
		if _, err := db.Exec(`ALTER TABLE portals ADD COLUMN token_sources TEXT NOT NULL DEFAULT '["query:jeecgtoken"]'`); err != nil {
			return fmt.Errorf("补充 token_sources 字段失败: %w", err)
		}
	}
	tokenMarker := "schema_token_sources_backfill_v1"
	var tokenSeeded string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, tokenMarker).Scan(&tokenSeeded); err == nil {
		// 迁移已完成，避免每次打开连接都抢写锁。
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取 token_sources 迁移标记失败: %w", err)
	} else {
		tokenClaim, err := db.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)`, tokenMarker, nowString())
		if err != nil {
			return fmt.Errorf("写入 token_sources 迁移标记失败: %w", err)
		}
		tokenClaimed, err := tokenClaim.RowsAffected()
		if err != nil {
			return fmt.Errorf("检查 token_sources 迁移标记失败: %w", err)
		}
		if tokenClaimed > 0 {
			if _, err := db.Exec(
				`UPDATE portals SET token_sources = ? WHERE token_sources = '' OR token_sources = '[]' OR token_sources IS NULL`,
				encodeTokenSources(nil),
			); err != nil {
				_, _ = db.Exec(`DELETE FROM meta WHERE key = ?`, tokenMarker)
				return fmt.Errorf("补齐 token_sources 失败: %w", err)
			}
		}
	}
	hasTested, err := hasColumn(db, "portals", "tested")
	if err != nil {
		return fmt.Errorf("检查联调状态字段失败: %w", err)
	}
	if !hasTested {
		if _, err := db.Exec(`ALTER TABLE portals ADD COLUMN tested INTEGER NOT NULL DEFAULT 1`); err != nil {
			return fmt.Errorf("补充 tested 字段失败: %w", err)
		}
	}
	hasTargets, err := hasColumn(db, "portal_apis", "targets")
	if err != nil {
		return fmt.Errorf("检查接口表结构失败: %w", err)
	}
	if !hasTargets {
		if _, err := db.Exec(`ALTER TABLE portal_apis ADD COLUMN targets TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return fmt.Errorf("补充 targets 字段失败: %w", err)
		}
	}
	for _, column := range []string{"request_script", "response_script", "reference_path", "base_url"} {
		exists, err := hasColumn(db, "portal_apis", column)
		if err != nil {
			return fmt.Errorf("检查接口脚本字段失败: %w", err)
		}
		if !exists {
			stmt := "ALTER TABLE portal_apis ADD COLUMN " + column + " TEXT NOT NULL DEFAULT ''"
			if _, err := db.Exec(stmt); err != nil {
				return fmt.Errorf("补充 %s 字段失败: %w", column, err)
			}
		}
	}
	// 旧接口的实际路径本来就是模板标准路径，直接作为对标接口回填；不覆盖已填值。
	var referenceSeeded string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "schema_reference_path_v1").Scan(&referenceSeeded); err == nil {
		// 迁移已完成。
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取对标接口迁移标记失败: %w", err)
	} else {
		claim, err := db.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)`, "schema_reference_path_v1", nowString())
		if err != nil {
			return fmt.Errorf("写入对标接口迁移标记失败: %w", err)
		}
		claimed, err := claim.RowsAffected()
		if err != nil {
			return fmt.Errorf("检查对标接口迁移标记失败: %w", err)
		}
		if claimed > 0 {
			if _, err := db.Exec(`UPDATE portal_apis SET reference_path = path WHERE reference_path = ''`); err != nil {
				_, _ = db.Exec(`DELETE FROM meta WHERE key = ?`, "schema_reference_path_v1")
				return fmt.Errorf("回填对标接口失败: %w", err)
			}
		}
	}
	var scriptSeeded string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "schema_scripts_backfill_v1").Scan(&scriptSeeded); err == nil {
		// 迁移已完成。
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取脚本迁移标记失败: %w", err)
	} else {
		claim, err := db.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)`, "schema_scripts_backfill_v1", nowString())
		if err != nil {
			return fmt.Errorf("写入脚本迁移标记失败: %w", err)
		}
		claimed, err := claim.RowsAffected()
		if err != nil {
			return fmt.Errorf("检查脚本迁移标记失败: %w", err)
		}
		if claimed > 0 {
			if err := backfillStarterScripts(db); err != nil {
				_, _ = db.Exec(`DELETE FROM meta WHERE key = ?`, "schema_scripts_backfill_v1")
				return fmt.Errorf("补齐接口脚本失败: %w", err)
			}
		}
	}
	marker := "schema_targets_backfill_v1"
	var seeded string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, marker).Scan(&seeded); err == nil {
		// 迁移已完成，避免每次打开连接都抢写锁。
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取 targets 迁移标记失败: %w", err)
	} else {
		result, err := db.Exec(`INSERT OR IGNORE INTO meta (key, value) VALUES (?, ?)`, marker, nowString())
		if err != nil {
			return fmt.Errorf("写入 targets 迁移标记失败: %w", err)
		}
		claimed, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("检查 targets 迁移标记失败: %w", err)
		}
		if claimed > 0 {
			if _, err := db.Exec(
				`UPDATE portal_apis SET targets = ? WHERE name = 'introspect' AND (targets = '' OR targets = '[]' OR targets IS NULL)`,
				encodeTargets(defaultIntrospectTargets),
			); err != nil {
				_, _ = db.Exec(`DELETE FROM meta WHERE key = ?`, marker)
				return fmt.Errorf("补齐起始接口 targets 失败: %w", err)
			}
		}
	}
	return nil
}

func hasColumn(db *sql.DB, table, column string) (bool, error) {
	var query string
	switch table {
	case "portals":
		query = `PRAGMA table_info(portals)`
	case "portal_apis":
		query = `PRAGMA table_info(portal_apis)`
	default:
		return false, fmt.Errorf("未知表名 %q", table)
	}
	rows, err := db.Query(query)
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

	rows, err := db.Query(`SELECT name, display_name, category, kind, base_url, introspect_path, token_sources, third_type, tenant_id, timeout_ms, enabled, tested, extra_json, account_mode, account_rule, account_mapping FROM portals`)
	if err != nil {
		return nil, fmt.Errorf("读取 SQLite 配置失败: %w", err)
	}
	defer rows.Close()

	var out []Portal
	for rows.Next() {
		var p Portal
		var enabled int
		var tested int
		var tokenSourcesJSON string
		if err := rows.Scan(
			&p.Name, &p.DisplayName, &p.Category, &p.Kind, &p.BaseURL, &p.IntrospectPath, &tokenSourcesJSON,
			&p.ThirdType, &p.TenantID, &p.TimeoutMS, &enabled, &tested, &p.ExtraJSON,
			&p.AccountMode, &p.AccountRule, &p.AccountMapping,
		); err != nil {
			return nil, fmt.Errorf("读取 SQLite 配置失败: %w", err)
		}
		sources, err := decodeTokenSources(tokenSourcesJSON)
		if err != nil {
			return nil, fmt.Errorf("读取令牌解析配置失败: %w", err)
		}
		p.TokenSources = sources
		p.Enabled = enabled != 0
		p.Tested = tested != 0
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
		if strings.TrimSpace(p.AccountMode) == "" {
			p.AccountMode = AccountModeNone
		}
		if strings.TrimSpace(p.AccountMapping) == "" {
			p.AccountMapping = "{}"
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
		(name, display_name, category, kind, base_url, introspect_path, token_sources, third_type, tenant_id, timeout_ms, enabled, tested, extra_json, account_mode, account_rule, account_mapping, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.DisplayName, p.Category, p.Kind, p.BaseURL, p.IntrospectPath, encodeTokenSources(p.TokenSources), p.ThirdType,
		p.TenantID, p.TimeoutMS, boolToInt(p.Enabled), boolToInt(p.Tested), p.ExtraJSON,
		p.AccountMode, p.AccountRule, p.AccountMapping, nowString())
	if err != nil {
		return Portal{}, fmt.Errorf("创建配置失败: %w", err)
	}
	return p, nil
}

// UpdatePortal 修改一条 SQLite 配置，允许通过请求体 name 改名。
// 改名在同一事务里迁移该实例下的接口登记与起始接口标记，避免接口丢失或被重复初始化。
func UpdatePortal(name string, input PortalInput) (Portal, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Portal{}, fmt.Errorf("name 不能为空")
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = name // 兼容不提交 name 的旧客户端：保持原名
	}
	p, err := portalFromInput(input, "")
	if err != nil {
		return Portal{}, err
	}
	db, err := openDB()
	if err != nil {
		return Portal{}, err
	}
	defer db.Close()

	if p.Name != name {
		if err := checkPortalNameAvailable(db, p.Name); err != nil {
			return Portal{}, err
		}
	}

	tx, err := db.Begin()
	if err != nil {
		return Portal{}, fmt.Errorf("开启更新事务失败: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.Exec(`UPDATE portals SET
		name = ?, display_name = ?, category = ?, kind = ?, base_url = ?, introspect_path = ?, token_sources = ?,
		third_type = ?, tenant_id = ?, timeout_ms = ?, enabled = ?, tested = ?, extra_json = ?,
		account_mode = ?, account_rule = ?, account_mapping = ?, updated_at = ?
		WHERE name = ?`,
		p.Name, p.DisplayName, p.Category, p.Kind, p.BaseURL, p.IntrospectPath, encodeTokenSources(p.TokenSources), p.ThirdType, p.TenantID,
		p.TimeoutMS, boolToInt(p.Enabled), boolToInt(p.Tested), p.ExtraJSON,
		p.AccountMode, p.AccountRule, p.AccountMapping, nowString(), name)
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

	if p.Name != name {
		// 接口按 portal_name 关联，改名后必须一起迁移；否则详情页会丢接口。
		if _, err := tx.Exec(`UPDATE portal_apis SET portal_name = ? WHERE portal_name = ?`, p.Name, name); err != nil {
			return Portal{}, fmt.Errorf("迁移实例接口失败: %w", err)
		}
		newKey := "starter_api:" + p.Name
		oldKey := "starter_api:" + name
		if _, err := tx.Exec(`DELETE FROM meta WHERE key = ?`, newKey); err != nil {
			return Portal{}, fmt.Errorf("清理起始接口标记失败: %w", err)
		}
		if _, err := tx.Exec(`UPDATE meta SET key = ? WHERE key = ?`, newKey, oldKey); err != nil {
			return Portal{}, fmt.Errorf("迁移起始接口标记失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Portal{}, fmt.Errorf("提交更新失败: %w", err)
	}
	return p, nil
}

// checkPortalNameAvailable 检查改名目标是否会与默认配置、已有 SQLite 配置或遗留接口撞名。
func checkPortalNameAvailable(db *sql.DB, candidate string) error {
	yamlPortals, err := loadYAML()
	if err != nil {
		return fmt.Errorf("读取默认配置失败: %w", err)
	}
	for _, p := range yamlPortals {
		if p.Name == candidate {
			return fmt.Errorf("实例名 %q 已被默认配置占用", candidate)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM portals WHERE name = ?`, candidate).Scan(&count); err != nil {
		return fmt.Errorf("检查实例名失败: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("实例名 %q 已存在", candidate)
	}
	var apiCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM portal_apis WHERE portal_name = ?`, candidate).Scan(&apiCount); err != nil {
		return fmt.Errorf("检查实例接口失败: %w", err)
	}
	if apiCount > 0 {
		return fmt.Errorf("实例名 %q 已有遗留接口登记，请先清理", candidate)
	}
	return nil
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
	tested := true
	if input.Tested != nil {
		tested = *input.Tested
	}
	p := Portal{
		Name:           name,
		DisplayName:    strings.TrimSpace(input.DisplayName),
		Category:       strings.TrimSpace(input.Category),
		Enabled:        input.Enabled,
		Tested:         tested,
		Kind:           strings.TrimSpace(input.Kind),
		BaseURL:        strings.TrimSpace(input.BaseURL),
		IntrospectPath: strings.TrimSpace(input.IntrospectPath),
		TokenSources:   input.TokenSources,
		ThirdType:      strings.TrimSpace(input.ThirdType),
		TenantID:       strings.TrimSpace(input.TenantID),
		TimeoutMS:      input.TimeoutMS,
		ExtraJSON:      extraJSON,
		AccountMode:    input.AccountMode,
		AccountRule:    input.AccountRule,
		AccountMapping: input.AccountMapping,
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

func encodeTokenSources(values []string) string {
	normalized, err := normalizeTokenSources(values)
	if err != nil {
		normalized = []string{"query:jeecgtoken"}
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return `["query:jeecgtoken"]`
	}
	return string(encoded)
}

func decodeTokenSources(value string) ([]string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return normalizeTokenSources(nil)
	}
	var values []string
	if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
		return nil, fmt.Errorf("token_sources 格式错误: %w", err)
	}
	return normalizeTokenSources(values)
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
