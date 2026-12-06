package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

var ErrEmailTaken = errors.New("email already registered")
var ErrNotFound = errors.New("not found")

type User struct {
	ID            int64   `json:"-"`
	PublicID      string  `json:"id"`
	Email         string  `json:"email"`
	FullName      string  `json:"full_name"`
	Phone         *string `json:"phone"`
	Role          string  `json:"role"`
	EmailVerified bool    `json:"email_verified"`
	PasswordHash  string  `json:"-"`
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const userColumns = "id, public_id::text, email, full_name, phone, role, email_verified_at IS NOT NULL, password_hash"

func (r *Repository) CreateUser(ctx context.Context, email, passwordHash, fullName string, phone *string) (User, error) {
	row := r.db.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, full_name, phone)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+userColumns,
		email, passwordHash, fullName, phone)
	user, err := scanUser(row)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, ErrEmailTaken
	}
	return user, err
}

func (r *Repository) FindUserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(r.db.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE lower(email) = lower($1)`, email))
}

func (r *Repository) FindUserByID(ctx context.Context, id int64) (User, error) {
	return scanUser(r.db.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`, id))
}

func (r *Repository) SaveRefreshToken(ctx context.Context, userID int64, tokenHash string, expiresAt time.Time) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		userID, tokenHash, expiresAt)
	return err
}

func (r *Repository) ConsumeRefreshToken(ctx context.Context, tokenHash string) (int64, error) {
	var userID int64
	err := r.db.QueryRow(ctx,
		`UPDATE refresh_tokens SET revoked_at = now()
		 WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()
		 RETURNING user_id`, tokenHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return userID, err
}

func (r *Repository) RevokeRefreshToken(ctx context.Context, userID int64, tokenHash string) error {
	_, err := r.db.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now()
		 WHERE token_hash = $1 AND user_id = $2 AND revoked_at IS NULL`, tokenHash, userID)
	return err
}

func scanUser(row pgx.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.PublicID, &user.Email, &user.FullName, &user.Phone, &user.Role, &user.EmailVerified, &user.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return user, err
}

func (r *Repository) CreateStaff(ctx context.Context, email, passwordHash, fullName, role string) (User, error) {
	row := r.db.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, full_name, role, email_verified_at)
		 VALUES ($1, $2, $3, $4, now())
		 RETURNING `+userColumns,
		email, passwordHash, fullName, role)
	user, err := scanUser(row)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return User{}, ErrEmailTaken
	}
	return user, err
}

func (r *Repository) UpdateProfile(ctx context.Context, id int64, fullName *string, setPhone bool, phone *string) (User, error) {
	return scanUser(r.db.QueryRow(ctx,
		`UPDATE users SET full_name = COALESCE($2, full_name),
		        phone = CASE WHEN $3::boolean THEN $4 ELSE phone END
		 WHERE id = $1 RETURNING `+userColumns, id, fullName, setPhone, phone))
}

func (r *Repository) ChangePassword(ctx context.Context, id int64, passwordHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, passwordHash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) SaveEmailToken(ctx context.Context, userID int64, purpose, tokenHash string, expiresAt time.Time) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO email_tokens (user_id, purpose, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		userID, purpose, tokenHash, expiresAt)
	return err
}

func (r *Repository) HasRecentEmailToken(ctx context.Context, userID int64, purpose string, within time.Duration) (bool, error) {
	var recent bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM email_tokens
		 WHERE user_id = $1 AND purpose = $2 AND created_at > now() - make_interval(secs => $3))`,
		userID, purpose, within.Seconds()).Scan(&recent)
	return recent, err
}

func (r *Repository) VerifyEmail(ctx context.Context, tokenHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	userID, err := consumeEmailToken(ctx, tx, tokenHash, purposeVerifyEmail)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) ResetPassword(ctx context.Context, tokenHash, passwordHash string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	userID, err := consumeEmailToken(ctx, tx, tokenHash, purposeResetPassword)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET password_hash = $2, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1`,
		userID, passwordHash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE email_tokens SET used_at = now() WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL`,
		userID, purposeResetPassword); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func consumeEmailToken(ctx context.Context, tx pgx.Tx, tokenHash, purpose string) (int64, error) {
	var userID int64
	err := tx.QueryRow(ctx,
		`UPDATE email_tokens SET used_at = now()
		 WHERE token_hash = $1 AND purpose = $2 AND used_at IS NULL AND expires_at > now()
		 RETURNING user_id`, tokenHash, purpose).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return userID, err
}

func (r *Repository) ResolveUser(ctx context.Context, publicID string) (int64, string, error) {
	var id int64
	var role string
	err := r.db.QueryRow(ctx, `SELECT id, role FROM users WHERE public_id = $1`, publicID).Scan(&id, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", platform.ErrUserNotFound
	}
	return id, role, err
}

func (r *Repository) ListStaff(ctx context.Context) ([]User, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+userColumns+` FROM users WHERE role IN ('admin', 'management', 'superadmin') ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.PublicID, &user.Email, &user.FullName, &user.Phone, &user.Role, &user.EmailVerified, &user.PasswordHash); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}
