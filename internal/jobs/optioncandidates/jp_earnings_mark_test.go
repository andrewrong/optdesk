package optioncandidates

import "testing"

// covers: A3
func TestJPEarningsMarkParam(t *testing.T) {
	t.Parallel()
	_, _, jp, err := parseManifest(manifestJPBytes)
	if err != nil {
		t.Fatal(err)
	}
	if jp.EarningsBeforeExpiry != "mark" {
		t.Errorf("jp earnings_before_expiry = %q, want mark", jp.EarningsBeforeExpiry)
	}
	_, _, us, err := parseManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if us.EarningsBeforeExpiry != "block" {
		t.Errorf("us earnings_before_expiry = %q, want block", us.EarningsBeforeExpiry)
	}
}
