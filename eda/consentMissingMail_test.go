package eda

import (
	"bytes"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"at.ourproject/vfeeg-backend/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureConsentMissingMails replaces the mail sender for one test and returns the sent mails.
func captureConsentMissingMails(t *testing.T) *[]capturedMail {
	mails := &[]capturedMail{}
	orig := sendConsentMissingMail
	sendConsentMissingMail = func(tenant, to, subject string, cc *string, body *bytes.Buffer, _ []*services.Attachment, _ *services.Attachment) error {
		*mails = append(*mails, capturedMail{tenant, to, subject, cc, body.String()})
		return nil
	}
	t.Cleanup(func() { sendConsentMissingMail = orig })
	return mails
}

// platform#319: the member gets a mail when the registration is rejected because the data release is missing.
func TestConsentMissingMail(t *testing.T) {
	const tenant = "TC000319"
	const ecId = "AT00300000000TC000319000000000001"
	const withMail, withoutMail = "c3190000-0000-0000-0000-000000000001", "c3190000-0000-0000-0000-000000000002"
	exec := func(q string, args ...interface{}) {
		t.Helper()
		_, err := testDB.DbInstance.Exec(q, args...)
		require.NoError(t, err)
	}
	insertCommunity(t, tenant, ecId)
	t.Cleanup(func() {
		const members = `(SELECT id FROM base.participant WHERE tenant = '` + tenant + `')`
		exec(`DELETE FROM base.contactdetail WHERE participant_id IN ` + members)
		exec(`DELETE FROM base.address WHERE participant_id IN ` + members)
		exec(`DELETE FROM base.participant WHERE tenant = $1`, tenant)
	})
	for id, email := range map[string]string{withMail: "anna@example.org", withoutMail: ""} {
		exec(`INSERT INTO base.participant (id, tenant, firstname, lastname, status, "createdBy", "lastModifiedBy")
			VALUES ($1, $2, 'Anna', 'Muster', 'ACTIVE', 'test', 'test')`, id, tenant)
		for _, typ := range []string{"BILLING", "RESIDENCE"} {
			exec(`INSERT INTO base.address (participant_id, type, street, "streetNumber", zip, city)
				VALUES ($1, $2, 'Weg', '1', '4020', 'Linz')`, id, typ)
		}
		if email != "" {
			exec(`INSERT INTO base.contactdetail (participant_id, email) VALUES ($1, $2)`, id, email)
		}
	}
	// meter inserts a metering point of a member; an ended participation (INACTIVE) has both dates
	meter := func(id, participant, status, processState string) {
		exec(`INSERT INTO base.meteringpoint (metering_point_id, participant_id, tenant, direction, status, process_state,
			"modifiedAt", "modifiedBy", "registeredSince", activesince, inactivesince, flag)
			VALUES ($1, $2, $3, 'CONSUMPTION', $4, $5, now(), 'test', '2026-10-01',
			CASE WHEN $4 = 'INIT' THEN NULL ELSE '2025-01-01'::date END,
			CASE WHEN $4 = 'INACTIVE' THEN '2026-06-30'::date WHEN $4 = 'ACTIVE' THEN '2999-12-31'::date END, 1)`,
			id, participant, tenant, status, processState)
	}
	handle := func(code model.EbMsMessageType, entries ...string) {
		handleEcReqOnl(t, tenant, ecId, code, model.EC_REQ_ONL, entries...)
		flushMails(t)
	}

	t.Run("timeout: one mail with the timeout sentence, the community in Cc; a repeated message sends none", func(t *testing.T) {
		const m = "AT0030000000000000000000000319001"
		meter(m, withMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		require.Len(t, *mails, 1)
		got := (*mails)[0]
		assert.Equal(t, "anna@example.org", got.to)
		assert.Equal(t, "Dein Zählpunkt nimmt derzeit nicht an der Energiegemeinschaft teil", got.subject)
		require.NotNil(t, got.cc)
		assert.Equal(t, "test@example.org", *got.cc)
		assert.Contains(t, got.body, m)
		assert.Contains(t, got.body, consentMissingReasonTimeout)
		assert.Equal(t, string(model.INVALID), meteringPointOf(t, tenant, m).State)

		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		assert.Len(t, *mails, 1, "the rejection is already recorded")

		// a new registration that times out again: a new mail
		exec(`UPDATE base.meteringpoint SET process_state = 'PENDING' WHERE tenant = $1 AND metering_point_id = $2`, tenant, m)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		assert.Len(t, *mails, 2)
	})

	t.Run("refused in the approval message: one mail with the refusal sentence", func(t *testing.T) {
		const m = "AT0030000000000000000000000319002"
		meter(m, withMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_APPROVAL, m+":172")
		require.Len(t, *mails, 1)
		assert.Contains(t, (*mails)[0].body, consentMissingReasonRefused)
	})

	t.Run("approval with one approved and one expired metering point: only the expired one gets the mail", func(t *testing.T) {
		// the approval writes one status for all its points (the status of the approved one is not checked here)
		const approved, expired = "AT0030000000000000000000000319008", "AT0030000000000000000000000319009"
		meter(approved, withMail, "INIT", "PENDING")
		meter(expired, withMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_APPROVAL, approved+":175", expired+":173")
		require.Len(t, *mails, 1)
		assert.Contains(t, (*mails)[0].body, expired)
		assert.NotContains(t, (*mails)[0].body, approved)
	})

	t.Run("abort with 173: one mail", func(t *testing.T) {
		const m = "AT0030000000000000000000000319003"
		meter(m, withMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_ABORT, m+":173")
		assert.Len(t, *mails, 1)
	})

	t.Run("consent withdrawn (abort with 203): one mail with its sentence, a repeated message sends none", func(t *testing.T) {
		const m = "AT0030000000000000000000000319010"
		meter(m, withMail, "INIT", "APPROVED")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_ABORT, m+":203")
		require.Len(t, *mails, 1)
		assert.Contains(t, (*mails)[0].body, consentMissingReasonWithdrawn)
		assert.Equal(t, string(model.REJECTED), meteringPointOf(t, tenant, m).State)
		handle(model.EBMS_ONLINE_REG_ABORT, m+":203")
		assert.Len(t, *mails, 1)
	})

	t.Run("abort of an active metering point with 203, or without stable communication (204): no mail", func(t *testing.T) {
		const active, noComm = "AT0030000000000000000000000319011", "AT0030000000000000000000000319012"
		meter(active, withMail, "ACTIVE", "ACTIVE")
		meter(noComm, withMail, "INIT", "APPROVED")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_ABORT, active+":203", noComm+":204")
		assert.Empty(t, *mails)
	})

	t.Run("active metering point: stays active, no mail", func(t *testing.T) {
		const m = "AT0030000000000000000000000319004"
		meter(m, withMail, "ACTIVE", "ACTIVE")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		assert.Empty(t, *mails)
		assert.Equal(t, string(model.ACTIVE), meteringPointOf(t, tenant, m).State)
	})

	t.Run("ended participation registered again: one mail, a repeated message sends none", func(t *testing.T) {
		const m = "AT0030000000000000000000000319005"
		meter(m, withMail, "INACTIVE", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		require.Len(t, *mails, 1)
		assert.Equal(t, string(model.INACTIVE), meteringPointOf(t, tenant, m).State, "stays INACTIVE, the rejection in last_process_state")
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		assert.Len(t, *mails, 1)
	})

	t.Run("a code about the community's data: no mail", func(t *testing.T) {
		const m = "AT0030000000000000000000000319006"
		meter(m, withMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":185")
		assert.Empty(t, *mails)
	})

	t.Run("member without e-mail: rejection applied, no mail", func(t *testing.T) {
		const m = "AT0030000000000000000000000319007"
		meter(m, withoutMail, "INIT", "PENDING")
		mails := captureConsentMissingMails(t)
		handle(model.EBMS_ONLINE_REG_REJECTION, m+":173")
		assert.Empty(t, *mails)
		assert.Equal(t, string(model.INVALID), meteringPointOf(t, tenant, m).State)
	})
}
