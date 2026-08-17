// Package migrations embeds the database schema so the server can apply it
// on startup and the schema file ships with the binary.
package migrations

import _ "embed"

//go:embed 001_init.sql
var schema001 string

//go:embed 002_delivery.sql
var schema002 string

// Schema is the concatenated DDL applied on startup when AUTO_MIGRATE=true.
// Every statement uses CREATE ... IF NOT EXISTS so re-applying is idempotent.
var Schema = schema001 + "\n" + schema002
