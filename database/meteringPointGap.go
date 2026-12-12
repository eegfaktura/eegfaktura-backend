package database

import (
	"context"
	"time"

	"at.ourproject/vfeeg-backend/model"
	"at.ourproject/vfeeg-backend/util"
	"github.com/doug-martin/goqu/v9"
	"github.com/jjeffery/civil"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const TABLE_METERINGPOINT_GAP = "base.meteringpoint_gap"

// todayInVienna is the new start of a participation when none is given; replaced in tests.
var todayInVienna = func() civil.Date { return util.DayInVienna(time.Now()) }

// recordMeteringPointGaps stores the gap of the assigned entries (flag 1) of the metering points that are INACTIVE with an
// end date and are set ACTIVE again from newStart on (platform#310): from the day after inactivesince to the day before
// newStart, both included; none if newStart is not later than inactivesince + 1. A gap with the same start is overwritten (the last activation wins).
// Call it in the transaction of the update and before inactivesince is reset.
func recordMeteringPointGaps(ctx context.Context, tx sqlx.ExtContext, tenant string, meterIds []string, newStart civil.Date) error {
	if len(meterIds) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO `+TABLE_METERINGPOINT_GAP+` (tenant, metering_point_id, participant_id, gap_from, gap_to)
		SELECT tenant, metering_point_id, participant_id, inactivesince + 1, $3::date - 1
		FROM `+TABLE_METERINGPOINT+`
		WHERE tenant = $1 AND metering_point_id = ANY($2) AND flag = $4 AND status = $5
		  AND inactivesince IS NOT NULL AND inactivesince < '2999-12-31' AND inactivesince + 1 <= $3::date - 1
		ON CONFLICT (tenant, metering_point_id, participant_id, gap_from) DO UPDATE SET gap_to = EXCLUDED.gap_to`,
		tenant, pq.Array(meterIds), newStart.String(), model.F_ASSIGNED, model.S_INACTIVE)
	return err
}

// attachMeteringPointGaps sets State.Gaps (ascending) of the metering points from base.meteringpoint_gap with one query;
// where narrows it to the rows of the points (tenant, member or metering point ids).
func attachMeteringPointGaps(ctx context.Context, db sqlx.QueryerContext, points []*model.MeteringPoint, where ...goqu.Expression) error {
	if len(points) == 0 {
		return nil
	}
	stmt, args, err := pgDialect.From(TABLE_METERINGPOINT_GAP).
		Select("metering_point_id", "participant_id", "gap_from", "gap_to").
		Where(where...).Order(goqu.C("gap_from").Asc()).Prepared(true).ToSQL()
	if err != nil {
		return err
	}
	var rows []struct {
		MeteringPointId string     `db:"metering_point_id"`
		ParticipantId   string     `db:"participant_id"`
		From            civil.Date `db:"gap_from"`
		To              civil.Date `db:"gap_to"`
	}
	if err = sqlx.SelectContext(ctx, db, &rows, stmt, args...); err != nil {
		return err
	}
	type key struct{ meter, participant string }
	gaps := map[key][]model.MeterGap{}
	for _, r := range rows {
		k := key{r.MeteringPointId, r.ParticipantId}
		gaps[k] = append(gaps[k], model.MeterGap{From: r.From, To: r.To})
	}
	for _, p := range points {
		if p.State == nil {
			p.State = &model.MeterState{}
		}
		p.State.Gaps = gaps[key{p.MeteringPoint, p.ParticipantId}]
	}
	return nil
}
