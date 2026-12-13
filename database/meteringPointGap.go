package database

import (
	"context"
	"errors"

	"at.ourproject/vfeeg-backend/model"
	"github.com/doug-martin/goqu/v9"
	"github.com/jjeffery/civil"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const TABLE_METERINGPOINT_GAP = "base.meteringpoint_gap"

var (
	// ErrGapNotFound: no gap with that start for the tenant, metering point and member.
	ErrGapNotFound = errors.New("supply gap not found")
	// ErrGapInvalid: only one end of the new range given, or from after to.
	ErrGapInvalid = errors.New("invalid supply gap")
	// ErrGapOverlap: the new range overlaps another gap of the same metering point and member.
	ErrGapOverlap = errors.New("supply gap overlaps another one")
)

// recordMeteringPointGaps stores the supply gap of a metering point that is set ACTIVE again at the same member
// (platform#310): the days from inactivesince + 1 to the day before the new start, both included.
//
// A gap is recorded only for
//   - the assigned entry (flag 1) that is INACTIVE with a real end date (not 2999-12-31, not NULL): a moved entry or an
//     entry that was never active has none;
//   - a real restart date: callers pass no starts where the date is only a fallback (EDA rejection code 156, activation
//     without a date, list entry without From), so nothing is recorded then;
//   - a start later than inactivesince + 1: with several starts (slices of the grid operator's list) the earliest one
//     after inactivesince counts; an activation on the next day leaves no gap.
//
// A gap with the same start is overwritten (the last activation wins). Call it in the transaction of the update,
// before inactivesince is reset.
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

// ChangeMeteringPointGap changes or deletes the gap that starts at gapFrom (platform#311, support corrects a gap). With
// newFrom and newTo the gap becomes [newFrom, newTo]; without both it is deleted. The primary key contains gap_from, so
// a change is a delete and an insert in one transaction. ErrGapNotFound: no such gap; ErrGapInvalid: only one of
// newFrom and newTo, or newFrom after newTo; ErrGapOverlap: the new range overlaps another gap of the same tenant,
// metering point and member (the days are included).
func (db *sqlDatabase) ChangeMeteringPointGap(ctx context.Context, tenant, participantId, meter string, gapFrom civil.Date, newFrom, newTo *civil.Date) error {
	return inTx(ctx, db.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM `+TABLE_METERINGPOINT_GAP+`
			WHERE tenant = $1 AND participant_id = $2 AND metering_point_id = $3 AND gap_from = $4`,
			tenant, participantId, meter, gapFrom.String())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrGapNotFound
		}
		if newFrom == nil && newTo == nil {
			return nil
		}
		if newFrom == nil || newTo == nil || newFrom.After(*newTo) {
			return ErrGapInvalid
		}
		var overlaps bool
		if err = tx.GetContext(ctx, &overlaps, `SELECT EXISTS (SELECT 1 FROM `+TABLE_METERINGPOINT_GAP+`
			WHERE tenant = $1 AND participant_id = $2 AND metering_point_id = $3 AND gap_from <= $5 AND gap_to >= $4)`,
			tenant, participantId, meter, newFrom.String(), newTo.String()); err != nil {
			return err
		}
		if overlaps {
			return ErrGapOverlap
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO `+TABLE_METERINGPOINT_GAP+` (tenant, metering_point_id, participant_id, gap_from, gap_to)
			VALUES ($1, $3, $2, $4, $5)`, tenant, participantId, meter, newFrom.String(), newTo.String())
		return err
	})
}
