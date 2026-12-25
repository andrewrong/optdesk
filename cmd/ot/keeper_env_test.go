package main

import (
	"os"
	"slices"
	"testing"
)

// envFilePath returns the path envFile reads under vars.
func envFilePath(t *testing.T, vars map[string]string) string {
	t.Helper()
	var got string
	a := envAppVars(t, vars, func(p string) (map[string]string, error) { got = p; return map[string]string{}, nil })
	if _, err := a.envFile(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestEnvFilePrefersKeeperNames(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := envFilePath(t, map[string]string{
		"KEEPER_SECRETS": "/keeper", "KEEPER_SERVICE": "new",
		"CREW_SECRETS": "/crew", "CREW_SERVICE": "old",
	})
	if want := "/keeper" + string(os.PathSeparator) + "new.env"; got != want {
		t.Fatalf("path %q want %q", got, want)
	}
}

func TestKeeperEnvEmptyUsesCrew(t *testing.T) {
	t.Parallel()
	// covers: A6
	sep := string(os.PathSeparator)
	for name, c := range map[string]struct{ secrets, service, want string }{
		"empty secrets": {"", "new", "/crew" + sep + "new.env"},
		"empty service": {"/keeper", "", "/keeper" + sep + "old.env"},
		"both empty":    {"", "", "/crew" + sep + "old.env"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := envFilePath(t, map[string]string{
				"KEEPER_SECRETS": c.secrets, "KEEPER_SERVICE": c.service,
				"CREW_SECRETS": "/crew", "CREW_SERVICE": "old",
			})
			if got != c.want {
				t.Fatalf("path %q want %q", got, c.want)
			}
		})
	}
}

func TestEnvFileFallsBackToCrewNames(t *testing.T) {
	t.Parallel()
	got := envFilePath(t, map[string]string{"CREW_SECRETS": "/crew", "CREW_SERVICE": "old"})
	if want := "/crew" + string(os.PathSeparator) + "old.env"; got != want {
		t.Fatalf("path %q want %q", got, want)
	}
}

func TestSetupPGServiceEnvKeeperThenCrew(t *testing.T) {
	t.Parallel()
	// covers: A3
	for name, keeper := range map[string]bool{"keeper": true, "crew": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env, homeEnv, svcEnv := serviceEnvSetup(t)
			if keeper {
				dir := t.TempDir()
				env["KEEPER_SECRETS"], env["KEEPER_SERVICE"] = dir, "new"
				svcEnv = dir + string(os.PathSeparator) + "new.env"
			}
			a, out, _ := serviceEnvApp(t, env, map[string]map[string]string{
				homeEnv: {"OT_PG_DSN_A": "va"}, svcEnv: {},
			}, nil)
			if err := runSetup(a, []string{"pg"}); err != nil {
				t.Fatal(err)
			}
			want := "setup pg: the service env file " + svcEnv + " lacks or holds differently: OT_PG_DSN_A\n"
			if out.String() != want {
				t.Fatalf("out %q want %q", out.String(), want)
			}
		})
	}
}

// checkedVersions runs `migrate check` without --commit on a clone whose base commit holds version 1 and whose
// head holds versions 1 and 2, and returns the versions it looked up.
func checkedVersions(t *testing.T, vars func(base, head string) map[string]string) []int64 {
	t.Helper()
	dir, base := newRepo(t)
	writeIn(t, dir, "migrations/0002_b.sql")
	head := commitAll(t, dir, "two")
	a, _, want := migCheckApp(t, []int64{1, 2}, "dsn", nil)
	env, rest := vars(base, head), a.getenv
	a.getenv = func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return rest(k)
	}
	if err := migrateCheckCmd(a, []string{"--repo", dir}); err != nil {
		t.Fatal(err)
	}
	return *want
}

func TestMigrateCheckPrefersKeeperSHA(t *testing.T) {
	t.Parallel()
	// covers: A4
	got := checkedVersions(t, func(base, head string) map[string]string {
		return map[string]string{"KEEPER_SHA": head, "CREW_COMMIT": base}
	})
	if !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("versions %v", got)
	}
}

func TestMigrateCheckFallsBackToCrewCommit(t *testing.T) {
	t.Parallel()
	got := checkedVersions(t, func(base, _ string) map[string]string {
		return map[string]string{"KEEPER_SHA": "", "CREW_COMMIT": base}
	})
	if !slices.Equal(got, []int64{1}) {
		t.Fatalf("versions %v", got)
	}
}
