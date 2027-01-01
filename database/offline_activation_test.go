package database

import (
	"context"
	"testing"
	"time"

	"at.ourproject/vfeeg-backend/model"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#117: the offline confirmation fills an empty start date with the later of registeredSince and "member since"
// (never after the end date) and an empty end date with the open end; existing dates stay.
func TestActivateMeteringPointsOffline_dates(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000118"
	const (
		empty       = "AT0030000000000000000000990118001"
		registered  = "AT0030000000000000000000990118002"
		existing    = "AT0030000000000000000000990118003"
		endedBefore = "AT0030000000000000000000990118004"
	)
	insertEndDateTenant(t, tenant, map[string][3]string{
		empty:       {"INIT", "NEW", ""},
		registered:  {"INIT", "NEW", ""},
		existing:    {"INACTIVE", "INACTIVE", "2026-10-11"},
		endedBefore: {"INACTIVE", "INACTIVE", "2026-10-11"},
	}, empty, registered, endedBefore)
	execEndDate(t, `UPDATE base.participant SET "participantSince" = '2026-11-10' WHERE tenant = $1`, tenant)
	execEndDate(t, `UPDATE base.meteringpoint SET "registeredSince" = '2026-11-20' WHERE tenant = $1 AND metering_point_id = $2`,
		tenant, registered)

	require.NoError(t, db.ActivateMeteringPointsOffline(ctx, tenant, []string{empty, registered, existing, endedBefore}))

	assertEntry(t, tenant, empty, "2026-11-10", "2999-12-31", "ACTIVE")      // "member since" is later
	assertEntry(t, tenant, registered, "2026-11-20", "2999-12-31", "ACTIVE") // registeredSince is later
	assertEntry(t, tenant, existing, "2024-03-06", "2026-10-11", "ACTIVE")
	// the start is never after the end date
	assert.Equal(t, "2026-10-11", day(readEndedRejectRow(t, testDB.DbInstance, tenant, endedBefore).ActiveSince))
}

// platform#117, #272: the admin's ACTIVE without a date leaves the dates empty, so the grid operator's date that comes
// later is taken (ABSCHLUSS and meter list), without a supply gap.
func TestAdminActivationWithoutDate_gridOperatorDateIsTaken(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000121"
	const (
		completion = "AT0030000000000000000000990121001"
		list       = "AT0030000000000000000000990121002"
	)
	insertEndDateTenant(t, tenant, map[string][3]string{
		completion: {"INIT", "APPROVED", ""},
		list:       {"INIT", "APPROVED", ""},
	}, completion, list)
	for _, m := range []string{completion, list} {
		require.NoError(t, db.UpdateProcessStatus(ctx, tenant, []string{m}, model.ACTIVE, nil, nil, nil, nil))
		assertEntry(t, tenant, m, "", "", "ACTIVE")
	}

	date := civil.DateFor(2026, 12, 15)
	require.NoError(t, db.ActivateMeteringPointsByGridOperator(ctx, tenant, nil, []string{completion}, &date, nil, false))
	require.NoError(t, db.UpdateActiveMeteringPoints(ctx, tenant,
		[]model.Meter{{MeteringPoint: list, Direction: "CONSUMPTION", From: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC).UnixMilli()}}))

	for _, m := range []string{completion, list} {
		assert.Equal(t, "2026-12-15", day(readEndedRejectRow(t, testDB.DbInstance, tenant, m).ActiveSince), m)
	}
	var gaps int
	require.NoError(t, testDB.DbInstance.Get(&gaps, `SELECT count(*) FROM base.meteringpoint_gap WHERE tenant = $1`, tenant))
	assert.Zero(t, gaps)
}
