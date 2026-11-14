// Package auth — хеши паролей и токены сессий.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// pbkdf2 из стандартной библиотеки: без зависимостей. 600 000 итераций — совет OWASP для SHA-256.
const (
	iterations = 600_000
	keyLen     = 32
	MinLength  = 8
)

var b64 = base64.RawURLEncoding

func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinLength {
		return fmt.Errorf("пароль короче %d символов", MinLength)
	}
	if len(password) > 200 {
		return errors.New("пароль слишком длинный")
	}
	return nil
}

// HashPassword возвращает строку вида pbkdf2-sha256$600000$соль$хеш.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("пустой пароль")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// CheckPassword сравнивает пароль с хешем. Пустой или битый хеш не подходит ни к чему.
func CheckPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n <= 0 {
		return false
	}
	salt, err1 := b64.DecodeString(parts[2])
	want, err2 := b64.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, n, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// NewToken — случайный токен сессии для cookie.
func NewToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return b64.EncodeToString(b)
}

// TokenHash — то, что хранится в базе вместо токена.
func TokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
