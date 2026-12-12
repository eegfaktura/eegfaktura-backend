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
// end date and are set ACTIVE again at the same member (platform#310): from the day after inactivesince to the day before
// the new start, both included. The new start is the earliest of starts after inactivesince; none if there is none or if it
// is not later than inactivesince + 1. A gap is only recorded for a real restart date: callers pass no start where the date
// is only a fallback (EDA rejection code 156, activation without a date, list entry without From). A gap with the same
// start is overwritten (the last activation wins). Call it in the transaction of the update, before inactivesince is reset.
func recordMeteringPointGaps(ctx context.Context, tx sqlx.ExtContext, tenant string, meterIds []string, starts []civil.Date) error {
	if len(meterIds) == 0 || len(starts) == 0 {
		return nil
	}
	days := make([]string, len(starts))
	for i, d := range starts {
		days[i] = d.String()
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO `+TABLE_METERINGPOINT_GAP+` (tenant, metering_point_id, participant_id, gap_from, gap_to)
		SELECT m.tenant, m.metering_point_id, m.participant_id, m.inactivesince + 1, s.start - 1
		FROM `+TABLE_METERINGPOINT+` m
		CROSS JOIN LATERAL (SELECT min(d) AS start FROM unnest($3::date[]) d WHERE d > m.inactivesince) s
		WHERE m.tenant = $1 AND m.metering_point_id = ANY($2) AND m.flag = $4 AND m.status = $5
		  AND m.inactivesince IS NOT NULL AND m.inactivesince < '2999-12-31' AND m.inactivesince + 1 <= s.start - 1
		ON CONFLICT (tenant, metering_point_id, participant_id, gap_from) DO UPDATE SET gap_to = EXCLUDED.gap_to`,
		tenant, pq.Array(meterIds), pq.Array(days), model.F_ASSIGNED, model.S_INACTIVE)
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
