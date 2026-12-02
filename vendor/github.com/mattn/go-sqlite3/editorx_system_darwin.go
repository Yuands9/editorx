package sqlite3

// EditorX links Apple's system SQLite and uses its SDK headers.

// #cgo CFLAGS: -DUSE_LIBSQLITE3
// #cgo LDFLAGS: -lsqlite3
import "C"
