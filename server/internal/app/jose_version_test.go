package app

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// go-jose/v4 before 4.1.6 is affected by GHSA-mgcc-cww5-fp2q (DoS parsing RSA JWKs),
// GHSA-4w3g-jfj2-cw2q (CBC-HMAC panic) and GHSA-vvm8-gf78-28g4 (JSON parsing panics).
func TestGoJoseVersionHasSecurityFixes(t *testing.T) {
	b, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`github\.com/go-jose/go-jose/v4 v(\d+)\.(\d+)\.(\d+)`).FindSubmatch(b)
	if m == nil {
		t.Fatal("go-jose/v4 not found in go.mod")
	}
	maj, _ := strconv.Atoi(string(m[1]))
	min, _ := strconv.Atoi(string(m[2]))
	pat, _ := strconv.Atoi(string(m[3]))
	if maj < 4 || (maj == 4 && (min < 1 || (min == 1 && pat < 6))) {
		t.Fatalf("go-jose/v4 is v%d.%d.%d; need >= v4.1.6 to fix known advisories", maj, min, pat)
	}
}
