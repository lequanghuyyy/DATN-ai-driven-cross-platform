//go:build integration

package tiki

import (
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures/membership"
	"testing"
)

func TestOnboardingR4TikiInvalidationAuthority(t *testing.T) {
	membership.Run(t, "tiki", invalidateMapping)
}
