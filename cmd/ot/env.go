package main

import (
	"fmt"
	"os"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/ownerset"
)

// fredBaseURL is the FRED host; the source appends /fred/series/observations itself.
const fredBaseURL = "https://api.stlouisfed.org"

// alphaVantageBaseURL is the Alpha Vantage host; the source appends /query itself.
const alphaVantageBaseURL = "https://www.alphavantage.co"

// envAlphaKey names the line of .env that holds the Alpha Vantage key; its value is never printed.
const envAlphaKey = "ALPHA_VANTAGE_API_KEY"

// jquantsBaseURL is the J-Quants host; the source appends /v2/fins/earnings-date itself.
const jquantsBaseURL = "https://api.jquants.com"

// envJQuantsKey names the line of .env that holds the J-Quants key; its value is never printed.
const envJQuantsKey = "JQUANTS_API_KEY"

// reasonNoJQuantsKey is the line logged when the J-Quants source is left out: JP entries then get unsupported rows.
const reasonNoJQuantsKey = envJQuantsKey + " is not set"

// keeperEnv returns the variable keeper, or the older name crew when keeper is unset or empty.
func (a *app) keeperEnv(keeper, crew string) string {
	if v := a.getenv(keeper); v != "" {
		return v
	}
	return a.getenv(crew)
}

// serviceEnvPath returns <secrets>/<service>.env of the runner, or "" unless both are set. Each of the two is
// KEEPER_SECRETS or KEEPER_SERVICE first, else CREW_SECRETS or CREW_SERVICE.
func (a *app) serviceEnvPath() string {
	secrets := a.keeperEnv("KEEPER_SECRETS", "CREW_SECRETS")
	service := a.keeperEnv("KEEPER_SERVICE", "CREW_SERVICE")
	if secrets == "" || service == "" {
		return ""
	}
	return secrets + string(os.PathSeparator) + service + ".env"
}

// envFile reads the service env file of serviceEnvPath when there is one, else $OT_HOME/.env, through
// deps.readEnv, or defaultReadEnv when that field is nil. A missing service env file is an error of the
// reader, naming the path; there is no fallback to $OT_HOME/.env.
func (a *app) envFile() (map[string]string, error) {
	path := a.serviceEnvPath()
	if path == "" {
		home := a.getenv("OT_HOME")
		if home == "" {
			return nil, fmt.Errorf("OT_HOME is not set")
		}
		path = home + string(os.PathSeparator) + ".env"
	}
	read := a.deps.readEnv
	if read == nil {
		read = defaultReadEnv
	}
	m, err := read(path)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// reasonNoSettingsDSN is the text logged when the owner routes are left out.
const reasonNoSettingsDSN = ownerset.DSNEnvSettings + " is not set"

// ownerEditSecrets reads the owner token (envOwnerToken, possibly empty or short: the posts then answer 403) and
// the settings DSN from the env file only. reason is not empty when the owner routes are to be left out (the DSN
// line unset); it names the line, never a value.
func (a *app) ownerEditSecrets() (token, dsn, reason string, err error) {
	env, err := a.envFile()
	if err != nil {
		return "", "", "", err
	}
	if env[ownerset.DSNEnvSettings] == "" {
		return "", "", reasonNoSettingsDSN, nil
	}
	return env[envOwnerToken], env[ownerset.DSNEnvSettings], "", nil
}

// reasonNoBarDSN is the line logged when bars_refresh and fx_refresh (and the HV step of compute_figures) are left out.
const reasonNoBarDSN = bar.DSNEnvBar + " is not set"

// envSECUserAgent names the line of .env that holds the SEC user agent; a third-party name carries no OT_ prefix.
const envSECUserAgent = "SEC_" +
	"USER_AGENT"

// reasonNoSECUserAgent is the line logged when the fundamentals job is left out for want of a user agent.
const reasonNoSECUserAgent = envSECUserAgent + " is not set"

// reasonNoFactDSN is the line logged when the fundamentals job and the valuation step are left out.
const reasonNoFactDSN = store.DSNEnvFundamental + " is not set"
