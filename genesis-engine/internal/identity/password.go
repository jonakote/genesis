package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var ErrInvalidCredentials = errors.New("invalid email or password")

const (
	passwordMemoryKiB = 19 * 1024
	passwordTime      = 2
	passwordThreads   = 1
	passwordSaltBytes = 16
	passwordKeyBytes  = 32
)

// SetPassword sets or replaces the password credential with a versioned PHC Argon2id hash.
func (s *Store) SetPassword(ctx context.Context, userID, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	phc, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin password update: %w", err)
	}
	var disabled sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT disabled_at FROM users WHERE id = ?`, userID).Scan(&disabled); errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return ErrNotFound
	} else if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("check password account: %w", err)
	}
	if disabled.Valid {
		_ = tx.Rollback()
		return errors.New("disabled account cannot change password")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO password_credentials(user_id, phc_hash, updated_at) VALUES (?, ?, ?) ON CONFLICT(user_id) DO UPDATE SET phc_hash = excluded.phc_hash, updated_at = excluded.updated_at`, userID, phc, timestamp()); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("save password credential: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit password update: %w", err)
	}
	return nil
}

// AuthenticatePassword returns an enabled account only after email verification.
func (s *Store) AuthenticatePassword(ctx context.Context, email, password string) (User, error) {
	key, err := emailKey(strings.TrimSpace(email))
	if err != nil {
		_ = verifyDummyPassword(password)
		return User{}, ErrInvalidCredentials
	}
	var user User
	var verified, disabled sql.NullString
	var phc string
	err = s.db.QueryRowContext(ctx, `SELECT u.id, u.email, u.email_verified_at, u.disabled_at, p.phc_hash FROM users u JOIN password_credentials p ON p.user_id = u.id WHERE u.email_key = ?`, key).Scan(&user.ID, &user.Email, &verified, &disabled, &phc)
	if errors.Is(err, sql.ErrNoRows) {
		_ = verifyDummyPassword(password)
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, fmt.Errorf("load password account: %w", err)
	}
	valid := verifyPHC(phc, password)
	if !valid || !verified.Valid || disabled.Valid {
		return User{}, ErrInvalidCredentials
	}
	return user, nil
}

func validatePassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 1024 {
		return errors.New("password must contain at least 12 Unicode characters and at most 1024 bytes")
	}
	return nil
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, passwordTime, passwordMemoryKiB, passwordThreads, passwordKeyBytes)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", passwordMemoryKiB, passwordTime, passwordThreads, enc.EncodeToString(salt), enc.EncodeToString(hash)), nil
}

func verifyPHC(phc, password string) bool {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	params := map[string]uint64{}
	for _, item := range strings.Split(parts[3], ",") {
		key, value, ok := strings.Cut(item, "=")
		if !ok || key == "" {
			return false
		}
		n, err := parseUint(value)
		if err != nil {
			return false
		}
		params[key] = n
	}
	memory, okM := params["m"]
	iterations, okT := params["t"]
	threads, okP := params["p"]
	if !okM || !okT || !okP || memory < 8 || memory > 256*1024 || iterations < 1 || iterations > 10 || threads < 1 || threads > 8 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return false
	}
	expected, err := enc.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, uint32(iterations), uint32(memory), uint8(threads), uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func verifyDummyPassword(password string) bool {
	var salt [passwordSaltBytes]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt[:], passwordTime, passwordMemoryKiB, passwordThreads, passwordKeyBytes)
	var zero [passwordKeyBytes]byte
	return subtle.ConstantTimeCompare(actual, zero[:]) == 1
}

func parseUint(value string) (uint64, error) {
	var result uint64
	if value == "" {
		return 0, errors.New("empty number")
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, errors.New("invalid number")
		}
		digit := uint64(r - '0')
		if result > (^uint64(0)-digit)/10 {
			return 0, errors.New("number overflow")
		}
		result = result*10 + digit
	}
	return result, nil
}
