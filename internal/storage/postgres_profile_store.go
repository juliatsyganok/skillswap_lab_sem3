package storage

import (
	"database/sql"
	"encoding/json"

	"skillswap/domain"
)

type PostgresProfileStore struct {
	db *sql.DB
}

func NewPostgresProfileStore(db *sql.DB) *PostgresProfileStore {
	return &PostgresProfileStore{db: db}
}

func scanProfile(row scanner) (domain.User, error) {
	var user domain.User
	var offers, needs []byte

	err := row.Scan(
		&user.ID,
		&offers,
		&needs,
		&user.Format,
	)
	if err != nil {
		return domain.User{}, storageError(err)
	}

	if err := json.Unmarshal(offers, &user.Offers); err != nil {
		return domain.User{}, storageError(err)
	}

	if err := json.Unmarshal(needs, &user.Needs); err != nil {
		return domain.User{}, storageError(err)
	}

	return user, nil
}

func (s *PostgresProfileStore) Get(id string) (domain.User, error) {
	row := s.db.QueryRow(`
        SELECT id, offers, needs, format
        FROM profiles
        WHERE id = $1
    `, id)

	return scanProfile(row)
}

func (s *PostgresProfileStore) List() ([]domain.User, error) {
	rows, err := s.db.Query(`
        SELECT id, offers, needs, format
        FROM profiles
        ORDER BY id
    `)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()

	users := make([]domain.User, 0)

	for rows.Next() {
		user, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}

		users = append(users, user)
	}

	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}

	return users, nil
}
