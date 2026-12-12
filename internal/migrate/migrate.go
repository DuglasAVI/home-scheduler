package migrate

import (
	"errors"
	"fmt"
	"io/fs"

	gomigrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

func Up(databaseURL string, fsys fs.FS) (uint, error) {
	source, err := iofs.New(fsys, "migrations")
	if err != nil {
		return 0, fmt.Errorf("migration source: %w", err)
	}
	m, err := gomigrate.NewWithSourceInstance("iofs", source, databaseURL)
	if err != nil {
		// Driver errors can contain the connection URL, including its password.
		return 0, errors.New("cannot initialize migrations: check database connection and migration source")
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Up(); err != nil && !errors.Is(err, gomigrate.ErrNoChange) {
		return 0, fmt.Errorf("apply migrations: %w", err)
	}
	version, dirty, err := m.Version()
	if err != nil && !errors.Is(err, gomigrate.ErrNilVersion) {
		return 0, fmt.Errorf("schema version: %w", err)
	}
	if dirty {
		return version, errors.New("schema is dirty: manual recovery required")
	}
	return version, nil
}
