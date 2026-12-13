package services

import (
	"context"
	"errors"
	"testing"

	"at.ourproject/vfeeg-backend/database/dbmock"
	protobuf "at.ourproject/vfeeg-backend/proto"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#311: status mapping of UpdateEegRequest SUPPLYGAP (updateSupplyGap).
func TestUpdateSupplyGap(t *testing.T) {
	const pid = "c3110000-0000-0000-0000-000000000001"
	const meter = "AT0020001110000010011111311"
	str := func(s string) *string { return &s }
	req := func(tenant string, participant, meteringPoint *string, value map[string]string) *protobuf.UpdateEegRequest {
		return &protobuf.UpdateEegRequest{UpdateClass: protobuf.UpdateEegRequest_SUPPLYGAP, Tenant: tenant, ParticipantId: participant, MeteringPoint: meteringPoint, Value: value}
	}
	ok := req("TE000311", str(pid), str(meter), map[string]string{"gapFrom": "2026-10-10", "from": "2026-10-08", "to": "2026-10-15"})
	withValue := func(k, v string) *protobuf.UpdateEegRequest {
		r := req("TE000311", str(pid), str(meter), map[string]string{"gapFrom": "2026-10-10", "from": "2026-10-08", "to": "2026-10-15"})
		if v == "" {
			delete(r.Value, k)
		} else {
			r.Value[k] = v
		}
		return r
	}

	// requests the service refuses before it touches the database: the mock expects no statement
	for name, c := range map[string]struct {
		r      *protobuf.UpdateEegRequest
		status int32
	}{
		"no tenant":         {req("", str(pid), str(meter), ok.Value), 501},
		"no participant":    {req("TE000311", nil, str(meter), ok.Value), 501},
		"no metering point": {req("TE000311", str(pid), nil, ok.Value), 501},
		"no gapFrom":        {withValue("gapFrom", ""), 501},
		"bad gapFrom":       {withValue("gapFrom", "10.10.2026"), 400},
		"only from":         {withValue("to", ""), 400},
		"only to":           {withValue("from", ""), 400},
		"bad from":          {withValue("from", "2026-13-01"), 400},
		"rolled-over day":   {withValue("from", "2026-02-31"), 400}, // 2026-03-03 with civil.ParseDate
		"other date form":   {withValue("gapFrom", "20261010"), 400},
		"empty from, to set": {func() *protobuf.UpdateEegRequest {
			r := withValue("gapFrom", "2026-10-10")
			r.Value["from"] = ""
			return r
		}(), 400},
		"bad to":        {withValue("to", "tomorrow"), 400},
		"from after to": {withValue("from", "2026-10-16"), 400},
	} {
		db, mock, err := dbmock.New()
		require.NoError(t, err)
		reply, err := updateSupplyGap(context.Background(), db, c.r)
		assert.NoError(t, err, name)
		assert.Equal(t, c.status, reply.Status, name)
		assert.NoError(t, mock.ExpectationsWereMet(), name)
	}

	deleteGap := func(mock sqlmock.Sqlmock, rows int64) {
		mock.ExpectBegin()
		mock.ExpectExec(`DELETE FROM base.meteringpoint_gap`).WithArgs("TE000311", pid, meter, "2026-10-10").WillReturnResult(sqlmock.NewResult(0, rows))
	}
	run := func(t *testing.T, r *protobuf.UpdateEegRequest, prepare func(sqlmock.Sqlmock)) (*protobuf.UpdateEegReply, error) {
		db, mock, err := dbmock.New()
		require.NoError(t, err)
		prepare(mock)
		reply, err := updateSupplyGap(context.Background(), db, r)
		assert.NoError(t, mock.ExpectationsWereMet())
		return reply, err
	}

	t.Run("change: 201", func(t *testing.T) {
		reply, err := run(t, ok, func(m sqlmock.Sqlmock) {
			deleteGap(m, 1)
			m.ExpectQuery(`SELECT EXISTS`).WithArgs("TE000311", pid, meter, "2026-10-08", "2026-10-15").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			m.ExpectExec(`INSERT INTO base.meteringpoint_gap`).WithArgs("TE000311", pid, meter, "2026-10-08", "2026-10-15").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
		})
		assert.NoError(t, err)
		assert.Equal(t, int32(201), reply.Status)
	})
	t.Run("delete: 201", func(t *testing.T) {
		for _, v := range []map[string]string{{"gapFrom": "2026-10-10"}, {"gapFrom": "2026-10-10", "from": "", "to": ""}} {
			reply, err := run(t, req("TE000311", str(pid), str(meter), v), func(m sqlmock.Sqlmock) {
				deleteGap(m, 1)
				m.ExpectCommit()
			})
			assert.NoError(t, err)
			assert.Equal(t, int32(201), reply.Status, "empty from/to count as absent")
		}
	})
	t.Run("gap not found: 404", func(t *testing.T) {
		reply, err := run(t, ok, func(m sqlmock.Sqlmock) {
			deleteGap(m, 0)
			m.ExpectRollback()
		})
		assert.NoError(t, err)
		assert.Equal(t, int32(404), reply.Status)
	})
	t.Run("overlap: 400", func(t *testing.T) {
		reply, err := run(t, ok, func(m sqlmock.Sqlmock) {
			deleteGap(m, 1)
			m.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			m.ExpectRollback()
		})
		assert.NoError(t, err)
		assert.Equal(t, int32(400), reply.Status)
	})
	t.Run("database error: 500", func(t *testing.T) {
		reply, err := run(t, ok, func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(`DELETE FROM base.meteringpoint_gap`).WillReturnError(errors.New("connection lost"))
			m.ExpectRollback()
		})
		assert.Error(t, err)
		assert.Equal(t, int32(500), reply.Status)
	})
}
