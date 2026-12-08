// Package auth 提供 WhoToken 调试台的账户存储与会话。
// 账户与门户配置共用 WHOTOKEN_DB 指向的 SQLite 文件，首次启动自动写入默认管理员。
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	DefaultAdminUsername = "admin"
	DefaultAdminPassword = "admin9986"

	pbkdf2Iterations = 120000
	pbkdf2SaltSize   = 16
	pbkdf2KeySize    = 32
)

// ErrNotFound 表示账户不存在。
var ErrNotFound = errors.New("用户不存在")

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

// User 是对外可见的账户信息，不含密码哈希。
type User struct {
	Username  string `json:"username"`
	Role      string `json:"role"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// CreateInput 是新增账户请求体；enabled 缺省为 true。
type CreateInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Enabled  *bool  `json:"enabled"`
}

// UpdateInput 是修改账户请求体；password 或 role 留空表示保持原值，enabled 留空同理。
type UpdateInput struct {
	Password string `json:"password"`
	Role     string `json:"role"`
	Enabled  *bool  `json:"enabled"`
}

func dbPath() string {
	if value := strings.TrimSpace(os.Getenv("WHOTOKEN_DB")); value != "" {
		return value
	}
	return "data/whotoken.db"
}

func openDB() (*sql.DB, error) {
	path := dbPath()
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func initSchema(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS auth_users (
		username TEXT PRIMARY KEY,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		enabled INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM auth_users WHERE username = ?`, DefaultAdminUsername).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := hashPassword(DefaultAdminPassword)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = db.Exec(`INSERT OR IGNORE INTO auth_users (username, password_hash, role, enabled, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?)`, DefaultAdminUsername, hash, RoleAdmin, now, now)
	return err
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, pbkdf2SaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeySize)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iterations, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

func verifyPassword(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 || iterations > 1000000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (User, error) {
	var user User
	var enabled int
	if err := row.Scan(&user.Username, &user.Role, &enabled, &user.CreatedAt, &user.UpdatedAt); err != nil {
		return User{}, err
	}
	user.Enabled = enabled != 0
	return user, nil
}

func getUserWithHash(username string) (User, string, error) {
	db, err := openDB()
	if err != nil {
		return User{}, "", err
	}
	defer db.Close()
	user, err := scanUser(db.QueryRow(`SELECT username, role, enabled, created_at, updated_at FROM auth_users WHERE username = ?`, username))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, "", ErrNotFound
		}
		return User{}, "", err
	}
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM auth_users WHERE username = ?`, username).Scan(&hash); err != nil {
		return User{}, "", err
	}
	return user, hash, nil
}

// GetUser 按用户名查询账户。
func GetUser(username string) (User, error) {
	user, _, err := getUserWithHash(username)
	return user, err
}

// ListUsers 返回全部账户，按用户名排序。
func ListUsers() ([]User, error) {
	db, err := openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT username, role, enabled, created_at, updated_at FROM auth_users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

// Authenticate 校验用户名密码，停用账户与错误密码都返回 false。
func Authenticate(username, password string) (User, bool, error) {
	user, hash, err := getUserWithHash(username)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, false, nil
		}
		return User{}, false, err
	}
	if !user.Enabled || !verifyPassword(hash, password) {
		return User{}, false, nil
	}
	return user, true, nil
}

func normalizeRole(role string) (string, error) {
	switch role {
	case "":
		return RoleUser, nil
	case RoleAdmin, RoleUser:
		return role, nil
	default:
		return "", fmt.Errorf("角色只能是 admin 或 user")
	}
}

// CreateUser 新增账户。
func CreateUser(in CreateInput) (User, error) {
	username := strings.TrimSpace(in.Username)
	if !usernamePattern.MatchString(username) {
		return User{}, fmt.Errorf("用户名需 3-32 位字母、数字、下划线或连字符")
	}
	if len(in.Password) < 6 {
		return User{}, fmt.Errorf("密码至少 6 位")
	}
	role, err := normalizeRole(in.Role)
	if err != nil {
		return User{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if _, _, err := getUserWithHash(username); err == nil {
		return User{}, fmt.Errorf("用户名已存在")
	} else if !errors.Is(err, ErrNotFound) {
		return User{}, err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return User{}, err
	}
	flag := 0
	if enabled {
		flag = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	db, err := openDB()
	if err != nil {
		return User{}, err
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO auth_users (username, password_hash, role, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`, username, hash, role, flag, now, now); err != nil {
		return User{}, err
	}
	return GetUser(username)
}

// UpdateUser 修改账户；空字段保持原值。
func UpdateUser(username string, in UpdateInput) (User, error) {
	user, hash, err := getUserWithHash(username)
	if err != nil {
		return User{}, err
	}
	if in.Password != "" {
		if len(in.Password) < 6 {
			return User{}, fmt.Errorf("密码至少 6 位")
		}
		hash, err = hashPassword(in.Password)
		if err != nil {
			return User{}, err
		}
	}
	role := user.Role
	if in.Role != "" {
		role, err = normalizeRole(in.Role)
		if err != nil {
			return User{}, err
		}
	}
	enabled := user.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if user.Role == RoleAdmin && user.Enabled && (role != RoleAdmin || !enabled) {
		remaining, err := countEnabledAdmins(username)
		if err != nil {
			return User{}, err
		}
		if remaining == 0 {
			return User{}, fmt.Errorf("至少需要保留一个启用的管理员")
		}
	}
	flag := 0
	if enabled {
		flag = 1
	}
	db, err := openDB()
	if err != nil {
		return User{}, err
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE auth_users SET password_hash = ?, role = ?, enabled = ?, updated_at = ? WHERE username = ?`,
		hash, role, flag, time.Now().UTC().Format(time.RFC3339), username); err != nil {
		return User{}, err
	}
	return GetUser(username)
}

// DeleteUser 删除账户，禁止删除最后一个启用的管理员。
func DeleteUser(username string) error {
	user, _, err := getUserWithHash(username)
	if err != nil {
		return err
	}
	if user.Role == RoleAdmin && user.Enabled {
		remaining, err := countEnabledAdmins(username)
		if err != nil {
			return err
		}
		if remaining == 0 {
			return fmt.Errorf("至少需要保留一个启用的管理员")
		}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.Exec(`DELETE FROM auth_users WHERE username = ?`, username)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func countEnabledAdmins(exclude string) (int, error) {
	db, err := openDB()
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM auth_users WHERE role = ? AND enabled = 1 AND username <> ?`, RoleAdmin, exclude).Scan(&count)
	return count, err
}
