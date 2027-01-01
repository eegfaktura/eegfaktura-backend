package eda

import (
	"context"
	"slices"
	"strings"

	"at.ourproject/vfeeg-backend/database"
	"at.ourproject/vfeeg-backend/model"
	"at.ourproject/vfeeg-backend/parser"
	"at.ourproject/vfeeg-backend/services"
	"github.com/sirupsen/logrus"
)

// Why the data release is missing; one sentence of the consent-missing mail (platform#319, #322).
const (
	consentMissingReasonTimeout   = "Deine Bestätigung der Datenfreigabe ist bei deinem Netzbetreiber nicht rechtzeitig eingelangt. Deshalb ist die Anmeldung abgelaufen."
	consentMissingReasonRefused   = "Du hast die Datenfreigabe bei deinem Netzbetreiber abgelehnt."
	consentMissingReasonWithdrawn = "Du hast die Datenfreigabe zurückgezogen, bevor die Anmeldung abgeschlossen war. Deshalb wurde die Anmeldung abgebrochen."
)

// sendConsentMissingMail is a variable so tests can capture the mails.
var sendConsentMissingMail services.SendMailFunc = services.SendMail

// consentMissingReasonFor returns the reason sentence for a rejection code, "" when the code sends no mail: only
// the member can act on 172, 173 and 203, the other codes concern the community's data.
func consentMissingReasonFor(code int16) string {
	switch code {
	case CUSTOMER_DID_NOT_RESPOND_TO_DATA_RELEASE:
		return consentMissingReasonTimeout
	case CUSTOMER_HAS_REFUSED_DATA_RELEASE:
		return consentMissingReasonRefused
	case CONSENT_WITHDRAWN:
		return consentMissingReasonWithdrawn
	default:
		return ""
	}
}

// consentMissing is a status change that sends the consent-missing mail: its metering points and the code.
type consentMissing struct {
	meters []string
	code   int16
}

// consentMissingOf returns the mail of a status change, nil when it sends none. It runs before the change is
// written. Only metering points whose own entry in responseData carries the code get the mail: the approval
// (ZUSTIMMUNG) writes one status for all its points, a point approved with 175 must not hear it was refused. Left
// out are also a point that takes part (172/173 keep an ACTIVE one ACTIVE: the rejected request was an additional
// one; 203 changes only its process state) and one whose entry already holds this rejection (a repeated message sends no second mail).
func consentMissingOf(ctx context.Context, db database.Database, tenant string, ch statusChange, responseData []model.ResponseData) *consentMissing {
	// 172 and 173 are stored as INVALID, 203 as REJECTED
	if (ch.status != model.INVALID && ch.status != model.REJECTED) || ch.statusCode == nil || consentMissingReasonFor(*ch.statusCode) == "" {
		return nil
	}
	var own []string
	for _, rd := range responseData {
		if slices.Contains(ch.meters, rd.MeteringPoint) && slices.Contains(rd.ResponseCode, *ch.statusCode) {
			own = append(own, rd.MeteringPoint)
		}
	}
	if len(own) == 0 {
		return nil
	}
	meters, err := db.MeteringPointsNewlyRejected(ctx, tenant, own, *ch.statusCode)
	if err != nil {
		// no mail rather than a second one
		logrus.WithField("tenant", tenant).WithError(err).Error("consent-missing mail: can not read the metering points")
		return nil
	}
	if len(meters) == 0 {
		return nil
	}
	return &consentMissing{meters: meters, code: *ch.statusCode}
}

// sendConsentMissingMails queues the mail that tells the member that the registration of a metering point was
// rejected because the data release is missing. It runs after the status is written and never undoes it: a failed
// mail becomes an error notification for the community. One mail per member address and metering point.
func sendConsentMissingMails(ctx context.Context, db database.Database, tenant string, mails []*consentMissing) {
	send := sendConsentMissingMail
	eeg, err := db.GetEegById(ctx, tenant)
	if err != nil {
		logrus.WithField("tenant", tenant).WithError(err).Error("consent-missing mail: can not fetch eeg")
		return
	}
	attempts := []services.MailAttempt{}
	for _, m := range mails {
		for _, meterId := range m.meters {
			participant, err := db.FindParticipantByMeteringPoint(ctx, tenant, meterId)
			if err != nil || participant == nil {
				logrus.WithField("tenant", tenant).Warnf("consent-missing mail: no participant for %s: %v", meterId, err)
				continue
			}
			if !participant.Contact.Email.Valid {
				logrus.WithField("tenant", tenant).Warn("consent-missing mail: member without e-mail address")
				continue
			}
			data := parser.ConsentMissingMailData{
				Eeg:           eeg,
				Participant:   participant,
				MeteringPoint: meterId,
				Reason:        consentMissingReasonFor(m.code),
			}
			attempts = append(attempts, services.MailAttempt{
				Tenant:     tenant,
				Identifier: meterId,
				DedupeKey:  strings.ToLower(strings.TrimSpace(participant.Contact.Email.String)) + "|" + meterId,
				Send: func() error {
					return parser.SendConsentMissingMail(send, db, tenant, data)
				},
			})
		}
	}
	if len(attempts) > 0 {
		mailWorker.Enqueue(services.MailJob{Ctx: ctx, Notifier: db, Attempts: attempts})
	}
}
