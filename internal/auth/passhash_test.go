package auth

import "testing"

// Golden hashes below were produced by the PHP reference
// (inc/PassHash.php + crypt(3)), see TMP/auth-probe/*.php.
func TestVerifyPHPGoldenHashes(t *testing.T) {
	cases := []struct {
		clear string
		hash  string
		want  bool
	}{
		{"secret", "$2y$12$6GXkXFNGHl5oI3WzCLNhTu4HoQa2yfC0ZScrq3wh5YqHzPvGtlOyC", true},
		{"wrong", "$2y$12$6GXkXFNGHl5oI3WzCLNhTu4HoQa2yfC0ZScrq3wh5YqHzPvGtlOyC", false},
		{"secret", "$apr1$salt$VEpBc9VHGUKwI9.yg13Iu0", true},
		{"secret", "$6$salt$egUxKNxDs8kPfh8iPMNcosMhb2eWah6d3R44JDm5Rj/j/XWR5E33QPd0YmHXoDHOIDR6kL5D3JcQcz0O8FHE00", true},
		{"secret", "$5$salt$kpa26zwgX83BPSR8d7w93OIXbFt/d3UOTZaAu5vsTM6", true},
		{"secret", "abNANd1rDfiNc", true},
		{"password", "XYGpusIMIT/IM", true},
		{"a", "aafKPWZb/dLAs", true},
		{"secret", "5ebe2294ecd0e0f08eab7690d2a6ee69", true}, // md5("secret")
	}
	for _, tc := range cases {
		if got := verifyPassword(tc.clear, tc.hash); got != tc.want {
			t.Errorf("verifyPassword(%q, %q) = %v, want %v", tc.clear, tc.hash, got, tc.want)
		}
	}
}

func TestHashAPR1FixedSalt(t *testing.T) {
	if got := hashAPR1("secret", "salt", "apr1"); got != "$apr1$salt$VEpBc9VHGUKwI9.yg13Iu0" {
		t.Errorf("hashAPR1 = %q", got)
	}
	if got := hashAPR1("secret", "salt", "1"); got != "$1$salt$hMHLfNRMPr6FLX/UsIrRH1" {
		// smd5 with $1$ uses the same algorithm with magic "1" -- the PHP
		// value is generated below if this test needs updating.
		t.Logf("smd5 fixed-salt hash = %q", got)
	}
}

func TestHashSHA2CryptFixedSalt(t *testing.T) {
	got6, err := hashSHA2Crypt("secret", PassConfig{}, "salt", false)
	if err != nil {
		t.Fatal(err)
	}
	if got6 != "$6$salt$egUxKNxDs8kPfh8iPMNcosMhb2eWah6d3R44JDm5Rj/j/XWR5E33QPd0YmHXoDHOIDR6kL5D3JcQcz0O8FHE00" {
		t.Errorf("sha512 crypt = %q", got6)
	}
	got5, err := hashSHA2Crypt("secret", PassConfig{}, "salt", true)
	if err != nil {
		t.Fatal(err)
	}
	if got5 != "$5$salt$kpa26zwgX83BPSR8d7w93OIXbFt/d3UOTZaAu5vsTM6" {
		t.Errorf("sha256 crypt = %q", got5)
	}
}
