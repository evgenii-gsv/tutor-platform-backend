package main

import (
	"context"
	"fmt"

	"github.com/evgenii-gsv/tutor-platform-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	goauth "github.com/nazimdjebloun/go-auth"
)

func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	if err := goauth.VerifySchema(ctx, db, goauth.MigrationOptions{Driver: string(goauth.DriverPostgres)}); err != nil {
		return fmt.Errorf("verify go-auth migrations: %w", err)
	}
	return migrations.Apply(ctx, pool)
}
