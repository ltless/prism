package db

import (
	"database/sql"
	"fmt"
	"log"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/ltless/prism/internal/db/migrations"
)

type GlobalDB struct {
	*sql.DB
}

func NewGlobalDB(databaseURL string) (*GlobalDB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}

	if err := runMigrations(db); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	log.Println("PostgreSQL connected and migrations applied")
	return &GlobalDB{db}, nil
}

func runMigrations(db *sql.DB) error {
	if err := migrations.Apply(db); err != nil {
		return err
	}
	log.Println("Database migrations applied")
	return nil
}
