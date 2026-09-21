package config

import (
	"net/url"
	"strings"
	"testing"
)

func TestDefaultsAndPasswordEscaping(t *testing.T) {
	password := "local:p@ss/word?"
	c, err := From(func(k string) string {
		if k == "DB_PASSWORD" {
			return password
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := u.User.Password()
	if got != password || c.DBMaxConns != 10 || c.DBPort != 5432 {
		t.Fatalf("incorrect config or password escaping")
	}
}
func TestRejectInvalidConfig(t *testing.T) {
	cases := []struct{ name, key, value string }{
		{"missing password", "DB_PASSWORD", ""}, {"bad port", "DB_PORT", "65536"}, {"zero port", "DB_PORT", "0"},
		{"bad pool", "DB_MAX_CONNS", "-1"}, {"too large pool", "DB_MAX_CONNS", "101"},
		{"bad timeout", "DB_TIMEOUT", "0s"}, {"bad address", "HTTP_ADDR", "oops"},
		{"bad http port", "HTTP_ADDR", "127.0.0.1:0"}, {"bad ssl", "DB_SSLMODE", "trust"},
		{"wildcard origin", "CORS_ORIGINS", "*"}, {"origin path", "CORS_ORIGINS", "https://example.com/path"},
		{"origin credentials", "CORS_ORIGINS", "https://user:pass@example.com"},
		{"production tls", "APP_ENV", "production"}, {"unknown env", "APP_ENV", "staging-typo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := From(func(k string) string {
				if k == tc.key {
					return tc.value
				}
				if k == "DB_PASSWORD" {
					return "sensitive-example"
				}
				return ""
			})
			if err == nil {
				t.Fatal("expected rejection")
			}
			if strings.Contains(err.Error(), "sensitive-example") {
				t.Fatal("credential leaked")
			}
		})
	}
}
