//go:build !darwin

package todo

import _ "modernc.org/sqlite"

const sqliteDriver = "sqlite"
const sqliteOptions = "&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
