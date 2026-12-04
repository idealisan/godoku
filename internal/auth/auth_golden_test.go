package auth

import (
	"context"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// Golden values below were produced by running inc/auth.php from the PHP
// reference with the test fixture ACL (see TMP/auth_golden.php at development
// time). They encode auth_isMember() and auth_aclcheck_cb() behaviour.

func newGoldenAuth(t *testing.T, caseSensitive bool) *Auth {
	t.Helper()
	acl := []string{
		"*                     @ALL        4",
		"*                     bigboss    16",
		"start                 @ALL        1",
		"marketing:*           @marketing  8",
		"devel:*               @ALL        0",
		"devel:*               @devel      8",
		"devel:*               bigboss    16",
		"devel:funstuff        bigboss     0",
		"devel:*               @marketing  1",
		"devel:marketing       @marketing  2",
	}
	a, err := New(Config{
		UseACL:        true,
		Superuser:     "john,@admin,doe,@roots",
		Manager:       "john,@managers,doe",
		CaseSensitive: caseSensitive,
		ACL:           acl,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestIsMemberGolden(t *testing.T) {
	cases := []struct {
		rule   string
		user   string
		groups []string
		sens   bool
		want   bool
	}{
		{"@ALL", "jill", nil, true, true},
		{"jill", "jill", nil, true, true},
		{"Jill", "jill", nil, true, false},
		{" @admin , jill ", "jill", []string{"admin"}, true, true},
		{"@ALL", "", nil, true, true},
		{"@user", "jill", []string{"USER"}, true, false},
		{"  ", "jill", nil, true, false},
		{"@ALL, nobody", "jill", nil, true, true},
		{"Jill", "jill", nil, false, true},
		{"@user", "jill", []string{"USER"}, false, true},
	}
	for i, tc := range cases {
		a := newGoldenAuth(t, tc.sens)
		p := wiki.Principal{User: tc.user, Groups: tc.groups}
		if got := a.IsMember(tc.rule, p); got != tc.want {
			t.Errorf("case %d: IsMember(%q, %q, %v) = %v, want %v", i, tc.rule, tc.user, tc.groups, got, tc.want)
		}
	}
}

func TestCheckAccessGolden(t *testing.T) {
	cases := []struct {
		id     string
		user   string
		groups []string
		want   int
	}{
		{"page", "", nil, 4},
		{"page", "bigboss", []string{"foo"}, 16},
		{"page", "jill", []string{"marketing"}, 4},
		{"start", "bigboss", []string{"foo"}, 1},
		{"marketing:page", "jill", []string{"marketing"}, 8},
		{"devel:page", "", nil, 0},
		{"devel:page", "jill", []string{"marketing"}, 1},
		{"devel:funstuff", "bigboss", []string{"foo"}, 0},
		{"devel:marketing", "jill", []string{"marketing"}, 2},
		{"devel:marketing", "jane", []string{"devel"}, 8},
		{"page", "john", nil, 255}, // superuser
	}
	a := newGoldenAuth(t, true)
	ctx := context.Background()
	for _, tc := range cases {
		p := wiki.Principal{User: tc.user, Groups: tc.groups}
		if got := a.CheckAccess(ctx, wiki.PageID(tc.id), p); got != tc.want {
			t.Errorf("CheckAccess(%q, %q, %v) = %d, want %d", tc.id, tc.user, tc.groups, got, tc.want)
		}
	}
}

func TestCheckAccessWildcardGolden(t *testing.T) {
	// Emulates ACL lines after auth_loadACL() expands wildcards for
	// REMOTE_USER=jill with groups [admin] (golden from PHP auth_aclcheck).
	a, err := New(Config{
		UseACL:        true,
		Superuser:     "john",
		CaseSensitive: true,
		ACL: []string{
			"*               @ALL        1",
			"users:*         @ALL        1",
			"users:%USER%:*  %USER%      16",
			"groups:*        @ALL        1",
			"groups:%GROUP%:* %GROUP%     16",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id     string
		user   string
		groups []string
		want   int
	}{
		{"users:jill:doc", "jill", []string{"admin"}, 16},
		{"users:jill:doc", "jack", nil, 1},
		{"groups:admin:doc", "jill", []string{"admin"}, 16},
		{"groups:user:doc", "jill", []string{"admin"}, 1},
	}
	ctx := context.Background()
	for _, tc := range cases {
		p := wiki.Principal{User: tc.user, Groups: tc.groups}
		if got := a.CheckAccess(ctx, wiki.PageID(tc.id), p); got != tc.want {
			t.Errorf("CheckAccess(%q, %q, %v) = %d, want %d", tc.id, tc.user, tc.groups, got, tc.want)
		}
	}
}

func TestUseACLDisabledReturnsUpload(t *testing.T) {
	a, err := New(Config{UseACL: false})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.CheckAccess(context.Background(), "wiki:welcome", wiki.Principal{}); got != Upload {
		t.Fatalf("CheckAccess with useacl=0 = %d, want %d", got, Upload)
	}
}

func TestNameEncode(t *testing.T) {
	cases := map[string]string{
		"foo":     "foo",
		"a:b":     "a%3ab",
		"a b":     "a%20b",
		"@user":   "%40user",
		"%USER%":  "%USER%",
		"%GROUP%": "%GROUP%",
		"ä":       "ä",
	}
	for in, want := range cases {
		if got := nameEncode(in); got != want {
			t.Errorf("nameEncode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanIDAccents(t *testing.T) {
	cases := map[string]string{
		"A:B":   "a:b",
		":foo:": "foo",
		"a/b":   "a_b",
		"ÄÖÜ":   "aeoeue",
		"a  b":  "a_b",
		"A_b":   "a_b",
		"a.b":   "a.b",
	}
	for in, want := range cases {
		if got := cleanID(in, cleanIDConfig{}); got != want {
			t.Errorf("cleanID(%q) = %q, want %q", in, got, want)
		}
	}
}
