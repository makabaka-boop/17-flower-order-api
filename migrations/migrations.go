// Package migrations embeds the database schema so the server can apply it
// on startup and the schema file ships with the binary.
package migrations

import _ "embed"

//go:embed 001_init.sql
var schemaV1 string

//go:embed 002_promotions.sql
var schemaV2 string

var Schema = schemaV1 + "\n" + schemaV2
