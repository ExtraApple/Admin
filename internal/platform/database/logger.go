package database

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	defaultSlowQueryThreshold = 200 * time.Millisecond

	mysqlErrUnknownColumn  uint16 = 1054
	mysqlErrDuplicateEntry uint16 = 1062
	mysqlErrTableNotFound  uint16 = 1146
	mysqlErrLockWait       uint16 = 1205
	mysqlErrDeadlock       uint16 = 1213
)

var gormLoggerFile = func() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.ToSlash(file)
}()

// NewGORMConfig returns the platform GORM configuration backed by Zap with
// ErrRecordNotFound suppression and parameterized SQL logging.
func NewGORMConfig(log *zap.Logger) *gorm.Config {
	return &gorm.Config{
		Logger: NewGORMLogger(log),
	}
}

// NewGORMLogger creates a GORM logger routed through Zap. It suppresses
// expected not-found/cancellation/duplicate-entry outcomes, strips bound SQL
// parameters via gorm.ParamsFilter, and avoids logging raw driver error text.
func NewGORMLogger(log *zap.Logger) gormlogger.Interface {
	if log == nil {
		log = zap.NewNop()
	}
	return &zapGORMLogger{
		logger:        log,
		level:         gormlogger.Warn,
		slowThreshold: defaultSlowQueryThreshold,
	}
}

type zapGORMLogger struct {
	logger        *zap.Logger
	level         gormlogger.LogLevel
	slowThreshold time.Duration
}

var (
	_ gormlogger.Interface = (*zapGORMLogger)(nil)
	_ gorm.ParamsFilter    = (*zapGORMLogger)(nil)
)

func (l *zapGORMLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	next := *l
	next.level = level
	return &next
}

func (l *zapGORMLogger) Info(_ context.Context, msg string, _ ...any) {
	if l.level < gormlogger.Info {
		return
	}
	l.logger.Info("database info",
		zap.String("query_caller", databaseCaller()),
		zap.String("template", strings.TrimSpace(msg)),
	)
}

func (l *zapGORMLogger) Warn(_ context.Context, msg string, _ ...any) {
	if l.level < gormlogger.Warn {
		return
	}
	l.logger.Warn("database warning",
		zap.String("query_caller", databaseCaller()),
		zap.String("template", strings.TrimSpace(msg)),
	)
}

func (l *zapGORMLogger) Error(_ context.Context, msg string, _ ...any) {
	if l.level < gormlogger.Error {
		return
	}
	l.logger.Error("database internal error",
		zap.String("query_caller", databaseCaller()),
		zap.String("template", strings.TrimSpace(msg)),
	)
}

func (l *zapGORMLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.level <= gormlogger.Silent {
		return
	}
	elapsed := time.Since(begin)
	switch {
	case err != nil && l.level >= gormlogger.Error && shouldLogDatabaseError(err):
		sql, rows := fc()
		fields := []zap.Field{
			zap.String("query_caller", databaseCaller()),
			zap.Duration("elapsed", elapsed),
			zap.Int64("rows", rows),
			zap.String("sql", sql),
			zap.String("error_class", classifyDatabaseError(err)),
		}
		if code, ok := mysqlErrorNumber(err); ok {
			fields = append(fields, zap.Uint16("mysql_error_number", code))
		}
		l.logger.Error("database query failed", fields...)
	case l.slowThreshold > 0 && elapsed > l.slowThreshold && l.level >= gormlogger.Warn:
		sql, rows := fc()
		l.logger.Warn("database slow query",
			zap.String("query_caller", databaseCaller()),
			zap.Duration("elapsed", elapsed),
			zap.Duration("threshold", l.slowThreshold),
			zap.Int64("rows", rows),
			zap.String("sql", sql),
		)
	case l.level >= gormlogger.Info:
		sql, rows := fc()
		l.logger.Debug("database query",
			zap.String("query_caller", databaseCaller()),
			zap.Duration("elapsed", elapsed),
			zap.Int64("rows", rows),
			zap.String("sql", sql),
		)
	}
}

// ParamsFilter removes bound SQL parameters before GORM explains a query so
// emails, credentials, token digests, and message payloads never enter logs.
func (l *zapGORMLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}

func shouldLogDatabaseError(err error) bool {
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, context.Canceled) {
		return false
	}
	if code, ok := mysqlErrorNumber(err); ok && code == mysqlErrDuplicateEntry {
		return false
	}
	return true
}

func classifyDatabaseError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "context_deadline_exceeded"
	}
	if code, ok := mysqlErrorNumber(err); ok {
		switch code {
		case mysqlErrDeadlock:
			return "mysql_deadlock"
		case mysqlErrLockWait:
			return "mysql_lock_wait_timeout"
		case mysqlErrTableNotFound:
			return "mysql_table_not_found"
		case mysqlErrUnknownColumn:
			return "mysql_unknown_column"
		default:
			return "mysql_error"
		}
	}
	return "database_error"
}

func mysqlErrorNumber(err error) (uint16, bool) {
	var mysqlErr *mysqldriver.MySQLError
	if !errors.As(err, &mysqlErr) {
		return 0, false
	}
	return mysqlErr.Number, true
}

func databaseCaller() string {
	var pcs [16]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		file := filepath.ToSlash(frame.File)
		isOwnLogger := file == gormLoggerFile
		isGORMInternal := strings.Contains(file, "/gorm.io/") && !strings.HasSuffix(file, "_test.go")
		if !isOwnLogger && !isGORMInternal && !strings.HasSuffix(file, ".gen.go") {
			return shortCaller(file, frame.Line)
		}
		if !more {
			break
		}
	}
	return ""
}

func shortCaller(slashedPath string, line int) string {
	idx := strings.LastIndexByte(slashedPath, '/')
	if idx > 0 {
		if prev := strings.LastIndexByte(slashedPath[:idx], '/'); prev >= 0 {
			slashedPath = slashedPath[prev+1:]
		}
	}
	return slashedPath + ":" + strconv.Itoa(line)
}
