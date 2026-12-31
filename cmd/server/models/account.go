package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
)

var ErrUsernameTaken = errors.New("username already exists")

// Account contains the public profile and authorization role for a user.
type Account struct {
	ID        int64
	Username  string
	FirstName string
	LastName  string
	Role      string
}

// StoredAccount contains an account together with its authentication fields.
type StoredAccount struct {
	Account      Account
	PasswordHash string
	IsActive     bool
}

// AccountStore provides persistence for user accounts.
type AccountStore interface {
	CreateAccount(context.Context, string, string, string, string) (Account, error)
	AccountByUsername(context.Context, string) (StoredAccount, error)
}

// MySQLAccountStore stores accounts in MySQL.
type MySQLAccountStore struct {
	db *sql.DB
}

// NewMySQLAccountStore creates an account store backed by db.
func NewMySQLAccountStore(db *sql.DB) *MySQLAccountStore {
	return &MySQLAccountStore{db: db}
}

// CreateAccount inserts an account with the schema's default user role.
func (s *MySQLAccountStore) CreateAccount(ctx context.Context, username, firstName, lastName, passwordHash string) (Account, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, first_name, last_name)
		 VALUES (?, ?, ?, ?)`,
		username, passwordHash, firstName, lastName,
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return Account{}, ErrUsernameTaken
		}
		return Account{}, fmt.Errorf("insert account: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return Account{}, fmt.Errorf("get created account ID: %w", err)
	}
	return Account{
		ID:        id,
		Username:  username,
		FirstName: firstName,
		LastName:  lastName,
		Role:      "user",
	}, nil
}

// AccountByUsername finds an account and its credential fields by username.
func (s *MySQLAccountStore) AccountByUsername(ctx context.Context, username string) (StoredAccount, error) {
	var stored StoredAccount
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, first_name, last_name, role, password_hash, is_active
		 FROM users WHERE username = ? LIMIT 1`,
		username,
	).Scan(
		&stored.Account.ID,
		&stored.Account.Username,
		&stored.Account.FirstName,
		&stored.Account.LastName,
		&stored.Account.Role,
		&stored.PasswordHash,
		&stored.IsActive,
	)
	if err != nil {
		return StoredAccount{}, fmt.Errorf("find account by username: %w", err)
	}
	return stored, nil
}
