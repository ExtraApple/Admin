package database_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"admin/internal/platform/database"

	"github.com/glebarez/sqlite"
	mysqldriver "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type loggerTestRow struct {
	ID        uint `gorm:"primaryKey"`
	Email     string
	TokenHash string
}

func openObservedSQLite(t *testing.T, level zapcore.Level) (*gorm.DB, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(level)
	dbPath := filepath.Join(t.TempDir(), "logger.sqlite")
	db, err := gorm.Open(sqlite.Open(dbPath), database.NewGORMConfig(zap.New(core)))
	if err != nil {
		t.Fatalf("open sqlite with platform GORM config: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("access sqlite connection: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db, logs
}

func TestGORMLoggerIgnoresRecordNotFoundAndPreservesError(t *testing.T) {
	db, logs := openObservedSQLite(t, zapcore.DebugLevel)
	if err := db.AutoMigrate(&loggerTestRow{}); err != nil {
		t.Fatalf("migrate test row: %v", err)
	}

	var row loggerTestRow
	err := db.Where("email = ? AND token_hash = ?", "alice@example.test", "secret-token-digest").First(&row).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("First error = %v, want gorm.ErrRecordNotFound", err)
	}
	if logs.Len() != 0 {
		t.Fatalf("expected 0 log entries for ErrRecordNotFound, got %d: %#v", logs.Len(), logs.All())
	}
}

func TestGORMLoggerRedactsParametersAndRawDriverErrorOnQueryFailure(t *testing.T) {
	db, logs := openObservedSQLite(t, zapcore.DebugLevel)

	var row loggerTestRow
	err := db.Where("email = ? AND token_hash = ?", "secret-user@example.test", "secret-token-digest").First(&row).Error
	if err == nil {
		t.Fatal("expected query against unmigrated table to fail")
	}

	entries := logs.FilterMessage("database query failed").All()
	if len(entries) != 1 {
		t.Fatalf("database query failed log count = %d, want 1 (all=%#v)", len(entries), logs.All())
	}
	entry := entries[0]
	if entry.Level != zapcore.ErrorLevel {
		t.Fatalf("log level = %v, want error", entry.Level)
	}
	fields := entry.ContextMap()
	sqlText, _ := fields["sql"].(string)
	if !strings.Contains(sqlText, "?") {
		t.Fatalf("logged sql = %q, want parameterized placeholders", sqlText)
	}
	if strings.Contains(sqlText, "secret-user@example.test") || strings.Contains(sqlText, "secret-token-digest") {
		t.Fatalf("logged sql leaked literal parameters: %q", sqlText)
	}
	if fields["error_class"] != "database_error" {
		t.Fatalf("error_class = %v, want database_error", fields["error_class"])
	}
	caller, _ := fields["query_caller"].(string)
	if !strings.Contains(caller, "logger_test.go:") || strings.Contains(caller, "logger.go:") {
		t.Fatalf("query_caller = %q, want caller test file rather than logger implementation", caller)
	}
	for key, value := range fields {
		rendered, ok := value.(string)
		if ok && strings.Contains(rendered, "no such table") {
			t.Fatalf("field %q leaked raw driver error: %q", key, rendered)
		}
	}
}

func TestGORMLoggerClassifiesMySQLErrorsAndSkipsExpectedConflicts(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	gl := database.NewGORMLogger(zap.New(core))
	fc := func() (string, int64) {
		return "INSERT INTO `users` (`email`) VALUES (?)", 0
	}

	// Expected duplicate entry and cancellation must not produce error-level logs or leak values.
	gl.Trace(context.Background(), time.Now(), fc, &mysqldriver.MySQLError{
		Number:  1062,
		Message: "Duplicate entry 'alice@example.test' for key 'users.idx_users_email'",
	})
	gl.Trace(context.Background(), time.Now(), fc, context.Canceled)
	if logs.Len() != 0 {
		t.Fatalf("expected 0 logs for duplicate entry and context.Canceled, got %d: %#v", logs.Len(), logs.All())
	}

	// Genuine missing-table MySQL error logs classified metadata without raw driver message.
	gl.Trace(context.Background(), time.Now(), fc, &mysqldriver.MySQLError{
		Number:  1146,
		Message: "Table 'admin.apis' doesn't exist",
	})
	gl.Trace(context.Background(), time.Now(), fc, context.DeadlineExceeded)

	entries := logs.FilterMessage("database query failed").All()
	if len(entries) != 2 {
		t.Fatalf("database query failed count = %d, want 2", len(entries))
	}
	mysqlFields := entries[0].ContextMap()
	if mysqlFields["error_class"] != "mysql_table_not_found" {
		t.Fatalf("mysql error_class = %v, want mysql_table_not_found", mysqlFields["error_class"])
	}
	if mysqlFields["mysql_error_number"] != uint16(1146) {
		t.Fatalf("mysql_error_number = %v (%T), want 1146", mysqlFields["mysql_error_number"], mysqlFields["mysql_error_number"])
	}
	for key, value := range mysqlFields {
		if text, ok := value.(string); ok && strings.Contains(text, "doesn't exist") {
			t.Fatalf("field %q leaked raw MySQL error text: %q", key, text)
		}
	}
	if entries[1].ContextMap()["error_class"] != "context_deadline_exceeded" {
		t.Fatalf("timeout error_class = %v, want context_deadline_exceeded", entries[1].ContextMap()["error_class"])
	}
}

func TestGORMLoggerSlowQueryLogModeAndSafeMessageMethods(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	gl := database.NewGORMLogger(zap.New(core))
	fc := func() (string, int64) {
		return "SELECT * FROM `users` WHERE email = ?", 1
	}

	gl.Trace(context.Background(), time.Now().Add(-300*time.Millisecond), fc, nil)
	slowEntries := logs.FilterMessage("database slow query").All()
	if len(slowEntries) != 1 || slowEntries[0].Level != zapcore.WarnLevel {
		t.Fatalf("slow query entries = %#v, want 1 warn entry", slowEntries)
	}

	silent := gl.LogMode(gormlogger.Silent)
	silent.Trace(context.Background(), time.Now().Add(-300*time.Millisecond), fc, errors.New("boom"))
	if logs.Len() != 1 {
		t.Fatalf("Silent mode emitted logs: total=%d", logs.Len())
	}

	infoMode := gl.LogMode(gormlogger.Info)
	infoMode.Trace(context.Background(), time.Now(), fc, nil)
	if logs.FilterMessage("database query").Len() != 1 {
		t.Fatalf("Info mode should emit debug query entry, got %#v", logs.All())
	}

	// Internal message methods must never interpolate sensitive arguments.
	infoMode.Warn(context.Background(), "failed with secret %v", "super-secret-value")
	warnEntries := logs.FilterMessage("database warning").All()
	if len(warnEntries) != 1 {
		t.Fatalf("warning entries = %d, want 1", len(warnEntries))
	}
	if tpl, _ := warnEntries[0].ContextMap()["template"].(string); strings.Contains(tpl, "super-secret-value") {
		t.Fatalf("warning template leaked argument: %q", tpl)
	}

	// Nil zap logger falls back to nop without panicking.
	database.NewGORMLogger(nil).Trace(context.Background(), time.Now().Add(-300*time.Millisecond), fc, errors.New("ignored"))
}
