package model

import (
	"context"
	"database/sql"
	"os"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/clickhouse"
	"gorm.io/gorm"
)

// 数据库错误可能被格式化、写入任务或直接返回，保留错误链供内部判定。
type databaseError struct {
	cause error
}

func (e *databaseError) Error() string { return "Database error, please contact the administrator" }
func (e *databaseError) Unwrap() error { return e.cause }

func protectDatabaseError(err error) error {
	switch err {
	case nil, gorm.ErrRecordNotFound, gorm.ErrInvalidTransaction, sql.ErrNoRows, context.Canceled, context.DeadlineExceeded:
		// 查询、事务和取消分支依赖这些固定错误值。
		return err
	}
	if _, ok := err.(*databaseError); ok {
		return err
	}
	return &databaseError{cause: err}
}

// 嵌入具体方言，保留保存点、迁移器与连接初始化等可选接口。
type sqliteDialector struct{ sqlite.Dialector }
type clickHouseDialector struct{ *clickhouse.Dialector }

func (sqliteDialector) Translate(err error) error            { return protectDatabaseError(err) }
func (clickHouseDialector) Translate(err error) error        { return protectDatabaseError(err) }
func (mysqlMigrationDialector) Translate(err error) error    { return protectDatabaseError(err) }
func (postgresMigrationDialector) Translate(err error) error { return protectDatabaseError(err) }

func openDatabase(dialect gorm.Dialector, prepareStmt bool) (*gorm.DB, error) {
	db, err := gorm.Open(dialect, &gorm.Config{
		PrepareStmt:    prepareStmt,
		TranslateError: true,
		Logger:         newGormLogger(os.Stdout),
	})
	if err != nil {
		return db, err
	}
	// Rows 和 Scan 可能直接赋值查询错误，不经过方言翻译。
	err = db.Callback().Row().After("gorm:row").Register("nexustok:protect_row_error", func(tx *gorm.DB) {
		tx.Error = protectDatabaseError(tx.Error)
	})
	return db, err
}
