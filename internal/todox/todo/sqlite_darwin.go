package todo

import (
	"errors"

	"github.com/mattn/go-sqlite3"
)

const sqliteDriver = "sqlite3"
const sqliteOptions = "&_foreign_keys=on&_busy_timeout=5000"

func sqliteUniqueConstraint(err error) bool {
	var constraint sqlite3.Error
	return errors.As(err, &constraint) && constraint.ExtendedCode == sqlite3.ErrConstraintUnique
}
