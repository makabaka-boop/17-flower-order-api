// Package migrations embeds the database schema so the server can apply it
// on startup and the schema file ships with the binary.
package migrations

import _ "embed"

//go:embed 001_init.sql
var schemaV1 string

//go:embed 002_aftersales.sql
var schemaV2 string

// Schema is the concatenation of every migration file, applied in order on
// startup when AutoMigrate is enabled.
var Schema = schemaV1 + "\n" + schemaV2
