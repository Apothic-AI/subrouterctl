package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/Apothic-AI/subrouterctl/internal/render"
	"github.com/Apothic-AI/subrouterctl/pkg/api"
)

// ---- from swarm-ircz: the --unlimited direction and the zero-quota guard ----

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

// ---- from master: token list masking (present before this merge) ----

const tokenListTestSecret = "sk-SentinelKeyThatMustNeverAppear"

func TestTokenListMasksKeysByDefaultInEveryOutputFormat(t *testing.T) {
	secret := tokenListTestSecret
	tokens := []api.Token{{ID: 7, Name: "test", Key: secret}}

	for _, format := range []render.Format{render.FormatTable, render.FormatJSON, render.FormatYAML} {
		t.Run(string(format), func(t *testing.T) {
			var out, errOut bytes.Buffer
			w := render.New(render.Options{Format: format, Out: &out, Err: &errOut})
			if warning := tokenListWarning(false); warning != "" {
				w.Warn("%s", warning)
			}
			if w.IsStructured() {
				if err := w.Structured(tokenListOutput(tokens, false)); err != nil {
					t.Fatal(err)
				}
			} else {
				masked := tokenListOutput(tokens, false)[0].Key
				w.Table([]render.Column{{Title: "KEY"}}, [][]string{{masked}})
			}

			if strings.Contains(out.String(), secret) {
				t.Fatalf("default %s output contains the key: %s", format, out.String())
			}
			if !strings.Contains(out.String(), render.MaskKey(secret)) {
				t.Fatalf("default %s output does not contain the expected mask %q: %s", format, render.MaskKey(secret), out.String())
			}
			if errOut.Len() != 0 {
				t.Fatalf("default %s output unexpectedly warned: %s", format, errOut.String())
			}
		})
	}
}

func TestTokenListShowSecretsOptInReturnsUnmaskedKey(t *testing.T) {
	secret := tokenListTestSecret
	tokens := []api.Token{{ID: 7, Name: "test", Key: secret}}

	for _, format := range []render.Format{render.FormatTable, render.FormatJSON, render.FormatYAML} {
		t.Run(string(format), func(t *testing.T) {
			var out, errOut bytes.Buffer
			w := render.New(render.Options{Format: format, Out: &out, Err: &errOut})
			if warning := tokenListWarning(true); warning != "" {
				w.Warn("%s", warning)
			}
			if w.IsStructured() {
				if err := w.Structured(tokenListOutput(tokens, true)); err != nil {
					t.Fatal(err)
				}
			} else {
				w.Table([]render.Column{{Title: "KEY"}}, [][]string{{tokenListOutput(tokens, true)[0].Key}})
			}

			if !strings.Contains(out.String(), secret) {
				t.Fatalf("explicit show-secrets %s output did not contain the key: %s", format, out.String())
			}
			if !strings.Contains(errOut.String(), "unmasked API keys") {
				t.Fatalf("explicit show-secrets %s output did not warn on stderr: %s", format, errOut.String())
			}
		})
	}
}

func TestTokenListShowSecretsWarningDoesNotCorruptJSON(t *testing.T) {
	secret := tokenListTestSecret
	tokens := tokenListOutput([]api.Token{{ID: 7, Name: "test", Key: secret}}, true)
	var out, errOut bytes.Buffer
	w := render.New(render.Options{Format: render.FormatJSON, Out: &out, Err: &errOut})

	writeTokenListWarning(w, true)
	if err := w.Structured(tokens); err != nil {
		t.Fatal(err)
	}

	var parsed []api.Token
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("--show-secrets JSON output is not parseable: %v; stdout: %s", err, out.String())
	}
	if len(parsed) != 1 || parsed[0].Key != secret {
		t.Fatalf("--show-secrets JSON did not preserve the unmasked key: %#v", parsed)
	}
	if strings.Contains(out.String(), "--show-secrets is enabled") {
		t.Fatalf("warning contaminated JSON stdout: %s", out.String())
	}
	if !strings.Contains(errOut.String(), "--show-secrets is enabled") {
		t.Fatalf("warning was not written to stderr: %s", errOut.String())
	}
}

func TestTokenListOutputDoesNotMutateAPITokens(t *testing.T) {
	secret := tokenListTestSecret
	tokens := []api.Token{{Key: secret}}
	got := tokenListOutput(tokens, false)
	if tokens[0].Key != secret {
		t.Fatal("tokenListOutput mutated its input")
	}
	if got[0].Key == secret {
		t.Fatal("tokenListOutput did not redact its copy")
	}
}
