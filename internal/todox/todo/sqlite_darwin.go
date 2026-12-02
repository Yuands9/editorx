package todo

import _ "github.com/mattn/go-sqlite3"

const sqliteDriver = "sqlite3"
const sqliteOptions = "&_foreign_keys=on&_busy_timeout=5000"
