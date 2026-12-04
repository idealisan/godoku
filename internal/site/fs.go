package site

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// LoadUsers parses a conf/users.auth.php file. Lines starting with '#' are
// comments; each record is "login:hash:real name:email:groups,comma,separated".
// Password hashes are not used by godoku (authentication is delegated to the
// REMOTE_USER header / SSO), but groups and profile data feed WhoAmI().
func (c *Config) LoadUsers() error {
	if c.UsersFile == "" {
		return nil
	}
	f, err := os.Open(c.UsersFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("site: read user file %s: %w", c.UsersFile, err)
	}
	defer f.Close()
	users := map[string]UserInfo{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, ":", 5)
		if len(fields) != 5 || fields[0] == "" {
			continue
		}
		var groups []string
		for _, g := range strings.Split(fields[4], ",") {
			if g = strings.TrimSpace(g); g != "" {
				groups = append(groups, g)
			}
		}
		users[fields[0]] = UserInfo{Name: fields[2], Mail: fields[3], Groups: groups}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	c.Users = users
	return nil
}
