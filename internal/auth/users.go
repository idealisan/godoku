package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/idealisan/godoku/internal/wiki"
)

// userRecord extends UserInfo with the fields needed by the auth backend.
type userRecord struct {
	UserInfo
	PasswordHash string
}

var _ = wiki.Principal{}

// userStore is a small thread-safe user database. Login names are compared
// case-sensitively by default, matching authplain.
type userStore struct {
	mu        sync.RWMutex
	users     map[string]userRecord
	usersFile string
}

func newUserStore(cfg Config, users map[string]UserInfo) *userStore {
	s := &userStore{users: make(map[string]userRecord, len(users)), usersFile: cfg.UsersFile}
	for k, v := range users {
		s.users[k] = userRecord{UserInfo: v}
	}
	if cfg.UsersFile != "" {
		if data, err := os.ReadFile(cfg.UsersFile); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				fields := strings.SplitN(strings.TrimSpace(line), ":", 5)
				if len(fields) != 5 || fields[0] == "" || strings.HasPrefix(fields[0], "#") {
					continue
				}
				var groups []string
				for _, g := range strings.Split(fields[4], ",") {
					if g = strings.TrimSpace(g); g != "" {
						groups = append(groups, g)
					}
				}
				s.users[fields[0]] = userRecord{
					UserInfo:     UserInfo{Name: fields[2], Mail: fields[3], Groups: groups},
					PasswordHash: fields[1],
				}
			}
		}
	}
	return s
}

func hashPassword(password, salt string) string {
	sum := sha256.Sum256([]byte(salt + "\x00" + password))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// CreateUser adds a new user to the backend and persists it to the users
// file (conf/users.auth.php compatible: login:hash:name:mail:groups).
func (a *Auth) CreateUser(ctx context.Context, user, password, name, email, group string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	user = strings.TrimSpace(user)
	if user == "" {
		return fmt.Errorf("auth: empty user name")
	}
	salt := randomHex(16)
	var groups []string
	for _, g := range strings.Split(group, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, g)
		}
	}
	rec := userRecord{
		UserInfo:     UserInfo{Name: name, Mail: email, Groups: groups},
		PasswordHash: salt + ":" + hashPassword(password, salt),
	}
	a.st.mu.Lock()
	if _, exists := a.st.users[user]; exists {
		a.st.mu.Unlock()
		return fmt.Errorf("auth: user %q already exists", user)
	}
	a.st.users[user] = rec
	a.st.mu.Unlock()
	a.mu.Lock()
	a.users[user] = rec.UserInfo
	a.mu.Unlock()
	return a.st.save()
}

// DeleteUsers removes users and returns the names that were actually deleted.
func (a *Auth) DeleteUsers(ctx context.Context, users []string) ([]string, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	a.st.mu.Lock()
	var deleted []string
	for _, u := range users {
		if _, ok := a.st.users[u]; ok {
			delete(a.st.users, u)
			deleted = append(deleted, u)
		}
	}
	a.st.mu.Unlock()
	a.mu.Lock()
	for _, u := range deleted {
		delete(a.users, u)
	}
	a.mu.Unlock()
	if err := a.st.save(); err != nil {
		return deleted, err
	}
	return deleted, nil
}

// Login verifies a password against the stored hash. It mirrors
// authLogin(): false with no error for bad credentials.
func (a *Auth) Login(ctx context.Context, user, password string) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	default:
	}
	a.st.mu.RLock()
	rec, ok := a.st.users[user]
	a.st.mu.RUnlock()
	if !ok || rec.PasswordHash == "" {
		return false, nil
	}
	// DokuWiki's authplain stores bcrypt ($2y$...) or sha256/crypt hashes.
	if strings.HasPrefix(rec.PasswordHash, "$2") {
		hash := rec.PasswordHash
		// Go's bcrypt accepts $2a$/$2b$; DokuWiki emits $2y$.
		hash = "$2a$" + hash[4:]
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil, nil
	}
	parts := strings.SplitN(rec.PasswordHash, ":", 2)
	if len(parts) != 2 {
		return false, nil
	}
	return hashPassword(password, parts[0]) == parts[1], nil
}

// Logoff clears the in-memory session marker; the HTTP layer removes the
// cookie. PHP's auth_logoff() is process-stateless, so this is a no-op for
// credentials stored outside the process.
func (a *Auth) Logoff(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	return nil
}

// UserInfo returns the profile of a user as plain strings, allowing other
// packages to query it without depending on auth.UserInfo.
func (a *Auth) UserInfo(user string) (name, email string, groups []string, ok bool) {
	a.st.mu.RLock()
	rec, ok := a.st.users[user]
	a.st.mu.RUnlock()
	return rec.Name, rec.Mail, append([]string{}, rec.Groups...), ok
}

// UserNames returns all login names known to the backend.
func (a *Auth) UserNames() []string {
	a.st.mu.RLock()
	defer a.st.mu.RUnlock()
	out := make([]string, 0, len(a.st.users))
	for u := range a.st.users {
		out = append(out, u)
	}
	return out
}

func (s *userStore) save() error {
	if s.usersFile == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.usersFile), 0o755); err != nil {
		return err
	}
	s.mu.RLock()
	lines := make([]string, 0, len(s.users))
	for user, rec := range s.users {
		lines = append(lines, fmt.Sprintf("%s:%s:%s:%s:%s", user, rec.PasswordHash,
			rec.Name, rec.Mail, strings.Join(rec.Groups, ",")))
	}
	s.mu.RUnlock()
	// Sort for deterministic output, like conf/users.auth.php.
	sortStrings(lines)
	return os.WriteFile(s.usersFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
