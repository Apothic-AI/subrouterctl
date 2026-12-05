package cmd

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/Apothic-AI/subrouterctl/pkg/api"
)

// tokenSpecFromFlags builds the create command's flag set, parses args and
// returns the resulting spec. perUnit is 1 so quota arithmetic is literal.
func tokenSpecFromFlags(t *testing.T, args ...string) (*api.TokenSpec, error) {
	t.Helper()
	tf := &tokenFlags{}
	cmd := &cobra.Command{Use: "create"}
	tf.add(cmd, true)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags(%v): %v", args, err)
	}
	return tf.spec(cmd, 1)
}

// TestTokenSpecUnlimitedFlagDirection pins both directions of --unlimited.
//
// Regression for swarm-ircz: spec() used to set Unlimited=true only when the
// flag was NOT changed, so omitting --unlimited produced an unlimited key and
// passing it produced a capped key with no quota at all — a key born unusable
// (403 INSUFFICIENT_BALANCE). An inverted implementation cannot pass this test
// in both directions at once.
func TestTokenSpecUnlimitedFlagDirection(t *testing.T) {
	cases := []struct {
		name          string
		args          []string
		wantUnlimited bool
		wantQuota     float64
	}{
		{"--unlimited yields an unlimited key", []string{"--type", "smart", "--unlimited"}, true, 0},
		{"--unlimited=false with a quota yields a capped key", []string{"--type", "smart", "--unlimited=false", "--quota-usd", "10"}, false, 10},
		{"omitting the flag keeps the normal (unlimited) shape", []string{"--type", "smart"}, true, 0},
		{"a quota caps the key even with --unlimited", []string{"--type", "smart", "--unlimited", "--quota-units", "500"}, false, 500},
	}
	for _, c := range cases {
		spec, err := tokenSpecFromFlags(t, c.args...)
		if err != nil {
			t.Errorf("%s: spec: %v", c.name, err)
			continue
		}
		if spec.Unlimited != c.wantUnlimited {
			t.Errorf("%s: Unlimited = %v, want %v", c.name, spec.Unlimited, c.wantUnlimited)
		}
		if spec.Quota != c.wantQuota {
			t.Errorf("%s: Quota = %v, want %v", c.name, spec.Quota, c.wantQuota)
		}
	}
}

// TestValidateCreateSpecRejectsZeroQuotaCappedKey covers the exact shape that
// produced the broken 000-fixed key: not unlimited, and no quota either.
func TestValidateCreateSpecRejectsZeroQuotaCappedKey(t *testing.T) {
	spec, err := tokenSpecFromFlags(t, "--type", "smart", "--unlimited=false")
	if err != nil {
		t.Fatalf("spec: %v", err)
	}
	if spec.Unlimited || spec.Quota != 0 {
		t.Fatalf("precondition: Unlimited = %v, Quota = %v; want false, 0", spec.Unlimited, spec.Quota)
	}
	if err := validateCreateSpec(spec); err == nil {
		t.Error("validateCreateSpec accepted a capped key with no quota")
	}

	unlimited, err := tokenSpecFromFlags(t, "--type", "smart", "--unlimited")
	if err != nil {
		t.Fatalf("spec: %v", err)
	}
	if err := validateCreateSpec(unlimited); err != nil {
		t.Errorf("validateCreateSpec rejected an unlimited key: %v", err)
	}

	capped, err := tokenSpecFromFlags(t, "--type", "smart", "--unlimited=false", "--quota-usd", "10")
	if err != nil {
		t.Fatalf("spec: %v", err)
	}
	if err := validateCreateSpec(capped); err != nil {
		t.Errorf("validateCreateSpec rejected a capped key with a quota: %v", err)
	}
}
