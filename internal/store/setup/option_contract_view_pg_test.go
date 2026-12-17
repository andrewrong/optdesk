//go:build pg

package setup

import "testing"

// TestOptionContractViewGrants: ot_ro_pages reads rd.option_contract_r1 and cannot read master.option_contract.
// covers: A1
func TestOptionContractViewGrants(t *testing.T) {
	t.Parallel()
	ctx, c := sessionDayDB(t)
	if err := asRole(ctx, t, c, roleRoPages, `SELECT instrument_id, underlying_id, expiry, strike, "right", retired FROM rd.option_contract_r1`); err != nil {
		t.Errorf("select view as ot_ro_pages: %v", err)
	}
	if err := asRole(ctx, t, c, roleRoPages, `SELECT instrument_id FROM master.option_contract`); !isPermissionError(err) {
		t.Errorf("select table as ot_ro_pages: want a permission error, got %v", err)
	}
	var ok bool
	if err := c.QueryRow(ctx, `SELECT has_table_privilege('ot_ro_pages', 'master.option_contract', 'SELECT')`).Scan(&ok); err != nil || ok {
		t.Errorf("ot_ro_pages SELECT on the table = %v, %v; want false", ok, err)
	}
}
