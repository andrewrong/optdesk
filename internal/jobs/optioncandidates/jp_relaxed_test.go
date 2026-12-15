package optioncandidates

import "testing"

// covers: A3
func TestJPRelaxedParams(t *testing.T) {
	t.Parallel()
	_, _, jp, err := parseManifest(manifestJPBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !jp.AllowMissingOpenInterest || jp.BandDeltaMin != "0.10" {
		t.Errorf("jp params: allow=%v band=%q", jp.AllowMissingOpenInterest, jp.BandDeltaMin)
	}
	_, _, us, err := parseManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if us.AllowMissingOpenInterest || (us.BandDeltaMin != "" && us.BandDeltaMin != "0.15") {
		t.Errorf("us params: allow=%v band=%q", us.AllowMissingOpenInterest, us.BandDeltaMin)
	}
}
