package service

import (
	"strings"
	"testing"
	"time"
)

// TestALogKeepsItsFailure: an agent cannot repair what it cannot read. Each
// of these lines tells of a failure and holds no secret.
func TestALogKeepsItsFailure(t *testing.T) {
	for _, l := range []string{
		"internal/auth/token.go:12:5: undefined: ParseToken",
		"src/token.ts:14:7 - error TS2322: Type 'string' is not assignable to type 'number'.",
		"tests/test_token.py:12: AssertionError", "at Object.<anonymous> (src/token.test.ts:14:7)",
		"/work/App/PasswordView.swift:31:9: error: cannot find 'x' in scope", "tests/test_token.py::test_refresh FAILED",
		"Unexpected token: '}'", "assert token == 'abc'", "tokens: got 5, want 6", "missing secret: STRIPE_KEY is not set",
		"--token flag is required", "basic structure mismatch", "bearer authentication is required",
		"password: must be at least 8 characters", "primary_key: expected int", "cache-key: linux-go-1", "sort_key = \"created_at\"",
		"cookie: expected SameSite=Lax, got None", "docker run --user 1000:1000 app", "diff -u a/x.go:1 b/x.go:2",
		"npm ERR! wanted sha512-aB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5fG7hJ9 but got sha512-zB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5fG7hJ9",
		"verifying go.sum: h1:aB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5fG7hJ9aB3dE5f",
		"Undefined symbol: _$s12ExportKit9ShipMergeV5phaseAC5PhaseO12vg4567",
		"--- FAIL: TestAES256GCM_RoundTrip_WithLongKeyNames1234567890 (0.02s)",
		"password authentication failed for user \"postgres\"", "GET https://registry.npmjs.org/@acme/export - Not found",
		"/Users/runner/work/Export12345/Export12345/Sources/ExportKit/A.swift:1: error", "PASS: 12, FAIL: 3", "pass: 118",
	} {
		if got := cleanLog(l); got != l {
			t.Errorf("%q\n became %q", l, got)
		}
	}
	for log, want := range map[string]string{
		"Unexpected token:\n  boom: line 4":                                  "boom: line 4",
		"could not read credential:\nboom.go:12: x":                          "boom.go:12: x",
		"unknown flag --token\nboom.go:12: x":                                "boom.go:12: x",
		"a.go:1: bad\nb.go:2: bad\nparse: no -----END PRIVATE KEY----- line": "a.go:1: bad\nb.go:2: bad",
		"want -----BEGIN PRIVATE KEY----- first\na.go:1: bad\nFAIL":          "a.go:1: bad\nFAIL",
		"\x1b]0;a title with no end\nFAIL boom":                              "FAIL boom",
	} {
		if got := cleanLog(log); !strings.Contains(got, want) {
			t.Errorf("%q\n became %q, want %q in it", log, got, want)
		}
	}
}

// TestALogLosesItsSecrets, hostile: values with no look of their own, so
// that only the place they stand in tells them.
func TestALogLosesItsSecrets(t *testing.T) {
	for _, l := range []string{
		`{"pwd":"hunter2"}`, `{"pass":"hunter2"}`, "PASS=hunter2", "dbPass: 'hunter2'", "Server=db;Pwd=x;Password=hunter2;", `{"auths":{"ghcr.io":{"auth":"hunter2"}}}`,
		`~ password = "hunter2" -> "hunter2b"`, "map[Authorization:[Bearer hunter2]]", `{\"Authorization\":\"token hunter2\"}`,
		"password: |\n  hunter2\n  hunter2b\nnext: 1", "- name: DB_PASSWORD\n  value: hunter2", `{"name":"DB_PASSWORD","value":"hunter2"}`,
		"POST https://hooks.slack.com/services/T000/B000/hunter2 failed", "https://discord.com/api/webhooks/123/hunter2",
		"docker login -u bot -p hunter2 ghcr.io", "mysql -uroot -phunter2 app", "sshpass -p hunter2 ssh x", "redis-cli -h x -a hunter2 ping", "curl -s -ualice:hunter2 x",
		"keytool -storepass hunter2", "https://x.blob.example/a?sv=1&sig=hunter2", "AccountName=a;AccountKey=hunter2", "sa:hunter2@tcp(db:3306)/x", "app:hunter2@db.example:5432",
		"password: my hunter2", `{\"password\":\"a\\/hunter2\"}`, "password:=hunter2", "MY_KEY=hunter2",
		"db_pass: hunter2", "smtp_pwd: hunter2", "deploy --db-pass=hunter2", "encryption_key: hunter2", "my-key=hunter2", "app.secret.main=hunter2",
		`API_KEY="my hunter2"`, `my-key=\hunter2`, `my-key="a"hunter2`, "app.secret.main='my hunter2'", `my-key="my hunter2"`, "curl2 -u alice:hunter2:2024", "x --user alice:hunter2:1",
		`~ password = null -> "hunter2"`, `token = "" -> "hunter2"`, "http --user alice:hunter2 GET /", "wget -u alice:hunter2 x", `{\"password\":\"a\\\"hunter2\"}`,
	} {
		if got := cleanLog(l); strings.Contains(got, "hunter2") {
			t.Errorf("%q\n stays in %q", l, got)
		}
	}
}

// TestALogIsCleanedInTime: 2 MB of a hostile log hold nothing up.
func TestALogIsCleanedInTime(t *testing.T) {
	for _, l := range []string{"password: 48213", `"password": 48213,`, "db_pass: 48213", "x --user alice:48213", "x --user alice.b:48213", "dbPass: 48213"} {
		if got := cleanLog(l); strings.Contains(got, "48213") {
			t.Errorf("a password of digits stays: %q", got)
		}
	}
	if got := cleanLog("BUILD_ID=aB3dE5fG7hJ9kL2mN4pQ6rS8"); strings.Contains(got, "aB3d") {
		t.Errorf("a random value of 24 stays: %q", got)
	}
	noise := strings.Repeat("line of a cleanup\n", 20_000)
	if got := cleanLog(noise + "2026-12-29T10:00:01.1234567Z a.go:1: bad\n2026-12-29T10:00:01.1234567Z ##[error]exit 1\n" + noise); !strings.HasSuffix(got, "a.go:1: bad\n##[error]exit 1") {
		t.Errorf("a long cleanup hides the failure: %q", got[max(len(got)-60, 0):])
	}
	for _, part := range []string{"-----BEGIN ", "-----BEGIN PRIVATE KEY-----\n", "password", "password: |\n", "aB3dE5/", "curl -u ", "://a:", "\x1b]0;"} {
		start := time.Now()
		cleanLog(strings.Repeat(part, 2<<20/len(part)))
		if d := time.Since(start); d > failLogWait { // a bound on growth: it takes a small part of a second
			t.Errorf("%q took %v", part, d)
		}
	}
}
