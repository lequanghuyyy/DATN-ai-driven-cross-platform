package shopify

import (
	"context"
	"strings"
	"time"
)

// Completion must release admission even when metrics fail. Each attempt calls
// this before returning, retrying or waiting; it never defers cleanup to the end
// of the whole retry loop. Real permits make Close idempotent.
func completeGraphQLPermit(ctx context.Context, p GraphQLRatePermit, observation RateLimitObservation, status int, retryAfter string, latency time.Duration, outcome string, attempt int) error {
	defer p.Close()
	return p.Complete(ctx, observation, status, retryAfter, latency, outcome, attempt)
}

// Only complete query/fragment documents are classified as reads. Scan every
// definition, ignoring GraphQL comments, BOM, commas and string literals, so a
// commented or later mutation cannot pass the read path. This is authority
// classification, not GraphQL validation; the API still validates syntax.
func graphqlNeedsWriteAuthority(document string) bool {
	definition, seen := true, false
	braces, parens := 0, 0
	for {
		token, rest, valid := graphqlAuthorityToken(document)
		if !valid {
			return true
		}
		document = rest
		if token == "" {
			return !seen || !definition || braces != 0 || parens != 0
		}
		if definition {
			switch token {
			case "query", "fragment":
				definition = false
				continue
			case "{":
				definition = false
			default:
				return true
			}
		}
		switch token {
		case "(":
			parens++
		case ")":
			parens--
			if parens < 0 {
				return true
			}
		case "{":
			if braces == 0 && parens == 0 {
				seen = true
			}
			braces++
		case "}":
			braces--
			if braces < 0 {
				return true
			}
			if braces == 0 && parens == 0 {
				definition = true
			}
		}
	}
}

func graphqlAuthorityToken(s string) (string, string, bool) {
	for len(s) > 0 {
		if strings.HasPrefix(s, "\ufeff") {
			s = s[len("\ufeff"):]
			continue
		}
		if strings.ContainsRune(" \t\r\n,", rune(s[0])) {
			s = s[1:]
			continue
		}
		if s[0] == '#' {
			if i := strings.IndexAny(s, "\r\n"); i >= 0 {
				s = s[i:]
				continue
			}
			return "", "", true
		}
		break
	}
	if s == "" {
		return "", "", true
	}
	if strings.HasPrefix(s, `"""`) {
		for i := 3; i < len(s); i++ {
			if strings.HasPrefix(s[i:], `\"""`) {
				i += 3
				continue
			}
			if strings.HasPrefix(s[i:], `"""`) {
				return "$string", s[i+3:], true
			}
		}
		return "", "", false
	}
	if s[0] == '"' {
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' {
				i++
				continue
			}
			if s[i] == '"' {
				return "$string", s[i+1:], true
			}
			if s[i] == '\r' || s[i] == '\n' {
				return "", "", false
			}
		}
		return "", "", false
	}
	if s[0] == '_' || s[0] >= 'A' && s[0] <= 'Z' || s[0] >= 'a' && s[0] <= 'z' {
		i := 1
		for i < len(s) && (s[i] == '_' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= '0' && s[i] <= '9') {
			i++
		}
		return s[:i], s[i:], true
	}
	return s[:1], s[1:], true
}
