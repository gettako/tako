// Package storetest prepares databases for tests, which spent most of their time on it. Importing
// it also makes password hashes cheap.
package storetest

import (
	"context"
	"database/sql"
	"errors"
	"sync"

	"golang.org/x/crypto/bcrypt"
	"modernc.org/sqlite"

	"gettako.dev/tako/internal/store"
)

func init() { store.PasswordCost = bcrypt.MinCost }

// template is a database in memory with all migrations, open as long as the tests run.
const template = "file:storetest?mode=memory&cache=shared"

var openTemplate = sync.OnceValue(func() error {
	db, err := sql.Open("sqlite", template)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(0)
	return store.Migrate(db)
})

// Migrate does the same as store.Migrate, but gives an empty database a copy of a migrated one.
func Migrate(db *sql.DB) error {
	var tables int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema`).Scan(&tables); err != nil {
		return err
	}
	if tables > 0 {
		return store.Migrate(db)
	}
	if err := openTemplate(); err != nil {
		return err
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(c any) error {
		copying, err := c.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		}).NewRestore(template)
		if err != nil {
			return err
		}
		_, err = copying.Step(-1)
		return errors.Join(err, copying.Finish())
	})
}
