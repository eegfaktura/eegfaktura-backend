### Changed
- **The notice for an unconfirmed mail says that nothing needs to be done** (pilot feedback): "Der Mailserver hat den
  Versand nicht rechtzeitig bestätigt. Die Mail ist sehr wahrscheinlich angekommen – es ist nichts zu tun. Nur wenn der
  Empfänger sie nicht erhalten hat: erneut senden." The former text ("Vor einem erneuten Versand bitte beim Empfänger
  nachfragen") made users look for a resend function. Same code `W_MAIL_UNCONFIRMED`; the test mail of the mail templates
  (504) answers with the same text.
