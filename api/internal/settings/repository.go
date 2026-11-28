package settings

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	db *pgxpool.Pool
}

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type ValidationError struct {
	Details map[string]string
}

func (e *ValidationError) Error() string {
	return "invalid settings combination"
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Effective(ctx context.Context) (Values, error) {
	overrides, err := readOverrides(ctx, r.db)
	if err != nil {
		return nil, err
	}
	return effective(overrides), nil
}

func (r *Repository) Update(ctx context.Context, actorID int64, changes Values) (Values, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('settings'))`); err != nil {
		return nil, err
	}
	overrides, err := readOverrides(ctx, tx)
	if err != nil {
		return nil, err
	}
	current := effective(overrides)
	next := merged(current, changes)
	if problems := checkCombination(next); len(problems) > 0 {
		return nil, &ValidationError{Details: problems}
	}

	keys := make([]string, 0, len(changes))
	for key := range changes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if current[key] == changes[key] {
			continue
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO settings (key, value, updated_by) VALUES ($1, $2, $3)
			 ON CONFLICT (key) DO UPDATE SET value = $2, updated_by = $3, updated_at = now()`,
			key, encode(changes[key]), actorID)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO settings_audit (key, old_value, new_value, changed_by) VALUES ($1, $2, $3, $4)`,
			key, encode(current[key]), encode(changes[key]), actorID)
		if err != nil {
			return nil, err
		}
	}
	return next, tx.Commit(ctx)
}

func readOverrides(ctx context.Context, db queryer) (Values, error) {
	rows, err := db.Query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	overrides := Values{}
	for rows.Next() {
		var key, stored string
		if err := rows.Scan(&key, &stored); err != nil {
			return nil, err
		}
		if definition, known := definitionOf(key); known {
			if value, ok := decode(definition, stored); ok {
				overrides[key] = value
			}
		}
	}
	return overrides, rows.Err()
}
