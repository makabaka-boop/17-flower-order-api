// Package migrations embeds the database schema so the server can apply it
// on startup and the schema file ships with the binary.
package migrations

import _ "embed"

//go:embed 001_init.sql
var Schema string
