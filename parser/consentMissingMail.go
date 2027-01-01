package parser

import (
	"at.ourproject/vfeeg-backend/mailtemplate"
	"at.ourproject/vfeeg-backend/model"
	"at.ourproject/vfeeg-backend/services"
)

// ConsentMissingMailTemplate is the template config of the mail that tells a member that the registration of a
// metering point was rejected because the data release is missing (platform#319).
const ConsentMissingMailTemplate = "consent-missing-mail-template.toml"

// ConsentMissingMailSubject is the subject of that mail.
const ConsentMissingMailSubject = "Dein Zählpunkt nimmt derzeit nicht an der Energiegemeinschaft teil"

// ConsentMissingMailData is what the consent-missing mail template renders.
type ConsentMissingMailData struct {
	Eeg           *model.Eeg
	Participant   *model.EegParticipant
	MeteringPoint string
	Reason        string // one sentence: why the data release is missing
}

// SendConsentMissingMail renders the consent-missing mail and sends it to the member, with the community in Cc.
// A member without e-mail address gets no mail. store holds the community's customised mails; nil sends the
// built-in default.
func SendConsentMissingMail(sendMail services.SendMailFunc, store mailtemplate.Store, tenant string, data ConsentMissingMailData) error {
	mailData := memberMailData(data.Eeg, data.Participant)
	mailData.MeteringPoints = []string{data.MeteringPoint}
	mailData.Reason = data.Reason
	return sendTemplateMail(sendMail, store, tenant, ConsentMissingMailSubject, ConsentMissingMailTemplate, data.Eeg, data.Participant, data, mailData)
}
