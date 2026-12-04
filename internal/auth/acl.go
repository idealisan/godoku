package auth

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// readACLFile reads conf/acl.auth.php the way PHP's file() + trim() does.
// A missing file is treated as an empty ACL (auth_loadACL returns []).
func readACLFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("auth: read ACL file %s: %w", path, err)
	}
	defer f.Close()
	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}

// parseACL parses one ACL line. PHP's auth_loadACL() expands %USER% and
// %GROUP% wildcards at load time using the current user's groups; because our
// Auth instance is shared across requests, we keep them symbolic and expand
// them per principal in CheckAccess.
func parseACL(line string) []aclRule {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return nil
	}
	level, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil
	}
	return []aclRule{{id: fields[0], member: fields[1], perm: level}}
}

// LoadUsers parses a conf/users.auth.php file. Lines starting with '#' are
// comments; each record is "login:hash:real name:email:groups,comma,separated".
// Password hashes are not used by godoku (authentication is delegated to the
// REMOTE_USER header / SSO), but the groups and profile data are needed by
// WhoAmI() and the remote API's whoAmI call.
func LoadUsers(path string) (map[string]UserInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]UserInfo{}, nil
		}
		return nil, fmt.Errorf("auth: read user file %s: %w", path, err)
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
		users[fields[0]] = UserInfo{
			Name:   fields[2],
			Mail:   fields[3],
			Groups: groups,
		}
	}
	return users, scanner.Err()
}
