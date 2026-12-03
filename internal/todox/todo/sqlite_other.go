//go:build !darwin

package todo

import (
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const sqliteDriver = "sqlite"
const sqliteOptions = "&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"

func sqliteUniqueConstraint(err error) bool {
	var constraint *sqlite.Error
	return errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
