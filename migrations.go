package scheduler

import "embed"

// Migrations contains the versioned PostgreSQL schema.
//
//go:embed migrations
var Migrations embed.FS
